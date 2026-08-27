package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/manager"
	"github.com/rangoDJ/saarthi/internal/plugin"
)

func displayName(inst manager.InstanceView) string {
	if inst.Name != "" {
		return inst.Name
	}
	if inst.Widget != nil {
		return inst.Widget.Name()
	}
	return inst.Plugin
}

// handleInstanceTypes lists every plugin type a user can create their own
// instance of (Traefik, Weather, World Clock, ...), with its settings
// schema, so the "add a widget" UI can render a generic form.
func (s *Server) handleInstanceTypes(w http.ResponseWriter, r *http.Request) {
	type typeView struct {
		TypeID string                    `json:"type_id"`
		Name   string                    `json:"name"`
		Fields []settingsFieldViewPublic `json:"fields"`
	}
	out := make([]typeView, 0)
	for _, t := range plugin.FactoryTypes() {
		wgt, _ := plugin.NewInstance(t.TypeID, "")
		var fields []settingsFieldViewPublic
		if c, ok := wgt.(plugin.Configurable); ok {
			for _, f := range c.SettingsFields() {
				fields = append(fields, settingsFieldViewPublic{
					Key: f.Key, Label: f.Label, Type: string(f.Type),
					Required: f.Required, Placeholder: f.Placeholder,
				})
			}
		}
		out = append(out, typeView{TypeID: t.TypeID, Name: t.Name, Fields: fields})
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": out})
}

type settingsFieldViewPublic struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Placeholder string `json:"placeholder,omitempty"`
}

type instanceView struct {
	ID             string                    `json:"id"`
	Ref            string                    `json:"ref"`
	Plugin         string                    `json:"plugin"`
	Name           string                    `json:"name"`
	Enabled        bool                      `json:"enabled"`
	Active         bool                      `json:"active"`
	Reason         string                    `json:"reason,omitempty"`
	Public         bool                      `json:"public"`
	Fields         []settingsFieldViewPublic `json:"fields"`
	Values         map[string]string         `json:"values"`
	CredentialRefs map[string]string         `json:"credential_refs"`
}

func (s *Server) handleInstancesList(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	publicRefs := s.mgr.PublicRefs(user)
	list := s.mgr.ListInstances(user)
	out := make([]instanceView, 0, len(list))
	for _, inst := range list {
		ref := "instance:" + inst.ID
		view := instanceView{
			ID: inst.ID, Ref: ref, Plugin: inst.Plugin, Name: displayName(inst), Enabled: inst.Enabled,
			Active: inst.Active, Reason: inst.Reason, Public: publicRefs[ref],
			Values: map[string]string{}, CredentialRefs: inst.CredentialRefs,
		}
		if view.CredentialRefs == nil {
			view.CredentialRefs = map[string]string{}
		}
		if c, ok := inst.Widget.(plugin.Configurable); ok {
			for _, f := range c.SettingsFields() {
				view.Fields = append(view.Fields, settingsFieldViewPublic{
					Key: f.Key, Label: f.Label, Type: string(f.Type),
					Required: f.Required, Placeholder: f.Placeholder,
				})
				if f.Type != plugin.FieldSecret {
					view.Values[f.Key] = inst.Values[f.Key]
				}
			}
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"instances": out})
}

type instanceRequest struct {
	Plugin         string            `json:"plugin"`
	Name           string            `json:"name"`
	Enabled        bool              `json:"enabled"`
	Values         map[string]string `json:"values"`
	CredentialRefs map[string]string `json:"credential_refs"`
}

func (s *Server) handleInstanceCreate(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req instanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	id, err := s.mgr.CreateInstance(user, req.Plugin, req.Name, req.Values, req.CredentialRefs, req.Enabled)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleInstanceUpdate(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	id := r.PathValue("id")
	var req instanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if err := s.mgr.UpdateInstance(user, id, req.Name, req.Values, req.CredentialRefs, req.Enabled); err != nil {
		if errors.Is(err, manager.ErrInstanceNotFound) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type testInstanceRequest struct {
	Plugin         string            `json:"plugin"`
	Values         map[string]string `json:"values"`
	CredentialRefs map[string]string `json:"credential_refs"`
}

// handleInstanceTest runs a plugin's Detect() once against the given
// settings without saving anything, for the "Test connection" button —
// bounded to a fixed timeout so a hanging/unreachable service can't hold
// the request open indefinitely.
func (s *Server) handleInstanceTest(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	var req testInstanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	active, reason, err := s.mgr.TestInstance(ctx, user, req.Plugin, req.Values, req.CredentialRefs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": active, "reason": reason})
}

func (s *Server) handleInstanceDelete(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	id := r.PathValue("id")
	if err := s.mgr.DeleteInstance(user, id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
