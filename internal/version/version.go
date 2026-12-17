// Package version holds the build version, set at link time.
package version

// Version is overridden by the build with -ldflags "-X .../internal/version.Version=...".
var Version = "dev"
