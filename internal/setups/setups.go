// Package setups is what inout config and the settings page both say and do
// with a setup file, so that the two can't differ. internal/setupfile works out
// and makes the changes.
package setups

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
)

// Name is the file a setup is saved as when none is named.
const Name = "inout-setup.json"

// Row is one thing under a heading: its name, and what there is to say of it.
type Row struct{ Name, Says string }

func (r Row) String() string {
	if r.Says == "" {
		return r.Name
	}
	return r.Name + ": " + r.Says
}

// Part is a heading and what's under it.
type Part struct {
	Heading string
	Rows    []Row
}

// Tilde is path with home at its start written as ~.
func Tilde(path, home string) string {
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

// Path is file as typed or dropped on a terminal, which quotes it or puts a \
// before a space, in full. It looks for the file, so it isn't for a key.
func Path(file, home string) string {
	file = strings.TrimSpace(file)
	if n := len(file); n > 1 && (file[0] == '\'' || file[0] == '"') && file[n-1] == file[0] {
		file = file[1 : n-1]
	} else if _, err := os.Stat(file); err != nil {
		var b strings.Builder
		for i := 0; i < len(file); i++ {
			if file[i] == '\\' && i+1 < len(file) {
				i++
			}
			b.WriteByte(file[i])
		}
		file = b.String()
	}
	if strings.HasPrefix(file, "~/") {
		file = filepath.Join(home, file[2:])
	}
	return file
}

// From says where a setup came from.
func From(p setupfile.Plan) string {
	from := "A setup"
	if p.From.OS != "" {
		from += " from " + p.From.OS
	}
	if p.From.Saved != "" {
		from += ", saved " + p.From.Saved
	}
	return from + "."
}

// Runs is what a setup would have InOut run, and tell an agent, in words.
func Runs(runs []setupfile.Run) []Row {
	var rows []Row
	for _, r := range runs {
		rows = append(rows, Row{upperFirst(r.What), r.Does})
	}
	return rows
}

// Changes is what becomes of settings, in words.
func Changes(all []setupfile.Change) []Row {
	var rows []Row
	for _, s := range all {
		rows = append(rows, Row{s.What, s.Was + " → " + s.Now})
	}
	return rows
}

// Unsaid is rows without what looks like a password. It's for undoing, which
// puts back what was here. What a setup brings is always said, as somebody has
// to see what it would start before they say yes.
func Unsaid(rows []Row) []Row {
	out := slices.Clone(rows)
	for i, r := range out {
		if raw, err := json.Marshal(r.Says); err != nil || setupfile.LooksSecret("", raw) {
			out[i].Says = "not shown, as it looks like it has a password in it"
		}
	}
	return out
}

// Parts is what loading p would do, in words.
func Parts(p setupfile.Plan) []Part {
	var out []Part
	add := func(heading string, rows []Row) {
		if len(rows) > 0 {
			out = append(out, Part{heading, rows})
		}
	}
	rows := Changes(p.Settings)
	for _, f := range p.Files {
		says := "new"
		switch f.Was {
		case "":
		case "yours here":
			says = "replaces the different one you have here"
		default:
			says = "replaces " + f.Was
		}
		if !strings.HasPrefix(f.What, "role ") && f.Now != "" {
			says += " (" + f.Now + ")"
		}
		rows = append(rows, Row{upperFirst(f.What), says})
	}
	add("It would change these here:", rows)
	add("These start programs, or tell an agent what to do. Only say yes if you trust where the file came from:", Runs(p.Runs))
	add("These don't fit here, so what this computer has stays. To get one, put right what's missing and load the file again:", left(p.Left))
	rows = nil
	for _, k := range p.Kept {
		rows = append(rows, Row{upperFirst(k.What), k.Now})
	}
	add("These are only set on this computer, and stay:", rows)
	return out
}

func left(all []setupfile.Left) (rows []Row) {
	for _, l := range all {
		rows = append(rows, Row{upperFirst(l.What), l.Why})
	}
	return rows
}

// Later is what a load of p changes only later, in sentences.
func Later(p setupfile.Plan) (out []string) {
	for _, when := range []struct {
		applies settings.Applies
		says    string
	}{{settings.NewTabs, "For tabs opened from now on"}, {settings.NextStart, "When InOut's server next starts"}} {
		var names []string
		for _, s := range p.Settings {
			if s.Applies == when.applies {
				names = append(names, s.What)
			}
		}
		if len(names) > 0 {
			out = append(out, when.says+": "+strings.Join(names, ", ")+".")
		}
	}
	return out
}

// NothingToChange is said of a plan that would change nothing.
const NothingToChange = "There is nothing to change: this computer already has the rest."

// ReadItThrough is said of a file just saved.
const ReadItThrough = "It's text: read it through before you give it to anyone, as a password written in words wouldn't be noticed."

// Saved is a setup having been saved.
type Saved struct {
	Says   string // what's in it and where it is
	Hidden string // what was left out as it could be a password, "" for nothing
	Left   []Row  // what else was
}

// ErrThere is for a file that's a setup saved before, which is only written
// over after a yes.
var ErrThere = errors.New("is a setup saved before")

// Save writes this computer's setup to file, a full path. Only a setup is ever
// written over, and only with replace.
func Save(c setupfile.Computer, file string, replace bool) (Saved, error) {
	data, f, all, err := c.Save()
	if err != nil {
		return Saved{}, err
	}
	shown := Tilde(file, c.Home)
	if _, err := os.Lstat(file); err == nil {
		if _, err := setupfile.Read(file); err != nil {
			return Saved{}, fmt.Errorf("%s is already there and isn't a setup, so it was left alone. Give another name", shown)
		}
		if !replace {
			return Saved{}, fmt.Errorf("%s %w", shown, ErrThere)
		}
	}
	if err := write(file, data); err != nil {
		return Saved{}, err
	}
	parts, _, _ := settings.Parts(f.Settings)
	out := Saved{Says: fmt.Sprintf("Saved this setup to %s: %s, %s, %s and %s.", shown, count(len(parts), "setting"),
		count(len(f.Folders["themes"]), "theme"), count(len(f.Folders["agents"]), "agent"), count(len(f.Folders["roles"]), "role"))}
	var hidden []string
	rest := slices.DeleteFunc(slices.Clone(all), func(l setupfile.Left) bool {
		if l.Why == setupfile.MayBeSecret {
			hidden = append(hidden, l.What)
		}
		return l.Why == setupfile.MayBeSecret
	})
	if len(hidden) > 0 {
		out.Hidden = "Left out, as they could be passwords: " + strings.Join(hidden, ", ") + ". Set them on the other computer, in Settings."
	}
	out.Left = left(rest)
	return out, nil
}

// write writes the file in one step, only for its owner to read.
func write(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".inout-setup-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func count(n int, what string) string {
	switch n {
	case 0:
		return "no " + what + "s"
	case 1:
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
