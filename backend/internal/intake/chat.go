package intake

import (
	"net/http"
	"strings"

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
)

const chatSubjectRunes = 80

// startChat serves POST /api/inbound/chat/session. It is open to anybody: the name and
// email are only what the visitor says about themselves.
func (h *handlers) startChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	errs := inbound.ValidationError{}
	errs.CheckText("name", name, 120)
	errs.CheckEmail("email", email)
	if len(errs) > 0 {
		httpx.WriteError(w, r, httpx.Invalid("Dữ liệu không hợp lệ", errs))
		return
	}
	token, err := h.chat.Issue(name, email)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.setChatCookie(w, token, int(chattoken.TTL.Seconds()))
	httpx.JSON(w, http.StatusCreated, map[string]any{"customer": map[string]string{"name": name, "email": email}})
}

func (h *handlers) endChat(w http.ResponseWriter, _ *http.Request) {
	h.setChatCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) setChatCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     chattoken.CookieName,
		Value:    value,
		Path:     "/api",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.options.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

// chatMessage serves POST /api/inbound/chat/messages.
func (h *handlers) chatMessage(w http.ResponseWriter, r *http.Request) {
	session, err := h.chat.FromRequest(r)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	var req struct {
		ClientMessageID string `json:"clientMessageId"`
		Body            string `json:"body"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := strings.ToLower(req.ClientMessageID)
	errs := inbound.ValidationError{}
	if !inbound.IsUUID(id) {
		errs["clientMessageId"] = "phải là UUID"
	}
	errs.CheckText("body", req.Body, 10000)
	if len(errs) > 0 {
		httpx.WriteError(w, r, httpx.Invalid("Dữ liệu không hợp lệ", errs))
		return
	}
	h.accept(w, r, inbound.Message{
		// The session id keeps one customer's ids from colliding with another's.
		ExternalID:    session.ID + ":" + id,
		Channel:       inbound.ChannelWeb,
		CustomerRef:   session.Ref(),
		CustomerEmail: session.Email,
		CustomerName:  session.Name,
		Subject:       firstLine(req.Body, chatSubjectRunes),
		Body:          req.Body,
	})
}

func firstLine(body string, maxRunes int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	runes := []rune(strings.TrimSpace(line))
	return string(runes[:min(len(runes), maxRunes)])
}
