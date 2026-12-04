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
	for key, dest := range map[string]*int64{"since": &f.Since, "until": &f.Until} {
		if q.Get(key) == "" {
			continue
		}

		value, err := time.Parse(time.RFC3339, q.Get(key))
		if err != nil || value.Unix() < 0 {
			problem(w, 400, problemInvalidAuditFilter)
			return
		}

		*dest = value.Unix()
	}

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
