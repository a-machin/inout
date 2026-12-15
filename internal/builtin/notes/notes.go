// Package notes is InOut's notes built-in: each tab's notes, Claude's
// record of each session, and Asks. It runs through the plugin host like
// any plugin, as `inout builtin notes`, with its space tabs' programs as
// `inout builtin notes <program>`.
package notes

import (
	_ "embed"
	"fmt"
	"io"
	"os"

	"github.com/AaronMachin/inout/internal/builtin/notes/view"
	"github.com/AaronMachin/inout/internal/notesview"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

//go:embed inout-plugin.toml
var manifest []byte

// Builtin is the notes built-in as the plugin host runs it.
func Builtin() pluginapi.Builtin {
	return pluginapi.Builtin{
		ID:       "notes",
		Manifest: manifest,
		Main:     Main,
		Programs: map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int{
			"edit": editProgram,
			"notebook": func(args []string, _ io.Reader, _, stderr io.Writer) int {
				if err := notesview.Run(args, os.Getenv); err != nil {
					fmt.Fprintln(stderr, "inout notebook:", err)
					return 1
				}
				return 0
			},
			"record": func([]string, io.Reader, io.Writer, io.Writer) int {
				return view.Run(os.Getenv)
			},
		},
	}
}

func init() { pluginapi.RegisterBuiltin(Builtin()) }
