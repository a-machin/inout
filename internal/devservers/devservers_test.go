package devservers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func web() Entry {
	return Entry{Name: "web", Command: []string{"npm", "run", "dev"}, Folder: "site", Port: 5173}
}

func TestWhatCanBeOnTheList(t *testing.T) {
	if err := web().Check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Entry){
		"no name":                  func(e *Entry) { e.Name = "" },
		"a path as a name":         func(e *Entry) { e.Name = "../web" },
		"no command":               func(e *Entry) { e.Command = nil },
		"a blank command":          func(e *Entry) { e.Command = []string{" "} },
		"a command too long":       func(e *Entry) { e.Command = []string{"echo", strings.Repeat("a", 600)} },
		"a line break":             func(e *Entry) { e.Command = []string{"echo", "a\nb"} },
		"an escape":                func(e *Entry) { e.Command = []string{"echo", "\x1b[8m"} },
		"text that turns round":    func(e *Entry) { e.Command = []string{"echo", "\u202eoops"} },
		"bytes that aren't text":   func(e *Entry) { e.Command = []string{"echo", "\xff"} },
		"a folder outside":         func(e *Entry) { e.Folder = "../other" },
		"a port that can't be":     func(e *Entry) { e.Port = 70000 },
		"a url that isn't http":    func(e *Entry) { e.URL = "file:///etc" },
		"a url and nothing to ask": func(e *Entry) { e.URL, e.Port = "http://recipe.test", 0 },
	} {
		e := web()
		change(&e)
		if e.Check() == nil {
			t.Errorf("%s is let through: %+v", name, e)
		}
	}
}

func TestTheListIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recipe", "servers.json")
	if list, err := Read(path); err != nil || len(list) != 0 {
		t.Fatalf("no file gives %v, %v", list, err)
	}
	if err := Write(path, []Entry{web(), {Name: "api", Command: []string{"go", "run", "."}}}); err != nil {
		t.Fatal(err)
	}
	list, err := Read(path)
	if err != nil || len(list) != 2 || !list[0].Same(web()) {
		t.Fatalf("got %+v, %v", list, err)
	}
	if err := Write(path, []Entry{web(), web()}); err == nil {
		t.Error("two of one name are written")
	}
}

func TestAListThatIsntRight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servers.json")
	for name, text := range map[string]string{
		"not JSON":         `{"servers":`,
		"a word it hasn't": `{"servers":[{"name":"web","command":["a"],"prot":1}]}`,
		"two of a name":    `{"servers":[{"name":"web","command":["a"]},{"name":"web","command":["b"]}]}`,
		"more after it":    `{"servers":[]} {}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil || !strings.Contains(err.Error(), "servers.json") {
			t.Errorf("%s: %v", name, err)
		}
	}
	os.Remove(path)
	if err := os.Symlink("/dev/zero", path); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Error("a link is followed")
	}
}

func TestWhereItRunsAndAnswers(t *testing.T) {
	e := web()
	if got := e.Dir("/code/recipe"); got != "/code/recipe/site" {
		t.Errorf("runs in %s", got)
	}
	if got := e.Dir(""); got != "" {
		t.Errorf("with no checkout it runs in %s", got)
	}
	if e.Folder = "/srv/site"; e.Dir("") != "/srv/site" {
		t.Errorf("a full path runs in %s", e.Dir(""))
	}
	if got := e.Address(); got != "http://localhost:5173" {
		t.Errorf("answers at %s", got)
	}
	if e.URL = "https://recipe.test"; e.Address() != "https://recipe.test" {
		t.Errorf("answers at %s", e.Address())
	}
}

// Nothing that doesn't show can be in what the user says yes to.
func TestWhatDoesntShowIsRefused(t *testing.T) {
	for _, c := range []string{"\u3164", "\u2800", "\ufe0f", "\U000e0101", "\u115f", "\uffa0", "\u034f", "\u200b", "\u00a0", "\u202e"} {
		for i, e := range []Entry{web(), web(), web()} {
			switch i {
			case 0:
				e.Command = []string{"npm", "run" + c}
			case 1:
				e.Folder = "site" + c
			case 2:
				e.URL = "http://recipe.example/" + c
			}
			if e.Check() == nil {
				t.Errorf("%+v is let through", e)
			}
		}
	}
	e := web()
	e.Command = []string{"-a", "npm"} // exec's, not a program
	if e.Check() == nil {
		t.Error("a command that starts with a dash is let through")
	}
}

// No two lists of words are shown the same.
func TestQuoteShowsEachWordAsItIs(t *testing.T) {
	for want, words := range map[string][]string{
		"npm run dev":  {"npm", "run", "dev"},
		"'a b' c":      {"a b", "c"},
		`'it'\''s' ''`: {"it's", ""},
		`"caf\u00e9"`:  {"café"},
		`"cafe\u0301"`: {"cafe\u0301"},
		`'caf\u00e9'`:  {`caf\u00e9`},
		`"a\x20\x20b"`: {"a  b"},
	} {
		if got := Quote(words); got != want {
			t.Errorf("%q is shown as %s, not %s", words, got, want)
		}
	}
}

func TestPerWorktree(t *testing.T) {
	good := Entry{Name: "web", Command: []string{"npm", "run", "dev", "--", "--port={port}"}, Port: 5173, URL: "http://recipe.test:{port}/app", PerWorktree: true}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	at := good.ForPort(5180)
	if got := Quote(at.Command); got != "env PORT=5180 npm run dev -- --port=5180" || at.Address() != "http://recipe.test:5180/app" || good.Port != 5173 || !good.SaysPort() {
		t.Errorf("it runs %s at %s, and the entry is %+v", got, at.Address(), good)
	}
	if !good.InRange(5173) || !good.InRange(5192) || good.InRange(5193) || good.InRange(5172) {
		t.Error("its ports are the 20 from its own up")
	}
	for name, change := range map[string]func(*Entry){
		"no port":            func(e *Entry) { e.Port = 0 },
		"a full path":        func(e *Entry) { e.Folder = "/srv/site" },
		"one address":        func(e *Entry) { e.URL = "http://recipe.test" },
		"no room for ports":  func(e *Entry) { e.Port = 65530 },
		"a mark when shared": func(e *Entry) { e.PerWorktree = false },
	} {
		e := good
		if change(&e); e.CheckNew() == nil {
			t.Errorf("%s: %+v is taken", name, e)
		}
	}
}

// One from before servers could have a port of their own is still read.
func TestAnOldEntryWithTheMarkIsRead(t *testing.T) {
	old := Entry{Name: "web", Command: []string{"serve", "{port}"}, Port: 5173}
	if old.Check() != nil || old.CheckNew() == nil {
		t.Error("it's to be read, and not added")
	}
}
