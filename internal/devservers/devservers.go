// Package devservers is the list of programs a project needs running, such as
// its site: servers.json in the project's folder. It only reads, checks and
// writes the list. The server starts what's on it, once the user has agreed.
package devservers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/AaronMachin/inout/internal/store"
)

const (
	maxFile    = 1 << 20
	maxServers = 20
	// maxCommand keeps a command short enough to read whole in the question
	// about it, so nothing in it is out of sight.
	maxCommand = 500
)

// Entry is one program on the list.
type Entry struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	// Folder is where it runs, inside the checkout unless it's a full path.
	Folder string `json:"folder,omitempty"`
	// Port is where it answers once it's up, 0 for a program that has none.
	// With PerWorktree it's the first of the Ports they're given.
	Port int `json:"port,omitempty"`
	// URL is its address, when that isn't http://localhost:<port>.
	URL string `json:"url,omitempty"`
	// PerWorktree is that each checkout of the repo has one of its own, on a
	// port of its own, which goes in place of PortMark in Command and URL.
	PerWorktree bool `json:"perWorktree,omitempty"`
}

const (
	// PortMark is where a server's port goes, for one with PerWorktree.
	PortMark = "{port}"
	// Ports is how many ports from its own up an entry with PerWorktree may use.
	Ports = 20
)

// ForPort is e as it runs on port: with PortMark filled in, and PORT set for it.
func (e Entry) ForPort(port int) Entry {
	n := strconv.Itoa(port)
	command := []string{"env", "PORT=" + n}
	for _, w := range e.Command {
		command = append(command, strings.ReplaceAll(w, PortMark, n))
	}
	e.Command, e.Port, e.URL = command, port, strings.ReplaceAll(e.URL, PortMark, n)
	return e
}

// InRange is whether port is one e may be given.
func (e Entry) InRange(port int) bool { return port >= e.Port && port < e.Port+Ports }

// SaysPort is whether e's command has PortMark in it.
func (e Entry) SaysPort() bool {
	return slices.ContainsFunc(e.Command, func(w string) bool { return strings.Contains(w, PortMark) })
}

// CheckNew is Check for an entry that's being put on the list. A list that has
// the words already is still read.
func (e Entry) CheckNew() error {
	if !e.PerWorktree && (e.SaysPort() || strings.Contains(e.URL, PortMark)) {
		return fmt.Errorf("%s says %s, which InOut fills in only for a server with --per-worktree", e.Name, PortMark)
	}
	return e.Check()
}

var names = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)

// Check is what's wrong with e.
func (e Entry) Check() error {
	if !names.MatchString(e.Name) {
		return fmt.Errorf("%q can't be a server's name: it's up to 24 small letters, numbers and dashes, such as web", e.Name)
	}
	if len(e.Command) == 0 || strings.TrimSpace(e.Command[0]) == "" {
		return fmt.Errorf("%s needs a command to run", e.Name)
	}
	if strings.HasPrefix(e.Command[0], "-") {
		return fmt.Errorf("%s's command starts with a dash, so the shell would take it as its own option", e.Name)
	}
	if n := len([]rune(Quote(e.Command))); n > maxCommand {
		return fmt.Errorf("%s's command is %d characters and can be %d: put it in a script", e.Name, n, maxCommand)
	}
	for _, s := range append([]string{e.Folder, e.URL}, e.Command...) {
		if !shows(s) {
			return fmt.Errorf("%s has a character in it that doesn't show, so it couldn't be read before saying yes", e.Name)
		}
	}
	if e.Folder != "" && !filepath.IsAbs(e.Folder) && !filepath.IsLocal(e.Folder) {
		return fmt.Errorf("%s's folder %q is outside the checkout: give a full path", e.Name, e.Folder)
	}
	if e.Port < 0 || e.Port > 65535 {
		return fmt.Errorf("%s's port is a number from 1 to 65535", e.Name)
	}
	switch {
	case e.PerWorktree && e.Port == 0:
		return fmt.Errorf("%s needs a port, the first of the %d that InOut gives out to its worktrees", e.Name, Ports)
	case e.PerWorktree && e.Port+Ports-1 > 65535:
		return fmt.Errorf("%s's port is too high: InOut gives out the %d from it up", e.Name, Ports)
	case e.PerWorktree && filepath.IsAbs(e.Folder):
		return fmt.Errorf("%s's folder has to be one in the checkout, as each worktree runs its own", e.Name)
	case e.PerWorktree && e.URL != "" && !strings.Contains(e.URL, PortMark):
		return fmt.Errorf("%s's url needs %s in it, as each worktree's has a port of its own", e.Name, PortMark)
	}
	if e.PerWorktree {
		e.URL = strings.ReplaceAll(e.URL, PortMark, strconv.Itoa(e.Port))
	}
	if e.URL != "" {
		u, err := url.Parse(e.URL)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("%s's url starts with http:// or https://", e.Name)
		}
		if e.Port == 0 {
			return fmt.Errorf("%s needs a port as well as its url, to tell when it's up", e.Name)
		}
	}
	return nil
}

// brailleBlank counts as printable and has no dots.
const brailleBlank = '\u2800'

// shows is whether every character of s can be seen.
func shows(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) || r == unicode.ReplacementChar || r == brailleBlank ||
			unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return false
		}
	}
	return true
}

// Same is whether e and o are the same in every part.
func (e Entry) Same(o Entry) bool { return reflect.DeepEqual(e, o) }

// Address is where e answers, "" for one with no port.
func (e Entry) Address() string {
	switch {
	case e.URL != "":
		return e.URL
	case e.Port != 0:
		return "http://localhost:" + strconv.Itoa(e.Port)
	}
	return ""
}

// Dir is the folder e runs in from the checkout root, "" when it needs one
// and there is none.
func (e Entry) Dir(root string) string {
	if filepath.IsAbs(e.Folder) {
		return filepath.Clean(e.Folder)
	}
	if root == "" {
		return ""
	}
	return filepath.Join(root, e.Folder)
}

var plain = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Quote is words to read, so that no two lists of them look the same: one that
// isn't plain is in quotes, with letters outside ASCII, which can look like
// others, and spaces in a row written as their codes. It's never run.
func Quote(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		switch {
		case plain.MatchString(w):
			out[i] = w
		case strconv.QuoteToASCII(w) != `"`+escaped.Replace(w)+`"` || strings.Contains(w, "  "):
			out[i] = strings.ReplaceAll(strconv.QuoteToASCII(w), "  ", `\x20\x20`)
		default:
			out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

// escaped is what QuoteToASCII does to a word of ASCII that all shows.
var escaped = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

type file struct {
	Servers []Entry `json:"servers"`
}

// Read is the list in path, empty when there's no such file. One thing wrong
// refuses the whole list, as what was meant can't be told.
func Read(path string) ([]Entry, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, fmt.Errorf("%s isn't an ordinary file of a sensible size", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f file
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields() // writing the list again would lose them
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s doesn't read: %w", path, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s has something after the list", path)
	}
	if err := check(f.Servers); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f.Servers, nil
}

func check(list []Entry) error {
	if len(list) > maxServers {
		return fmt.Errorf("a project can have %d servers", maxServers)
	}
	seen := map[string]bool{}
	for _, e := range list {
		if err := e.Check(); err != nil {
			return err
		}
		if seen[e.Name] {
			return fmt.Errorf("there are two servers called %s", e.Name)
		}
		seen[e.Name] = true
	}
	return nil
}

// Write replaces the list in path.
func Write(path string, list []Entry) error {
	if err := check(list); err != nil {
		return err
	}
	if list == nil {
		list = []Entry{}
	}
	data, err := json.MarshalIndent(file{list}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.WriteFile(path, append(data, '\n'))
}

// Find is the one called name in list.
func Find(list []Entry, name string) (Entry, bool) {
	for _, e := range list {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}
