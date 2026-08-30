package api

import (
	"context"
	"net/http"
	"time"
)

// handleAuthHealth reports whether the configured forward-auth proxy
// itself looks reachable — independent of whether any particular request
// actually carried its identity header. Authentik's proxy/forward-auth
// outpost documents a lightweight health endpoint at
// "<outpost-base>/outpost.goauthentik.io/ping" (returns 204 when healthy);
// point AuthentikOutpostHealthURL at whatever that resolves to for your
// deployment. Unconfigured is reported, not an error — this is an optional
// diagnostic, not a requirement.
func (s *Server) handleAuthHealth(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthentikOutpostHealthURL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.AuthentikOutpostHealthURL, nil)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": true, "reachable": false, "error": err.Error()})
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": true, "reachable": false, "error": err.Error()})
		return
	}
	defer res.Body.Close()
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"reachable":  res.StatusCode >= 200 && res.StatusCode < 400,
		"status":     res.StatusCode,
	})
}
