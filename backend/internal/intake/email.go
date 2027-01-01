package intake

import (
	"errors"
	"io"
	"net/http"

	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/mailparse"
)

const maxEmailBytes = 1 << 20

// email serves POST /api/inbound/email: the body is the raw message, as mail receiving
// services forward it.
func (h *handlers) email(w http.ResponseWriter, r *http.Request) {
	if !h.tokenOK(r) {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEmailBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "Thư vượt quá 1 MiB"})
			return
		}
		httpx.WriteError(w, r, httpx.Invalid("Không đọc được thư", nil))
		return
	}

	email, err := mailparse.Parse(raw, h.options.MailFrom)
	switch {
	case errors.Is(err, mailparse.ErrIgnored):
		// 2xx so that the mail service does not try this one again.
		httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	case errors.Is(err, mailparse.ErrEmpty):
		httpx.WriteError(w, r, httpx.Invalid("Thư không có nội dung", nil))
		return
	case err != nil:
		httpx.WriteError(w, r, httpx.Invalid("Không đọc được thư", nil))
		return
	}
	h.accept(w, r, inbound.Message{
		ExternalID:    email.MessageID,
		Channel:       inbound.ChannelEmail,
		CustomerEmail: email.FromEmail,
		CustomerName:  email.FromName,
		Subject:       email.Subject,
		Body:          email.Body,
	})
}
