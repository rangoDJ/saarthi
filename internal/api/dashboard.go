package api

import (
	"encoding/json"
	"net/http"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/settings"
)

func (s *Server) handleDashboardGet(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"layout": s.mgr.GetLayout(user)})
}

type dashboardSaveRequest struct {
	Layout []settings.LayoutItem `json:"layout"`
}

func (s *Server) handleDashboardSave(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req dashboardSaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := s.mgr.SetLayout(user, req.Layout); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type visibilityRequest struct {
	Ref    string `json:"ref"`
	Public bool   `json:"public"`
}

// handleVisibilitySave toggles whether one widget (builtin or the user's
// own instance) appears on that user's public share link — independent of
// its enabled state or private-dashboard placement.
func (s *Server) handleVisibilitySave(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req visibilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Ref == "" {
		http.Error(w, "ref is required", http.StatusBadRequest)
		return
	}
	if err := s.mgr.SetPublicRef(user, req.Ref, req.Public); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
