// Package links is InOut's links built-in: every link seen in a tab (web
// links, pull requests, artifacts and files) in a list dropped with the
// prefix then l, newest first, with pins kept at the top. It runs through
// the plugin host like any plugin, as `inout builtin links`.
package links

import (
	_ "embed"
	"io"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

//go:embed inout-plugin.toml
var manifest []byte

// Builtin is the links built-in as the plugin host runs it.
func Builtin() pluginapi.Builtin {
	return pluginapi.Builtin{
		ID:       "links",
		Manifest: manifest,
		Main:     Main,
		Programs: map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int{
			"file": fileProgram,
		},
	}
}

func init() { pluginapi.RegisterBuiltin(Builtin()) }
