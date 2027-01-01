// Package gemini adapts Google's Gemini API to assistant.Model.
package gemini

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"google.golang.org/genai"

	"support-inbox/backend/internal/assistant"
)

const defaultTimeout = 30 * time.Second

type Config struct {
	APIKey  string
	Model   string
	BaseURL string        // empty means Google's; tests point it at a fake
	Timeout time.Duration // per call, 30s when zero
}

type Model struct {
	client  *genai.Client
	name    string
	key     string
	timeout time.Duration
}

func New(ctx context.Context, c Config) (*Model, error) {
	if c.APIKey == "" {
		return nil, errors.New("gemini: no API key")
	}
	if c.Timeout == 0 {
		c.Timeout = defaultTimeout
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: c.APIKey,
		// Set here so that the library does not pick another one from the environment.
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL: c.BaseURL,
			// One attempt: every call counts against the quota, so retrying is the job
			// loop's decision.
			RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr[int32](1)},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("gemini: %w", err)
	}
	return &Model{client: client, name: c.Model, key: c.APIKey, timeout: c.Timeout}, nil
}

func (m *Model) Name() string { return m.name }

func (m *Model) Generate(ctx context.Context, req assistant.Request) (assistant.Reply, error) {
	contents, err := contents(req.History)
	if err != nil {
		return assistant.Reply{}, err
	}
	declarations := make([]*genai.FunctionDeclaration, len(req.Tools))
	for i, t := range req.Tools {
		declarations[i] = &genai.FunctionDeclaration{Name: t.Name, Description: t.Description, ParametersJsonSchema: t.Parameters}
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	resp, err := m.client.Models.GenerateContent(ctx, m.name, contents, &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(req.System, genai.RoleUser),
		Tools:             []*genai.Tool{{FunctionDeclarations: declarations}},
		ToolConfig: &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode:                 genai.FunctionCallingConfigModeAny,
			AllowedFunctionNames: req.Allowed,
		}},
	})
	if err != nil {
		return assistant.Reply{}, m.classify(err)
	}
	return reply(resp)
}

func contents(history []assistant.Turn) ([]*genai.Content, error) {
	out := make([]*genai.Content, 0, len(history))
	for _, turn := range history {
		switch {
		case turn.Model != nil:
			c, ok := turn.Model.(*genai.Content)
			if !ok {
				return nil, fmt.Errorf("gemini: model turn of type %T", turn.Model)
			}
			out = append(out, c)
		case turn.Results != nil:
			c := &genai.Content{Role: genai.RoleUser}
			for _, r := range turn.Results {
				c.Parts = append(c.Parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: r.ID, Name: r.Name, Response: r.Response}})
			}
			out = append(out, c)
		default:
			out = append(out, genai.NewContentFromText(turn.User, genai.RoleUser))
		}
	}
	return out, nil
}

var refusals = []genai.FinishReason{
	genai.FinishReasonSafety, genai.FinishReasonRecitation, genai.FinishReasonBlocklist,
	genai.FinishReasonProhibitedContent, genai.FinishReasonSPII, genai.FinishReasonModelArmor,
}

// reply reads the calls of the first candidate. A response without a usable call, such as
// a malformed function call or an empty one, is a reply with no calls.
func reply(resp *genai.GenerateContentResponse) (assistant.Reply, error) {
	var r assistant.Reply
	if u := resp.UsageMetadata; u != nil {
		r.InputTokens = int(u.PromptTokenCount)
		r.OutputTokens = int(u.CandidatesTokenCount + u.ThoughtsTokenCount)
	}
	if len(resp.Candidates) == 0 {
		if f := resp.PromptFeedback; f != nil && f.BlockReason != "" {
			return r, assistant.ErrBlocked
		}
		return r, nil
	}
	candidate := resp.Candidates[0]
	if slices.Contains(refusals, candidate.FinishReason) {
		return r, assistant.ErrBlocked
	}
	if candidate.Content == nil {
		return r, nil
	}
	for _, part := range candidate.Content.Parts {
		if call := part.FunctionCall; call != nil {
			r.Calls = append(r.Calls, assistant.Call{ID: call.ID, Name: call.Name, Args: call.Args})
		}
	}
	r.Raw = candidate.Content
	return r, nil
}

// classify says what kind of failure it was. The key is removed from the message, which
// ends up in the logs.
func (m *Model) classify(err error) error {
	out := &assistant.ModelError{
		Err: fmt.Errorf("gemini: %s", strings.ReplaceAll(err.Error(), m.key, "[key]")),
	}
	var api genai.APIError
	if !errors.As(err, &api) {
		// No answer from the service: a timeout or the network.
		if errors.Is(err, context.DeadlineExceeded) {
			out.Err = fmt.Errorf("gemini: %w", context.DeadlineExceeded)
		}
		return out
	}
	switch {
	case api.Code == http.StatusTooManyRequests:
		out.Quota = true
		out.RetryAfter, out.Daily = quota(api.Details)
	case api.Code >= 400 && api.Code < 500 && api.Code != http.StatusRequestTimeout:
		out.Permanent = true
	}
	return out
}

// quota reads google.rpc.RetryInfo and QuotaFailure from the details of a 429.
func quota(details []map[string]any) (retryAfter time.Duration, daily bool) {
	for _, d := range details {
		switch d["@type"] {
		case "type.googleapis.com/google.rpc.RetryInfo":
			delay, _ := d["retryDelay"].(string)
			retryAfter, _ = time.ParseDuration(delay)
		case "type.googleapis.com/google.rpc.QuotaFailure":
			violations, _ := d["violations"].([]any)
			for _, v := range violations {
				violation, _ := v.(map[string]any)
				id, _ := violation["quotaId"].(string)
				daily = daily || strings.Contains(id, "PerDay")
			}
		}
	}
	return max(retryAfter, 0), daily
}
