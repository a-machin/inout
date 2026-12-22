// Package draftedit lets InOut read and replace what's typed in Claude Code's
// prompt box. Claude's ctrl+g writes the box to a file and runs $VISUAL on
// it, so a Claude tab's VISUAL is a script here that asks InOut first and
// otherwise runs the user's own editor just as Claude would have.
package draftedit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/paths"
)

// EditorEnv names the user's own editor to the script.
const EditorEnv = "INOUT_EDITOR"

// Dir holds the scripts, one for each editor's name.
func Dir() string { return filepath.Join(paths.StateDir(), "editor") }

// Env is base for a program started as argv, and whether the program's
// drafts can be read. Only claude's VISUAL is changed. inout is the program
// the script runs. When the script can't be set up base comes back as it
// was, and the user's editor works as before.
func Env(base, argv []string, inout string) ([]string, bool) {
	var visual, editor, earlier string
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "VISUAL":
			visual = v
		case "EDITOR":
			editor = v
			out = append(out, kv)
		case EditorEnv:
			earlier = v // the editor of the tab this InOut was started in
		default:
			out = append(out, kv)
		}
	}
	command := strings.TrimSpace(visual)
	if name, args, _ := strings.Cut(command, " "); earlier != "" && filepath.Base(filepath.Dir(name)) == "editor" && filepath.Base(name) == filepath.Base(earlier) {
		command = strings.TrimSpace(earlier + " " + args)
	}
	given := out
	if command != "" {
		given = append(out[:len(out):len(out)], "VISUAL="+command)
	}
	if len(argv) == 0 || filepath.Base(argv[0]) != "claude" {
		return given, false
	}
	if command == "" {
		command = strings.TrimSpace(editor)
	}
	if command == "" {
		command = usual()
	}
	program, args, _ := strings.Cut(command, " ")
	script := filepath.Join(Dir(), filepath.Base(program))
	// Claude splits VISUAL into words, and what it makes of a quote is its own.
	if strings.ContainsAny(command, `"'\`) || strings.ContainsAny(script, " \t\"'\\") || inout == "" {
		return given, false
	}
	if err := write(script, inout); err != nil {
		return given, false
	}
	return append(out, "VISUAL="+strings.TrimSpace(script+" "+args), EditorEnv+"="+program), true
}

// usual is the editor Claude Code picks when none is set.
func usual() string {
	for _, e := range []string{"code", "vi", "nano"} {
		if _, err := exec.LookPath(e); err == nil {
			if e == "code" {
				return "code -w"
			}
			return e
		}
	}
	return "vi"
}

// write puts the script at path, by a rename: another tab's Claude may be
// running it.
func write(path, inout string) error {
	quoted := "'" + strings.ReplaceAll(inout, "'", `'\''`) + "'"
	text := fmt.Sprintf(`#!/bin/sh
# Written by InOut. Claude Code runs this for ctrl+g. It lets InOut improve a
# prompt, and otherwise opens your own editor.
if [ -x %[1]s ]; then exec %[1]s edit-draft "$@"; fi
exec "$%[2]s" "$@"
`, quoted, EditorEnv)
	if now, err := os.ReadFile(path); err == nil && string(now) == text {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".script-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o700)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	return err
}
