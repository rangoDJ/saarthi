package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/rangoDJ/saarthi/internal/auth"
)

// handleExportMetrics downloads the calling user's current metrics
// snapshot (the same data as GET /api/metrics) as a flat CSV — one row per
// widget/field — for a quick point-in-time report without scripting
// against the JSON API.
func (s *Server) handleExportMetrics(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	metrics := s.mgr.Metrics(user)

	ids := make([]string, 0, len(metrics))
	for id := range metrics {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="saarthi-metrics.csv"`)

	cw := csv.NewWriter(w)
	defer cw.Flush()
	_ = cw.Write([]string{"widget", "field", "value"})

	// Widget ids here are always plugin-registered slugs (e.g. "cpu") or
	// server-generated hex instance ids — never taken from user input — so
	// no further sanitizing is needed before writing them as CSV fields.
	for _, id := range ids {
		// Manager.Metrics returns map[string]any, but every value is
		// actually a json.RawMessage boxed as any (see Snapshot.All) —
		// assert back to it before unmarshaling.
		raw, ok := metrics[id].(json.RawMessage)
		if !ok {
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			continue
		}
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			_ = cw.Write([]string{id, k, fmt.Sprintf("%v", fields[k])})
		}
	}
}
