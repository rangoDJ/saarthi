package api

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/settings"
)

// filenameSafe strips anything that could break out of the quoted
// Content-Disposition filename below. localauth.Store.Create already
// restricts locally-created usernames to a safe charset, but a
// forward-auth-supplied identity (see authflow.identify) is never
// validated that way, so this is the last line of defense.
var filenameSafe = regexp.MustCompile(`[^a-zA-Z0-9_.@-]`)

// handleBackup exports the requesting user's full saved data — their
// plugin instances, API key vault, dashboard layout, and share settings —
// as a downloadable JSON file. Scoped to the calling user only: this app
// has no admin role, so backup/restore is a self-service, per-user
// operation, matching the per-user settings storage it's built on.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	data := s.mgr.ExportUser(user)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	safeUser := filenameSafe.ReplaceAllString(user, "_")
	w.Header().Set("Content-Disposition", `attachment; filename="saarthi-backup-`+safeUser+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}

// handleRestore replaces the requesting user's saved data with a
// previously exported backup, restarting any plugin instances it contains
// immediately — no server restart needed. It can only ever affect the
// calling user's own data.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var data settings.UserData
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "invalid backup file", http.StatusBadRequest)
		return
	}
	if err := s.mgr.ImportUser(user, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
