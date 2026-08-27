package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/manager"
)

type globalSettingsView struct {
	ID       string `json:"id"`
	Ref      string `json:"ref"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Active   bool   `json:"active"`
	Reason   string `json:"reason,omitempty"`
	Enabled  bool   `json:"enabled"`
	Public   bool   `json:"public"`
}

// handleGlobalSettingsList reports every host-wide singleton widget's
// enabled/active state. These are shared by every user (they describe the
// machine itself), unlike per-user plugin instances (see instances.go).
func (s *Server) handleGlobalSettingsList(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	publicRefs := s.mgr.PublicRefs(user)
	states := s.mgr.GlobalStates()
	out := make([]globalSettingsView, 0, len(states))
	for _, st := range states {
		ref := "builtin:" + st.Widget.ID()
		out = append(out, globalSettingsView{
			ID: st.Widget.ID(), Ref: ref, Name: st.Widget.Name(), Category: string(st.Widget.Category()),
			Active: st.Active, Reason: st.Reason, Enabled: s.mgr.GlobalEnabled(st.Widget.ID()),
			Public: publicRefs[ref],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": out})
}

type saveGlobalRequest struct {
	Enabled bool `json:"enabled"`
}

func (s *Server) handleGlobalSettingsSave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req saveGlobalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := s.mgr.SetGlobalEnabled(id, req.Enabled); err != nil {
		if errors.Is(err, manager.ErrNotFound) {
			http.Error(w, "unknown plugin", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
