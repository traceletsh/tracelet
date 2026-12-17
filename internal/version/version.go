package version

// Set at build time via -ldflags -X.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

func String() string {
	return "tracelet " + Version + " (commit " + Commit + ", built " + Date + ")"
}
