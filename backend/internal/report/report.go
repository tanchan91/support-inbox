// Package report serves the numbers on how the team is doing.
package report

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
)

const (
	defaultDays = 30
	maxDays     = 90
	dayFormat   = "2006-01-02"
)

// The shop is in Vietnam, so a day starts at midnight there wherever the server runs. A
// fixed offset is exact: Vietnam has no daylight saving time.
const timezone = "+07:00"

var location = time.FixedZone(timezone, 7*60*60)

// Same rule as for incoming messages.
var channelPattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// Store is what the report needs from the conversation side.
type Store interface {
	FirstResponse(ctx context.Context, q conversation.FirstResponseQuery) (conversation.FirstResponse, error)
}

type Handler struct {
	store Store
	now   func() time.Time
}

func NewHandler(store Store, now func() time.Time) *Handler {
	return &Handler{store: store, now: now}
}

type day struct {
	Date string `json:"date"`
	conversation.FirstResponseStats
}

type channel struct {
	Channel string `json:"channel"`
	conversation.FirstResponseStats
}

type firstResponse struct {
	Total    conversation.FirstResponseStats `json:"total"`
	Days     []day                           `json:"days"`
	Channels []channel                       `json:"channels"`
}

// FirstResponse serves GET /api/reports/first-response.
func (h *Handler) FirstResponse(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	days := defaultDays
	if v := params.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxDays {
			httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"days": "phải từ 1 đến 90"}))
			return
		}
		days = n
	}
	ch := params.Get("channel")
	if ch != "" && !channelPattern.MatchString(ch) {
		httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"channel": "không hợp lệ"}))
		return
	}

	from, to := period(h.now(), days)
	found, err := h.store.FirstResponse(r.Context(), conversation.FirstResponseQuery{
		From: from, To: to, Channel: ch, Timezone: timezone,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]firstResponse{"report": build(found, from, days)})
}

// period covers the given number of whole days, today included.
func period(now time.Time, days int) (from, to time.Time) {
	y, m, d := now.In(location).Date()
	return time.Date(y, m, d-days+1, 0, 0, 0, 0, location), time.Date(y, m, d+1, 0, 0, 0, 0, location)
}

// build adds the days without tickets, so a chart drawn from Days has no hidden gaps.
func build(found conversation.FirstResponse, from time.Time, days int) firstResponse {
	out := firstResponse{Total: found.Total, Days: make([]day, days), Channels: []channel{}}
	for i := range out.Days {
		date := from.AddDate(0, 0, i).Format(dayFormat)
		out.Days[i] = day{date, found.Days[date]}
	}
	for name, stats := range found.Channels {
		out.Channels = append(out.Channels, channel{name, stats})
	}
	// Busiest first; the name keeps equal ones from swapping places on every reload.
	slices.SortFunc(out.Channels, func(a, b channel) int {
		if a.Tickets != b.Tickets {
			return b.Tickets - a.Tickets
		}
		return strings.Compare(a.Channel, b.Channel)
	})
	return out
}
