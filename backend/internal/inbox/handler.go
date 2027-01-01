package inbox

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/ticket"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RequireToken bảo vệ webhook nhận tin bằng header X-Inbound-Token.
func RequireToken(token string, next http.HandlerFunc) http.HandlerFunc {
	want := sha256.Sum256([]byte(token))
	return func(w http.ResponseWriter, r *http.Request) {
		// Băm trước để hai vế luôn dài bằng nhau: ConstantTimeCompare trả về
		// ngay khi độ dài khác nhau, tức là lộ độ dài token.
		got := sha256.Sum256([]byte(r.Header.Get("X-Inbound-Token")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		next(w, r)
	}
}

func (h *Handler) Receive(w http.ResponseWriter, r *http.Request) {
	var in InboundMessage
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	result, err := h.service.ReceiveInbound(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.Duplicate {
		status = http.StatusOK
	}
	httpx.JSON(w, status, result)
}

// Reply phải được bọc bởi auth RequireUser.
func (h *Handler) Reply(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var in ReplyInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	user := auth.UserFrom(r.Context())
	msg, created, err := h.service.Reply(r.Context(), id, Author{ID: user.ID, Name: user.Name}, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, map[string]conversation.Message{"message": msg})
}

func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	messages, err := h.service.ListMessages(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string][]conversation.Message{"messages": messages})
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid ValidationError
	if errors.As(err, &invalid) {
		httpx.WriteError(w, r, httpx.Invalid("Dữ liệu không hợp lệ", invalid))
		return
	}
	httpx.WriteError(w, r, ticket.HTTPError(err))
}
