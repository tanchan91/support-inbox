package inbox

import (
	"regexp"
	"strings"

	"support-inbox/backend/internal/inbound"
)

type ReplyInput struct {
	ClientMessageID string `json:"clientMessageId"`
	Body            string `json:"body"`
}

const previewRunes = 140

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (in ReplyInput) normalize() (ReplyInput, error) {
	in.ClientMessageID = strings.ToLower(in.ClientMessageID)
	errs := inbound.ValidationError{}
	if !uuidPattern.MatchString(in.ClientMessageID) {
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
