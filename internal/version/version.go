// Package version holds the build's version string.
package version

// Version is set at build time with
// -ldflags "-X github.com/AaronMachin/inout/internal/version.Version=...".
var Version = "dev"

// Source is the absolute path of the checkout the binary was built from, set
// at build time with -X github.com/AaronMachin/inout/internal/version.Source=....
// It is empty for a build that didn't set it.
var Source = ""
