// Package improvements is InOut's improvements built-in: a tab of the global
// float showing what the latest weekly run suggests changing in the user's
// instruction files, as a diff with a short summary on top. Each change is
// accepted or rejected there, and `inout improve apply` writes the accepted
// ones. The plugin's own process has nothing to do: the tab is a program of
// its own, `inout builtin improvements tab`.
package improvements

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"io"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

//go:embed inout-plugin.toml
var manifest []byte

// maxLine is the longest line InOut may send (protocol.MaxLine).
const maxLine = 16 << 20

// Builtin is the improvements built-in as the plugin host runs it.
func Builtin() pluginapi.Builtin {
	return pluginapi.Builtin{
		ID:       "improvements",
		Manifest: manifest,
		Main:     Main,
		Programs: map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int{
			"tab": tabProgram,
		},
	}
}

func init() { pluginapi.RegisterBuiltin(Builtin()) }

// Main is `inout builtin improvements`, the plugin's process: it answers
// initialize and shutdown, and passes over everything else.
func Main(stdin io.Reader, stdout, _ io.Writer) int {
	out := json.NewEncoder(stdout)
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" || len(m.ID) == 0 {
			continue
		}
		answer := map[string]any{"jsonrpc": "2.0", "id": m.ID}
		switch m.Method {
		case "initialize":
			answer["result"] = map[string]any{"api": 1, "subscribe": []string{}}
		case "shutdown":
			answer["result"] = nil
		default:
			answer["error"] = map[string]any{"code": -32601, "message": "no method " + m.Method}
		}
		if out.Encode(answer) != nil {
			return 1
		}
		if m.Method == "shutdown" {
			return 0
		}
	}
	if sc.Err() != nil {
		return 1
	}
	return 0
}
