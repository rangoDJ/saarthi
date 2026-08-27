package plugin

// DiskSpec describes one disk a user wants monitored.
type DiskSpec struct {
	ID         string // slugified Label, unique, used in DB rows and DOM ids
	Label      string
	Device     string
	Mountpoint string
}

// Config is the subset of application configuration widgets need to detect
// their dependencies and collect data. internal/config.Load builds this from
// environment variables (and an optional YAML file); it is passed by value
// into every Widget.Detect call and stored by collectors that need it.
type Config struct {
	Disks []DiskSpec

	BtrfsMount  string
	BtrfsDevice string
	BtrfsLabel  string

	DockerSocketPath string

	NetIfaceOverride string

	RebootEnabled bool
}
