package plugin

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/AaronMachin/inout/internal/paths"
)

// Builtin is a plugin compiled into the inout binary. Manifest is its
// inout-plugin.toml, without a [run] table: InOut runs it as "inout builtin
// <id>". Main is what that runs. Programs are its other programs, such as a
// space's, a panel's or a Claude hook's, each run as "inout builtin <id> <name>
// [args]": in the manifest, such a command is the words after "inout builtin
// <id>" (["record"]).
type Builtin struct {
	ID       string
	Manifest []byte
	Main     func(stdin io.Reader, stdout, stderr io.Writer) int
	Programs map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
	// Files has what the manifest names: its tools' input schemas and its
	// instructions. One that names none leaves it out.
	Files fs.FS
	// KeepsFolder has <state>/plugins/<id> there while it's on, for something
	// outside InOut that looks for it (see keepFolder).
	KeepsFolder bool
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
// inout binary's "builtin <id>", each space's, panel's and Claude hook's
// command has that put before it, and Dir is the empty folder <state>/plugins/builtin-<id>,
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
	files := b.Files
	if files == nil {
		files = os.DirFS(dir)
	}
	m, err := parseFS(b.Manifest, dir, files, run)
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
	for i := range m.ClaudeHooks {
		m.ClaudeHooks[i].Command = append(slices.Clone(run), m.ClaudeHooks[i].Command...)
	}
	return m, nil
}

// keepFolder has b's folder by its own id there while b is on, and not once
// it's off. The older Decisions add-on for Claude Code looks for it in an InOut
// tab and does nothing when it's there, so the two never both run. One with
// something in it, or a link to a plugin's code from before it was built in, is
// left as it is.
func keepFolder(b Builtin, on bool) {
	dir := paths.PluginDir(b.ID)
	at, err := os.Lstat(dir)
	link := err == nil && at.Mode()&os.ModeSymlink != 0
	switch {
	case !on:
		if err == nil && at.IsDir() {
			os.Remove(dir) // which leaves one with something in it
		}
	case link:
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) && os.Remove(dir) == nil { // its code has gone
			os.MkdirAll(dir, 0o755)
		}
	default:
		os.MkdirAll(dir, 0o755)
	}
}
