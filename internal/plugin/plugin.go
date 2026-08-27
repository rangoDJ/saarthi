// Package plugin defines the interfaces every stat widget (built-in or
// optional) implements, and a process-wide registry that widgets add
// themselves to via init(). See docs/PLUGINS.md for how to write one.
package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Category marks whether a widget is always expected to work (Builtin) or
// depends on host hardware/software that might not be present (Optional).
// It's informational only — Detect is what actually gates activation.
type Category string

const (
	Builtin  Category = "builtin"
	Optional Category = "optional"
)

// Widget is implemented by every stat module.
type Widget interface {
	// ID is a stable slug used in the DB, API responses, and frontend DOM
	// ids (e.g. "cpu", "btrfs", "docker"). Must be unique across the registry.
	ID() string
	// Name is the human-readable label shown in the UI (e.g. "Btrfs Health").
	Name() string
	Category() Category
	// Detect reports whether this widget's dependencies are present on the
	// current host, and a human-readable reason when they are not (shown in
	// GET /api/plugins so users can tell why a widget is missing).
	Detect(ctx context.Context, cfg Config) (bool, string)
}

// Redetectable is implemented by widgets whose availability can change while
// the process is running (e.g. the Docker socket appearing/disappearing).
// If absent, Detect is only ever called once at startup.
type Redetectable interface {
	// RedetectInterval is how often Detect should be re-run. Zero means never.
	RedetectInterval() time.Duration
}

// Collector is implemented by widgets with a live, polled snapshot value.
type Collector interface {
	Widget
	// Interval is how often Collect runs; its result is cached as the
	// widget's latest value for GET /api/metrics.
	Interval() time.Duration
	Collect(ctx context.Context) (json.RawMessage, error)
}

// RouteProvider lets a widget expose its own HTTP endpoints, e.g. a mutating
// action like POST /api/btrfs/scrub/start.
type RouteProvider interface {
	Widget
	Routes() []Route
}

// Route describes one HTTP endpoint a widget wants mounted under /api/.
type Route struct {
	Method  string
	Path    string // relative to /api/, e.g. "/btrfs/scrub/start"
	Handler http.HandlerFunc
}

var registry []Widget

// Register adds a singleton, host-wide widget to the process-wide registry
// — for built-in stats (cpu, mem, net, disk, ...) where there is exactly
// one instance shared by every user, since they describe the host machine
// itself rather than anything user-specific. Called from each plugin
// package's init(). Panics on a duplicate ID — that's a build-time bug, not
// a runtime condition to recover from.
func Register(w Widget) {
	for _, existing := range registry {
		if existing.ID() == w.ID() {
			panic("plugin: duplicate widget id " + w.ID())
		}
	}
	registry = append(registry, w)
}

// All returns every registered singleton widget, in registration order.
func All() []Widget {
	out := make([]Widget, len(registry))
	copy(out, registry)
	return out
}

// Factory creates a fresh Widget instance. Used for plugin *types* that a
// user can instantiate multiple independent, separately-configured copies
// of (e.g. each user's own Traefik URL, each user's own weather location) —
// as opposed to Register's singletons, which describe the host itself.
type Factory func() Widget

var factories = map[string]factoryEntry{}

type factoryEntry struct {
	name string
	make Factory
}

// RegisterFactory adds a per-user-instantiable plugin type. typeID is the
// stable slug used to reference this plugin type from user-created
// instances (distinct from any particular instance's ID, which is chosen
// per-instance at creation time).
func RegisterFactory(typeID, name string, f Factory) {
	if _, exists := factories[typeID]; exists {
		panic("plugin: duplicate factory type id " + typeID)
	}
	factories[typeID] = factoryEntry{name: name, make: f}
}

// FactoryTypeInfo describes one instantiable plugin type, for the "add a
// widget" UI to list available options.
type FactoryTypeInfo struct {
	TypeID string
	Name   string
}

// FactoryTypes lists every registered instantiable plugin type.
func FactoryTypes() []FactoryTypeInfo {
	out := make([]FactoryTypeInfo, 0, len(factories))
	for id, e := range factories {
		out = append(out, FactoryTypeInfo{TypeID: id, Name: e.name})
	}
	return out
}

// Instantiable is implemented by every factory-created widget so the
// manager can assign it its per-instance registry ID right after creation.
type Instantiable interface {
	Widget
	SetID(id string)
}

// NewInstance creates a fresh Widget of the given plugin type and assigns
// it id, or (nil, false) if typeID isn't registered.
func NewInstance(typeID, id string) (Widget, bool) {
	e, ok := factories[typeID]
	if !ok {
		return nil, false
	}
	w := e.make()
	if inst, ok := w.(Instantiable); ok {
		inst.SetID(id)
	}
	return w, true
}
