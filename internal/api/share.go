package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/rangoDJ/saarthi/internal/auth"
)

func (s *Server) handleShareGet(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	token, err := s.mgr.EnsureShareToken(user)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Read SharePublic directly off the user's own data rather than via
	// UserByShareToken(token): that lookup re-scans every user file on disk
	// by token and, since it discarded its "found" bool here, could
	// silently report public=false if the just-written token wasn't found
	// (e.g. a slow/contended filesystem) instead of surfacing the problem.
	public := s.mgr.ExportUser(user).SharePublic
	writeJSON(w, http.StatusOK, map[string]any{
		"token":  token,
		"public": public,
		"url":    "/share/" + token,
	})
}

type shareSaveRequest struct {
	Public     bool `json:"public"`
	Regenerate bool `json:"regenerate"`
}

func (s *Server) handleShareSave(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req shareSaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Regenerate {
		if _, err := s.mgr.RegenerateShareToken(user); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if err := s.mgr.SetSharePublic(user, req.Public); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	token, _ := s.mgr.EnsureShareToken(user)
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "public": req.Public, "url": "/share/" + token})
}

// handlePublicPlugins and handlePublicMetrics serve a share-link viewer's
// read-only view: only the widgets present in that user's saved layout,
// only if they've opted their link into being public, and only live data —
// no settings, no mutating routes are ever mounted for these.

// handlePublicPlugins lists only the widgets a user has explicitly opted
// into showing publicly (mgr.PublicRefs), not their whole private
// dashboard — a widget being on someone's private layout never implies
// it's visible on their share link. No position/size is returned; the
// public page auto-arranges these itself since public visibility is
// tracked independently of private grid placement.
func (s *Server) handlePublicPlugins(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	user, public, ok := s.mgr.UserByShareToken(token)
	if !ok || !public {
		http.NotFound(w, r)
		return
	}

	globalByID := map[string]pluginEntry{}
	for _, st := range s.mgr.GlobalStates() {
		globalByID[st.Widget.ID()] = pluginEntry{ID: st.Widget.ID(), Type: st.Widget.ID(), Name: st.Widget.Name()}
	}
	instByID := map[string]pluginEntry{}
	for _, inst := range s.mgr.ListInstances(user) {
		instByID[inst.ID] = pluginEntry{ID: inst.ID, Type: inst.Plugin, Name: displayName(inst)}
	}

	type item struct {
		Ref  string      `json:"ref"`
		Info pluginEntry `json:"info"`
	}
	out := make([]item, 0)
	for ref := range s.mgr.PublicRefs(user) {
		var info pluginEntry
		switch {
		case strings.HasPrefix(ref, "builtin:"):
			info = globalByID[ref[len("builtin:"):]]
		case strings.HasPrefix(ref, "instance:"):
			info = instByID[ref[len("instance:"):]]
		}
		if info.ID == "" {
			continue // stale ref (e.g. instance since deleted)
		}
		out = append(out, item{Ref: ref, Info: info})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handlePublicMetrics(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	user, public, ok := s.mgr.UserByShareToken(token)
	if !ok || !public {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.PublicMetrics(user))
}
