// Package config loads application configuration from environment variables
// (all prefixed DASHBOARD_, matching the original Python implementation's
// convention) and assembles the plugin.Config passed to every widget.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

// Config is the full application configuration.
type Config struct {
	Plugin plugin.Config

	DBPath          string
	SettingsDir     string
	SampleInterval  time.Duration
	CollectInterval time.Duration
	RetentionDays   int

	ListenHost string
	ListenPort int

	AllowedHosts    map[string]struct{}
	AllowedNetworks []string // CIDR strings, parsed by the middleware package

	AuthToken string

	// AuthHeaderNames is one or more identity-header names, checked in
	// order — lets a deployment migrating between forward-auth proxies
	// (Authentik, Authelia, Traefik forward-auth, ...) accept either
	// without a redeploy. Populated by splitting DASHBOARD_AUTH_HEADER on
	// commas; almost always exactly one entry.
	AuthHeaderNames []string
	TrustAuthHeader bool
	// AuthHeaderTrustedCIDRs, if non-empty, restricts which remote
	// addresses identify() will accept the header from at all — on top of
	// TrustAuthHeader, not instead of it. Empty means "any remote", the
	// original behavior.
	AuthHeaderTrustedCIDRs []string
	// AuthNameHeader/AuthEmailHeader are optional passthrough headers an
	// SSO proxy may also set (e.g. Authentik's X-Authentik-Name /
	// X-Authentik-Email), surfaced via /api/me for display only — never
	// used for access control.
	AuthNameHeader  string
	AuthEmailHeader string
	// AuthGroupsHeader/AuthAdminGroup implement a minimal admin flag: if
	// AuthGroupsHeader is set and its comma-separated value (from the SSO
	// proxy) contains AuthAdminGroup, the request is marked admin in
	// auth.Meta.IsAdmin. Nothing in this build gates on it yet — it's a
	// foundation for a future admin-only route.
	AuthGroupsHeader string
	AuthAdminGroup   string
	// AuthHeaderExclusive, when true, makes identify() only ever trust the
	// forward-auth header — the local session-cookie fallback is not
	// consulted at all, even if a local account/session exists. Use this
	// to enforce "SSO only" once a proxy is fully in place.
	AuthHeaderExclusive bool
	// AuthentikLogoutURL, if set, is where /logout sends the browser after
	// clearing saarthi's own session — clearing only the local cookie is a
	// no-op for a forward-auth session, which persists at the proxy.
	AuthentikLogoutURL string
	// AuthentikOutpostHealthURL, if set, is pinged by GET /api/auth-health
	// to report whether the forward-auth proxy itself looks reachable —
	// independent of whether any particular request carried its header.
	AuthentikOutpostHealthURL string

	AccountsPath string
	AllowSignups bool

	LogLevel string
}

func env(name, def string) string {
	if v, ok := os.LookupEnv(name); ok && v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) (int, error) {
	v := env(name, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid integer %q: %w", name, v, err)
	}
	return n, nil
}

func envBool(name string, def bool) (bool, error) {
	v := env(name, "")
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: invalid boolean %q: %w", name, v, err)
	}
	return b, nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRe.ReplaceAllString(s, "_")
	return strings.Trim(s, "_")
}

// parseDisks parses "label:device:mountpoint,label2:device2:mountpoint2".
// Mountpoints may themselves contain ':' on some platforms, so device and
// mountpoint are split greedily: label and device are the first two fields,
// everything after the second ':' is the mountpoint.
func parseDisks(raw string) ([]plugin.DiskSpec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []plugin.DiskSpec
	seen := map[string]bool{}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, ":", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("DASHBOARD_DISKS: invalid entry %q, expected label:device:mountpoint", entry)
		}
		label, device, mount := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if label == "" || device == "" || mount == "" {
			return nil, fmt.Errorf("DASHBOARD_DISKS: invalid entry %q, all three fields are required", entry)
		}
		id := slugify(label)
		if id == "" {
			return nil, fmt.Errorf("DASHBOARD_DISKS: label %q produces an empty id after slugifying", label)
		}
		if seen[id] {
			return nil, fmt.Errorf("DASHBOARD_DISKS: duplicate disk id %q (from label %q) — labels must be unique", id, label)
		}
		seen[id] = true
		out = append(out, plugin.DiskSpec{ID: id, Label: label, Device: device, Mountpoint: mount})
	}
	return out, nil
}

// Load reads configuration from the environment. It fails fast (returns an
// error) on malformed values rather than silently falling back, since these
// are typically fixed once at deploy time and a startup crash with a clear
// message beats a dashboard that's silently misconfigured.
func Load() (*Config, error) {
	disks, err := parseDisks(env("DASHBOARD_DISKS", ""))
	if err != nil {
		return nil, err
	}

	sampleSec, err := envInt("DASHBOARD_SAMPLE_INTERVAL", 60)
	if err != nil {
		return nil, err
	}
	collectSec, err := envInt("DASHBOARD_COLLECT_INTERVAL", 2)
	if err != nil {
		return nil, err
	}
	retentionDays, err := envInt("DASHBOARD_RETENTION_DAYS", 30)
	if err != nil {
		return nil, err
	}
	port, err := envInt("DASHBOARD_PORT", 8090)
	if err != nil {
		return nil, err
	}
	rebootEnabled, err := envBool("DASHBOARD_ENABLE_REBOOT", false)
	if err != nil {
		return nil, err
	}
	allowSignups, err := envBool("DASHBOARD_ALLOW_SIGNUPS", true)
	if err != nil {
		return nil, err
	}
	// Default false: trusting a client-supplied identity header is only
	// safe when a reverse proxy is guaranteed to strip/overwrite it before
	// forwarding, which this process has no way to verify on its own. An
	// operator running a forward-auth proxy (Authentik, Authelia, ...) must
	// opt in explicitly rather than have it silently trusted just because
	// DASHBOARD_AUTH_HEADER has its default value — otherwise anyone able
	// to reach this port directly could set that header themselves and be
	// authenticated as any user, bypassing local login entirely.
	trustAuthHeader, err := envBool("DASHBOARD_TRUST_AUTH_HEADER", false)
	if err != nil {
		return nil, err
	}
	authHeaderExclusive, err := envBool("DASHBOARD_AUTH_HEADER_EXCLUSIVE", false)
	if err != nil {
		return nil, err
	}

	var authHeaderNames []string
	for _, h := range strings.Split(env("DASHBOARD_AUTH_HEADER", "X-Authentik-Username"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			authHeaderNames = append(authHeaderNames, h)
		}
	}

	var authHeaderTrustedCIDRs []string
	for _, c := range strings.Split(env("DASHBOARD_AUTH_HEADER_TRUSTED_PROXIES", ""), ",") {
		if c = strings.TrimSpace(c); c != "" {
			authHeaderTrustedCIDRs = append(authHeaderTrustedCIDRs, c)
		}
	}

	allowedHosts := map[string]struct{}{}
	var allowedNetworks []string
	for _, h := range strings.Split(env("DASHBOARD_ALLOWED_HOSTS", ""), ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if strings.Contains(h, "/") {
			allowedNetworks = append(allowedNetworks, h)
		} else {
			allowedHosts[h] = struct{}{}
		}
	}

	cfg := &Config{
		Plugin: plugin.Config{
			Disks:            disks,
			BtrfsMount:       env("DASHBOARD_BTRFS_MOUNT", ""),
			BtrfsDevice:      env("DASHBOARD_BTRFS_DEVICE", ""),
			BtrfsLabel:       env("DASHBOARD_BTRFS_LABEL", ""),
			DockerSocketPath: env("DASHBOARD_DOCKER_SOCKET", "/var/run/docker.sock"),
			NetIfaceOverride: env("DASHBOARD_NET_IFACE", ""),
			RebootEnabled:    rebootEnabled,
		},
		DBPath:          env("DASHBOARD_DB", "metrics.db"),
		SettingsDir:     env("DASHBOARD_SETTINGS_DIR", "data"),
		SampleInterval:  time.Duration(sampleSec) * time.Second,
		CollectInterval: time.Duration(collectSec) * time.Second,
		RetentionDays:   retentionDays,
		ListenHost:      env("DASHBOARD_HOST", "0.0.0.0"),
		ListenPort:      port,
		AllowedHosts:    allowedHosts,
		AllowedNetworks: allowedNetworks,
		AuthToken:                 env("DASHBOARD_TOKEN", ""),
		AuthHeaderNames:           authHeaderNames,
		TrustAuthHeader:           trustAuthHeader,
		AuthHeaderTrustedCIDRs:    authHeaderTrustedCIDRs,
		AuthNameHeader:            env("DASHBOARD_AUTH_NAME_HEADER", ""),
		AuthEmailHeader:           env("DASHBOARD_AUTH_EMAIL_HEADER", ""),
		AuthGroupsHeader:          env("DASHBOARD_AUTH_GROUPS_HEADER", ""),
		AuthAdminGroup:            env("DASHBOARD_AUTH_ADMIN_GROUP", ""),
		AuthHeaderExclusive:       authHeaderExclusive,
		AuthentikLogoutURL:        env("DASHBOARD_AUTHENTIK_LOGOUT_URL", ""),
		AuthentikOutpostHealthURL: env("DASHBOARD_AUTHENTIK_OUTPOST_HEALTH_URL", ""),
		AccountsPath:              env("DASHBOARD_ACCOUNTS_FILE", filepath.Join(env("DASHBOARD_SETTINGS_DIR", "data"), "accounts.json")),
		AllowSignups:              allowSignups,
		LogLevel:                  env("DASHBOARD_LOG_LEVEL", "INFO"),
	}
	return cfg, nil
}

// DangerousExposure mirrors the Python implementation's fail-safe: if we're
// listening on all interfaces and have neither a shared secret nor a host
// allowlist, anyone who can reach the port can hit state-changing routes, so
// those routes must be hard-disabled rather than silently exposed.
func (c *Config) DangerousExposure() bool {
	listensAll := c.ListenHost == "0.0.0.0" || c.ListenHost == "::" || c.ListenHost == ""
	return listensAll && c.AuthToken == "" && len(c.AllowedHosts) == 0 && len(c.AllowedNetworks) == 0
}
