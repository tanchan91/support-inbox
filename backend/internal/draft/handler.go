package draft

import (
	"errors"
	"net/http"
	"strconv"

	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/ticket"
)

// Handler serves /api/tickets/{id}/draft; wrap every method by auth RequireUser.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	d, err := h.service.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]*Draft{"draft": d})
}

func (h *Handler) Regenerate(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	d, err := h.service.Regenerate(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]*Draft{"draft": d})
}

func (h *Handler) Dismiss(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	draftID, err := strconv.ParseInt(r.URL.Query().Get("draftId"), 10, 64)
	if err != nil || draftID <= 0 {
		writeError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"draftId": "phải là số nguyên dương"}))
		return
	}
	if err := h.service.Dismiss(r.Context(), id, draftID); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrTicketNotOpen) {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusConflict, Code: "ticket_not_open", Message: "Ticket không ở trạng thái đang mở"})
		return
	}
	httpx.WriteError(w, r, ticket.HTTPError(err))
}
