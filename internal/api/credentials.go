package api

import (
	"encoding/json"
	"net/http"

	"github.com/rangoDJ/saarthi/internal/auth"
)

type credentialView struct {
	ID       string `json:"id"`
	Plugin   string `json:"plugin"`
	FieldKey string `json:"field_key"`
	Label    string `json:"label"`
}

// handleCredentialsList reports a user's stored API keys/secrets — never
// the actual values, only enough to let the settings page show what's
// available and let plugin instance forms offer them as a picker.
func (s *Server) handleCredentialsList(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	list := s.mgr.ListCredentials(user)
	out := make([]credentialView, 0, len(list))
	for _, c := range list {
		out = append(out, credentialView{ID: c.ID, Plugin: c.Plugin, FieldKey: c.FieldKey, Label: c.Label})
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": out})
}

type credentialRequest struct {
	Plugin   string `json:"plugin"`
	FieldKey string `json:"field_key"`
	Label    string `json:"label"`
	Value    string `json:"value"`
}

func (s *Server) handleCredentialCreate(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req credentialRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Plugin == "" || req.FieldKey == "" {
		http.Error(w, "plugin and field_key are required", http.StatusBadRequest)
		return
	}
	if req.Label == "" {
		req.Label = req.Plugin + " key"
	}
	id, err := s.mgr.CreateCredential(user, req.Plugin, req.FieldKey, req.Label, req.Value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleCredentialDelete(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	id := r.PathValue("id")
	if err := s.mgr.DeleteCredential(user, id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
