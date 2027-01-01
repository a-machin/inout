// Package version holds the build's version string.
package version

// Version is set at build time with
// -ldflags "-X github.com/AaronMachin/inout/internal/version.Version=...".
var Version = "dev"

// Source is the absolute path of the checkout the binary was built from, set
// at build time with -X github.com/AaronMachin/inout/internal/version.Source=....
// It is empty for a build that didn't set it.
var Source = ""

// Downloaded is "yes" in a release's own program, which scripts/release builds.
// Only that one looks for a newer release by itself.
var Downloaded = ""

// Releases is where InOut's releases are. Only a build made to try the updater
// has another address, set as it's built and never by the environment, as an
// agent could change that.
var Releases = "https://github.com/a-machin/inout/releases"
