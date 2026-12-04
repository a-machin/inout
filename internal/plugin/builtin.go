package plugin

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/AaronMachin/inout/internal/paths"
)

// Builtin is a plugin compiled into the inout binary. Manifest is its
// inout-plugin.toml, without a [run] table: InOut runs it as "inout builtin
// <id>". Main is what that runs. Programs are its other programs, such as a
// space's or a panel's, each run as "inout builtin <id> <name> [args]": in
// the manifest, a space's or panel's command is the words after "inout
// builtin <id>" (["record"]).
type Builtin struct {
	ID       string
	Manifest []byte
	Main     func(stdin io.Reader, stdout, stderr io.Writer) int
	Programs map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
}

var (
	builtinMu sync.Mutex
	builtins  []Builtin
)

// RegisterBuiltin adds b. A built-in's own package calls it from init. A
// second built-in with the same id replaces the first.
func RegisterBuiltin(b Builtin) {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	builtins = slices.DeleteFunc(builtins, func(o Builtin) bool { return o.ID == b.ID })
	builtins = append(builtins, b)
}

// ForgetBuiltin takes id out again. It is for tests.
func ForgetBuiltin(id string) {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	builtins = slices.DeleteFunc(builtins, func(o Builtin) bool { return o.ID == id })
}

// Builtins is every registered built-in, by id.
func Builtins() []Builtin {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	out := slices.Clone(builtins)
	slices.SortFunc(out, func(a, b Builtin) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	return out
}

// FindBuiltin is the built-in with this id.
func FindBuiltin(id string) (Builtin, bool) {
	for _, b := range Builtins() {
		if b.ID == id {
			return b, true
		}
	}
	return Builtin{}, false
}

// IsBuiltin says whether id is a registered built-in.
func IsBuiltin(id string) bool {
	_, ok := FindBuiltin(id)
	return ok
}

// BuiltinManifest is b's manifest as InOut runs it: its run command is the
// inout binary's "builtin <id>", each space's and panel's command has that
// put before it, and Dir is the empty folder <state>/plugins/builtin-<id>,
// made if it isn't there.
func BuiltinManifest(b Builtin) (*Manifest, error) {
	dir := filepath.Join(paths.Plugins(), "builtin-"+b.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("make its folder: %w", err)
	}
	bin := os.Getenv("INOUT_BIN")
	if bin == "" {
		var err error
		if bin, err = os.Executable(); err != nil {
			return nil, fmt.Errorf("find the inout binary: %w", err)
		}
	}
	run := []string{bin, "builtin", b.ID}
	m, err := parseFS(b.Manifest, dir, os.DirFS(dir), run)
	if err != nil {
		return nil, err
	}
	if m.ID != b.ID {
		return nil, fmt.Errorf("its manifest says id %s, but it is registered as %s", m.ID, b.ID)
	}
	for i := range m.Spaces {
		m.Spaces[i].Command = append(slices.Clone(run), m.Spaces[i].Command...)
	}
	for i := range m.Panels {
		m.Panels[i].Command = append(slices.Clone(run), m.Panels[i].Command...)
	}
	return m, nil
}
