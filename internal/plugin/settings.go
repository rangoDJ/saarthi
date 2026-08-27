package plugin

// FieldType hints the settings-page frontend how to render an input.
type FieldType string

const (
	FieldText   FieldType = "text"
	FieldURL    FieldType = "url"
	FieldSecret FieldType = "secret" // rendered as a password input, never echoed back by the API
)

// SettingField describes one value a Configurable widget needs from the
// user (e.g. a base URL and an API key for an external service).
type SettingField struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Type        FieldType `json:"type"`
	Required    bool      `json:"required"`
	Placeholder string    `json:"placeholder,omitempty"`
}

// Configurable is implemented by widgets that need user-supplied settings
// at runtime (typically external-service plugins: a base URL, an API key)
// rather than everything coming from environment variables at startup.
// The settings page (GET/POST /api/settings) introspects SettingsFields to
// render a generic form, and calls ApplySettings whenever the user saves.
type Configurable interface {
	Widget
	SettingsFields() []SettingField
	// ApplySettings validates and stores the given values (keyed by
	// SettingField.Key) for use by later Detect/Collect calls. Called once
	// at startup with whatever was last saved, and again on every save.
	ApplySettings(values map[string]string) error
}

// RequiresConfiguration reports whether a Configurable widget still has an
// unfilled required field, i.e. is not usable yet regardless of its
// enabled/disabled toggle.
func RequiresConfiguration(w Widget, values map[string]string) bool {
	c, ok := w.(Configurable)
	if !ok {
		return false
	}
	for _, f := range c.SettingsFields() {
		if f.Required && values[f.Key] == "" {
			return true
		}
	}
	return false
}
