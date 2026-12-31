// Package decisions is InOut's decisions built-in: a tab, a pane and a strip where
// Claude puts its questions and decisions for the person to answer. It runs through
// the plugin host like any plugin, as `inout builtin decisions`, with its panes, its
// tab and its Claude hook as `inout builtin decisions <program>`.
package decisions

import (
	"embed"
	"io"
	"log"
	"os"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

//go:embed inout-plugin.toml
var manifestTOML []byte

//go:embed instructions.md schemas
var files embed.FS

type program = func(args []string, stdin io.Reader, stdout, stderr io.Writer) int

// Builtin is the decisions built-in as the plugin host runs it.
func Builtin() pluginapi.Builtin {
	return pluginapi.Builtin{
		ID:          "decisions",
		Manifest:    manifestTOML,
		Files:       files,
		KeepsFolder: true, // the older add-on for Claude Code looks for it, and does nothing in a tab when it is there
		Main:        Main,
		Programs: map[string]program{
			"pane": func(args []string, _ io.Reader, _, stderr io.Writer) int {
				return exit(stderr, pane.Run(os.Getenv, len(args) == 1 && args[0] == "strip"))
			},
			"tab": func(_ []string, _ io.Reader, _, stderr io.Writer) int {
				return exit(stderr, runTab(os.Getenv))
			},
			// Never an error and never an exit code: a hook must not hold Claude up.
			"hook": func(_ []string, stdin io.Reader, stdout, _ io.Writer) int {
				home, _ := os.UserHomeDir()
				hook(stdin, stdout, os.Getenv, home)
				return 0
			},
		},
	}
}

func init() { pluginapi.RegisterBuiltin(Builtin()) }

// Main is `inout builtin decisions`, the plugin's process: it speaks the plugin API
// over stdin and stdout until InOut shuts it down.
func Main(stdin io.Reader, stdout, stderr io.Writer) int {
	logTo(stderr)
	return exit(stderr, run(stdin, stdout, os.Getenv("INOUT_PLUGIN_DATA")))
}

func exit(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	logTo(stderr)
	log.Print(err)
	return 1
}

func logTo(w io.Writer) {
	log.SetOutput(w)
	log.SetFlags(0)
	log.SetPrefix("decisions: ")
}
