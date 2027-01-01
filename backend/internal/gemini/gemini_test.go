package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"support-inbox/backend/internal/assistant"
)

const key = "test-key-123"

// fake serves one canned response and counts the requests, to catch hidden retries.
type fake struct {
	calls atomic.Int32
	body  atomic.Value // the last request body, as a string
}

func newModel(t *testing.T, status int, response string) (*Model, *fake) {
	t.Helper()
	f := &fake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		f.body.Store(string(body))
		if !strings.HasSuffix(r.URL.Path, "/models/gemini-test:generateContent") || r.Header.Get("x-goog-api-key") != key {
			t.Errorf("request %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	m, err := New(context.Background(), Config{APIKey: key, Model: "gemini-test", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return m, f
}

var request = assistant.Request{
	System:  "hệ thống",
	History: []assistant.Turn{{User: "câu hỏi"}},
	Tools:   []assistant.Tool{{Name: "search_knowledge", Description: "tra", Parameters: map[string]any{"type": "object"}}},
	Allowed: []string{"search_knowledge"},
}

// "c2lnbmF0dXJl" is base64 of "signature".
const functionCall = `{
  "candidates": [{"content": {"role": "model", "parts": [
    {"functionCall": {"id": "c1", "name": "search_knowledge", "args": {"query": "đổi trả"}}, "thoughtSignature": "c2lnbmF0dXJl"}
  ]}, "finishReason": "STOP", "index": 0}],
  "usageMetadata": {"promptTokenCount": 120, "candidatesTokenCount": 15, "thoughtsTokenCount": 5, "totalTokenCount": 140},
  "modelVersion": "gemini-test"
}`

func TestFunctionCallAndReplay(t *testing.T) {
	m, f := newModel(t, 200, functionCall)
	got, err := m.Generate(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Calls) != 1 || got.Calls[0].ID != "c1" || got.Calls[0].Args["query"] != "đổi trả" || got.InputTokens != 120 || got.OutputTokens != 20 {
		t.Fatalf("%+v", got)
	}
	var sent struct {
		ToolConfig struct {
			FunctionCallingConfig struct {
				Mode                 string   `json:"mode"`
				AllowedFunctionNames []string `json:"allowedFunctionNames"`
			} `json:"functionCallingConfig"`
		} `json:"toolConfig"`
	}
	body := f.body.Load().(string)
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	config := sent.ToolConfig.FunctionCallingConfig
	if config.Mode != "ANY" || !slices.Equal(config.AllowedFunctionNames, request.Allowed) || !strings.Contains(body, `"parametersJsonSchema"`) {
		t.Fatalf("request %s", body)
	}

	// The model's turn goes back with its thought signature.
	next := request
	next.History = append(slices.Clone(request.History),
		assistant.Turn{Model: got.Raw},
		assistant.Turn{Results: []assistant.ToolResult{{ID: "c1", Name: "search_knowledge", Response: map[string]any{"documents": []string{}}}}})
	if _, err := m.Generate(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	body = f.body.Load().(string)
	for _, want := range []string{`"thoughtSignature":"c2lnbmF0dXJl"`, `"functionResponse"`, `"id":"c1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("replay lacks %s: %s", want, body)
		}
	}
}

func TestResponsesWithoutCalls(t *testing.T) {
	usage := `"usageMetadata": {"promptTokenCount": 7}`
	for name, tt := range map[string]struct {
		response string
		blocked  bool
	}{
		"blocked prompt":    {`{"promptFeedback": {"blockReason": "SAFETY"}, ` + usage + `}`, true},
		"blocked answer":    {`{"candidates": [{"finishReason": "PROHIBITED_CONTENT"}], ` + usage + `}`, true},
		"empty":             {`{` + usage + `}`, false},
		"empty candidate":   {`{"candidates": [{"content": {"role": "model"}, "finishReason": "STOP"}], ` + usage + `}`, false},
		"malformed call":    {`{"candidates": [{"finishReason": "MALFORMED_FUNCTION_CALL"}], ` + usage + `}`, false},
		"text without call": {`{"candidates": [{"content": {"role": "model", "parts": [{"text": "chào"}]}}], ` + usage + `}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := newModel(t, 200, tt.response)
			got, err := m.Generate(context.Background(), request)
			if errors.Is(err, assistant.ErrBlocked) != tt.blocked || (!tt.blocked && err != nil) {
				t.Fatalf("%v", err)
			}
			if len(got.Calls) != 0 || got.InputTokens != 7 {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	const retryInfo = `{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": "37s"}`
	quotaError := func(quotaID string) string {
		return `{"error": {"code": 429, "message": "Resource has been exhausted", "status": "RESOURCE_EXHAUSTED", "details": [
			{"@type": "type.googleapis.com/google.rpc.QuotaFailure", "violations": [{"quotaId": "` + quotaID + `"}]}, ` + retryInfo + `]}}`
	}
	for name, tt := range map[string]struct {
		status   int
		response string
		want     assistant.ModelError
	}{
		"per minute": {429, quotaError("GenerateRequestsPerMinutePerProjectPerModel-FreeTier"),
			assistant.ModelError{Quota: true, RetryAfter: 37 * time.Second}},
		"per day": {429, quotaError("GenerateRequestsPerDayPerProjectPerModel-FreeTier"),
			assistant.ModelError{Quota: true, Daily: true, RetryAfter: 37 * time.Second}},
		// The key in the message must not survive.
		"invalid key": {400, `{"error": {"code": 400, "message": "API key not valid: ` + key + `", "status": "INVALID_ARGUMENT"}}`,
			assistant.ModelError{Permanent: true}},
		"unknown model": {404, `{"error": {"code": 404, "message": "models/x is not found", "status": "NOT_FOUND"}}`,
			assistant.ModelError{Permanent: true}},
		"overloaded": {503, `{"error": {"code": 503, "message": "overloaded", "status": "UNAVAILABLE"}}`, assistant.ModelError{}},
		"not json":   {500, `<html>oops</html>`, assistant.ModelError{}},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := newModel(t, tt.status, tt.response)
			_, err := m.Generate(context.Background(), request)
			var me *assistant.ModelError
			if !errors.As(err, &me) {
				t.Fatalf("%v", err)
			}
			got := *me
			got.Err = nil
			if got != tt.want {
				t.Fatalf("%+v, want %+v (%v)", got, tt.want, err)
			}
			if strings.Contains(err.Error(), key) {
				t.Fatalf("key in error: %v", err)
			}
			if n := f.calls.Load(); n != 1 {
				t.Fatalf("%d requests for one call", n)
			}
		})
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	m, err := New(context.Background(), Config{APIKey: key, Model: "gemini-test", BaseURL: srv.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Generate(context.Background(), request)
	var me *assistant.ModelError
	if !errors.As(err, &me) || me.Permanent || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}

func TestNeedsKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "from-the-environment")
	if _, err := New(context.Background(), Config{Model: "gemini-test"}); err == nil {
		t.Fatal("no error without a key")
	}
}
