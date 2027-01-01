package inbox

import (
	"strings"

	"support-inbox/backend/internal/inbound"
)

type ReplyInput struct {
	ClientMessageID string `json:"clientMessageId"`
	Body            string `json:"body"`
	DraftID         int64  `json:"draftId"` // the AI draft the agent started from, optional
}

const previewRunes = 140

func (in ReplyInput) normalize() (ReplyInput, error) {
	in.ClientMessageID = strings.ToLower(in.ClientMessageID)
	errs := inbound.ValidationError{}
	if !inbound.IsUUID(in.ClientMessageID) {
		errs["clientMessageId"] = "phải là UUID"
	}
	errs.CheckText("body", in.Body, 10000)
	if len(errs) > 0 {
		return in, errs
	}
	return in, nil
}

// preview collapses whitespace, then truncates by runes so that no Vietnamese character
// is cut in half.
func preview(body string) string {
	s := []rune(strings.Join(strings.Fields(body), " "))
	if len(s) > previewRunes {
		s = s[:previewRunes]
	}
	return string(s)
}
