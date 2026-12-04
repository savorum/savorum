package accounthttp

import (
	"net/http"
	"strconv"
	"time"

	"github.com/savorum/savorum/internal/identity"
)

func (h *Handler) audit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	f := identity.AuditFilter{LibraryID: q.Get("library"), ActorID: q.Get("actor"), Category: q.Get("category"), TargetID: q.Get("target")}
	since, sinceOK := auditBound(q.Get("since"), true)

	until, untilOK := auditBound(q.Get("until"), false)
	if !sinceOK || !untilOK {
		problem(w, 400, problemInvalidAuditFilter)
		return
	}

	f.Since, f.Until = since, until

	if before := q.Get("before"); before != "" {
		value, err := strconv.ParseInt(before, 10, 64)
		if err != nil || value < 0 {
			problem(w, 400, problemInvalidAuditFilter)
			return
		}

		f.Before = value
	}

	events, err := h.store.AuditEvents(r.Context(), f)
	if err != nil {
		operationError(w, err)
		return
	}

	response := auditResponse{Events: make([]auditEvent, 0, len(events))}
	for _, event := range events {
		response.Events = append(response.Events, auditEventResponse(event))
	}

	respond(w, response)
}

// auditBound converts an inclusive RFC 3339 bound to whole Unix seconds, where
// the store reads 0 as unbounded. A fractional lower bound rounds up, and an
// upper bound must fall after the epoch's first second.
func auditBound(text string, lower bool) (int64, bool) {
	if text == "" {
		return 0, true
	}

	value, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return 0, false
	}

	seconds := value.Unix()
	if lower && value.Nanosecond() > 0 {
		seconds++
	}

	return seconds, seconds > 0 || lower && seconds == 0
}
