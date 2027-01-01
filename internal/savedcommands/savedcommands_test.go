package savedcommands

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const publish = "npm run publish -- --episode {number} --at {time}"

func TestBlanksAreWordsInCurlyBrackets(t *testing.T) {
	for text, want := range map[string][]string{
		publish:                          {"number", "time"},
		"cp {from file} {to_file}":       {"from file", "to_file"},
		"echo {a} {b} {a}":               {"a", "b"},
		"echo ${HOME} ${home}":           nil,
		"git stash drop stash@{0}":       nil,
		"git log @{upstream}":            nil,
		"awk '{ print $1 }' x":           nil,
		"docker ps --format '{{name}}'":  nil,
		"echo {1..5} {a,b} {} {A} { a }": nil,
		"x{y}z":                          {"y"},
	} {
		if got := Blanks(text); !slices.Equal(got, want) {
			t.Errorf("Blanks(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestFillPutsInExactlyWhatWasTyped(t *testing.T) {
	for _, c := range []struct {
		text   string
		values map[string]string
		want   string
	}{
		{publish, map[string]string{"number": "42", "time": "18:00"}, "npm run publish -- --episode 42 --at 18:00"},
		{publish, map[string]string{"number": "42", "time": "  "}, "npm run publish -- --episode 42 --at {time}"},
		{publish, nil, publish},
		{"echo {a} {a}", map[string]string{"a": " x y "}, "echo x y x y"},
		{"echo {a} {b}", map[string]string{"a": "{b}", "b": "$1 \\1"}, "echo {b} $1 \\1"},
	} {
		if got := Fill(c.text, c.values); got != c.want {
			t.Errorf("Fill(%q, %v) = %q, want %q", c.text, c.values, got, c.want)
		}
	}
}

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	return Open(dir, filepath.Join(dir, "state", "seen.json")), filepath.Join(dir, "commands.json")
}

var day = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)

func save(t *testing.T, s *Store, a Ask) Command {
	t.Helper()
	c, err := s.Save(a, day)
	if err != nil {
		t.Fatalf("Save(%+v): %v", a, err)
	}
	return c
}

func only(t *testing.T, s *Store) Command {
	t.Helper()
	list, err := s.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v, want one", list, err)
	}
	return list[0]
}

func TestSavedCommandsAreStillThereAfterwards(t *testing.T) {
	s, path := open(t)
	save(t, s, Ask{Name: " Release  an episode ", Text: publish})
	c := only(t, Open(filepath.Dir(path), s.record))
	if c.Name != "Release  an episode" || c.Text != publish || c.New || c.By != "" {
		t.Errorf("got %+v", c)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", fi, err)
	}
}

func TestWhatCantBeSaved(t *testing.T) {
	s, path := open(t)
	save(t, s, Ask{Name: "Release", Text: publish})
	for _, a := range []Ask{
		{Name: "", Text: "ls"},
		{Name: "List", Text: " "},
		{Name: "List", Text: "ls\nrm x"},
		{Name: "List", Text: "ls \x1b[2J"},
		{Name: "List", Text: "ls \u202e x"},
		{Name: "Li\u202est", Text: "ls"},
		{Name: "List", Text: strings.Repeat("a", MaxText+1)},
		{Name: strings.Repeat("a", MaxName+1), Text: "ls"},
		{Name: "release", Text: "ls"}, // the name is taken
	} {
		if _, err := s.Save(a, day); err == nil {
			t.Errorf("%+v was saved", a)
		}
	}
	only(t, s)
	for i := range Most - 1 {
		save(t, s, Ask{Name: "n" + strings.Repeat("x", i), Text: "ls"})
	}
	if _, err := s.Save(Ask{Name: "One more", Text: "ls"}, day); err == nil {
		t.Error("there's no end to them")
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Ask{Name: "Other", Text: "ls"}, day); err == nil {
		t.Error("a file that can't be read was written over")
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Errorf("the file is now %q", b)
	}
}

func TestAnAgentsIsMarkedUntilTheUserHasUsedIt(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: publish, Agent: true, By: "2A1 Site"})
	if !c.New || c.By != "2A1 Site" {
		t.Fatalf("got %+v", c)
	}
	if err := s.Used(c.ID, "something else", day); !errors.Is(err, ErrChanged) {
		t.Errorf("using what it isn't any more gives %v", err)
	}
	if !only(t, s).New {
		t.Error("it's no longer marked, though what was used was something else")
	}
	if err := s.Used(c.ID, c.Text, day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.New || got.Used != day.Unix() || got.By != "2A1 Site" {
		t.Errorf("once used it's %+v", got)
	}
}

func TestAnAgentsChangeKeepsWhatItWas(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: "make old"})
	if _, err := s.Save(Ask{Name: "release", Text: "make new", Agent: true, By: "2A1"}, day); !errors.Is(err, ErrTaken) {
		t.Fatalf("without replace it gives %v", err)
	}
	for _, text := range []string{"make new", "make newer"} {
		save(t, s, Ask{Name: "release", Text: text, Agent: true, By: "2A1", Replace: true})
	}
	got := only(t, s)
	if !got.New || got.Was != "make old" || got.Text != "make newer" || got.ID != c.ID {
		t.Fatalf("got %+v", got)
	}
	if err := s.PutBack(c.ID, "make newer", day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.New || got.Was != "" || got.Text != "make old" || got.By != "" {
		t.Errorf("put back it's %+v", got)
	}
	if err := s.PutBack(c.ID, "make old", day); err == nil {
		t.Error("there was nothing to put back")
	}
	save(t, s, Ask{Name: "Release", Text: "make old", Agent: true, By: "2A1", Replace: true})
	if only(t, s).New {
		t.Error("the same command again was marked as a change")
	}
}

func TestTheUsersOwnChange(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: "make old", Agent: true, By: "2A1"})
	if err := s.Went(c.ID, c.Text, true, day); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Ask{ID: c.ID, From: "make older", Name: "Release", Text: "x"}, day); !errors.Is(err, ErrChanged) {
		t.Errorf("a change to what it isn't any more gives %v", err)
	}
	save(t, s, Ask{ID: c.ID, From: "make old", Name: "Ship", Text: "make old"})
	if got := only(t, s); got.Name != "Ship" || !got.New || got.Ran != day.Unix() { // a new name isn't a use
		t.Errorf("renamed it's %+v", got)
	}
	save(t, s, Ask{ID: c.ID, From: "make old", Name: "Ship", Text: "make new"})
	if got := only(t, s); got.Text != "make new" || got.Ran != 0 || got.By != "" {
		t.Errorf("changed it's %+v", got)
	}
	if err := s.Remove(c.ID, "make old"); !errors.Is(err, ErrChanged) {
		t.Errorf("removing what it isn't any more gives %v", err)
	}
	if err := s.Remove(c.ID, "make new"); err != nil {
		t.Fatal(err)
	}
	if next := save(t, s, Ask{Name: "Other", Text: "ls"}); next.ID == c.ID {
		t.Error("an id was used again")
	}
}

func TestHowItWentLast(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: publish})
	if err := s.Went(c.ID, c.Text, false, day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.Ran != day.Unix() || !got.Failed {
		t.Errorf("got %+v", got)
	}
	if err := s.Went(c.ID, c.Text, true, day.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.Ran != day.Add(time.Hour).Unix() || got.Failed {
		t.Errorf("got %+v", got)
	}
}

func TestOneInTheFileThatCouldntBeSavedIsLeftOut(t *testing.T) {
	s, path := open(t)
	if err := os.WriteFile(path, []byte(`{"commands":[{"id":"c4","name":"Bad","text":"ls \u202e"},{"id":"c2","name":"Good","text":"ls"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.Name != "Good" {
		t.Errorf("got %+v", got)
	}
	if c := save(t, s, Ask{Name: "Next", Text: "ls"}); c.ID != "c5" {
		t.Errorf("the next id is %s", c.ID)
	}
}

// What another program wrote badly isn't shown, and isn't thrown away either:
// it may be the user's own, too long by a word.
func TestOneLeftOutStaysInTheFile(t *testing.T) {
	s, path := open(t)
	long := strings.Repeat("word ", MaxText/5) + "end"
	if err := os.WriteFile(path, []byte(`{"commands":[{"id":"c1","name":"Long","text":"`+long+`"},{"id":"c2","name":"Good","text":"ls"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Used("c2", "ls", day); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), long) {
		t.Errorf("the long one is gone:\n%s", b)
	}
	only(t, s)
}

// Two with one id, or none, are still two commands.
func TestEachHasAnIdOfItsOwn(t *testing.T) {
	s, path := open(t)
	if err := os.WriteFile(path, []byte(`{"commands":[{"id":"c1","name":"A","text":"a"},{"id":"c1","name":"B","text":"b"},{"name":"C","text":"c"},{"name":"D","text":"d"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range first {
		if c.ID == "" || seen[c.ID] {
			t.Errorf("%s has the id %q", c.Name, c.ID)
		}
		seen[c.ID] = true
	}
	if again, _ := s.List(); !slices.Equal(first, again) {
		t.Errorf("read again it's %+v, not %+v", again, first)
	}
	if err := s.Remove(first[2].ID, "c"); err != nil {
		t.Errorf("removing C gives %v", err)
	}
}

// What the user had can be put back after they've tried the session's version,
// and a new name alone says nothing about having used it.
func TestWhatItWasIsKeptUntilTheUserWritesTheirOwn(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: "make old"})
	save(t, s, Ask{Name: "Release", Text: "make new", Agent: true, By: "2A1", Replace: true})
	save(t, s, Ask{ID: c.ID, From: "make new", Name: "Release it", Text: "make new"})
	if got := only(t, s); !got.New || got.Was != "make old" || got.Name != "Release it" {
		t.Errorf("with a new name it's %+v", got)
	}
	if err := s.Used(c.ID, "make new", day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.New || got.Was != "make old" {
		t.Errorf("once used it's %+v", got)
	}
	if err := s.PutBack(c.ID, "make new", day); err != nil {
		t.Errorf("putting it back gives %v", err)
	}
	save(t, s, Ask{Name: "Release it", Text: "make new", Agent: true, By: "2A1", Replace: true})
	save(t, s, Ask{Name: "Release it", Text: "make old", Agent: true, By: "2A1", Replace: true})
	if got := only(t, s); got.New || got.Was != "" || got.By != "" {
		t.Errorf("when the session puts it back itself it's %+v", got)
	}
	save(t, s, Ask{Name: "Release it", Text: "make new", Agent: true, By: "2A1", Replace: true})
	save(t, s, Ask{ID: c.ID, From: "make new", Name: "Release it", Text: "make mine"})
	if got := only(t, s); got.New || got.Was != "" || got.By != "" {
		t.Errorf("the user's own is %+v", got)
	}
}

func TestLettersThatDrawAsNothingAreRefused(t *testing.T) {
	for _, r := range "\u3164\u115f\u1160\uffa0\u2800\u034f\ufe0f\u180b" {
		if _, err := (Ask{Name: "N", Text: "ls " + string(r) + " x"}).Tidy(); err == nil {
			t.Errorf("%U can be saved", r)
		}
	}
	if _, err := (Ask{Name: "Café", Text: "echo café ✓"}).Tidy(); err != nil {
		t.Errorf("letters that show are refused: %v", err)
	}
}

func TestAGitCommitsBracketsArentABlank(t *testing.T) {
	if got := Blanks("git rev-parse v1^{commit}"); len(got) != 0 {
		t.Errorf("blanks %v", got)
	}
}

// What the user has taken up is what they had, so a session going back to the
// one before is a change like any other.
func TestASessionCantQuietlySwapWhatIsUsed(t *testing.T) {
	s, _ := open(t)
	c := save(t, s, Ask{Name: "Release", Text: "make old"})
	save(t, s, Ask{Name: "Release", Text: "make new", Agent: true, By: "2A1", Replace: true})
	if err := s.Used(c.ID, "make new", day); err != nil {
		t.Fatal(err)
	}
	save(t, s, Ask{Name: "Release", Text: "make old", Agent: true, By: "2A1", Replace: true})
	if got := only(t, s); !got.New || got.Was != "make new" || got.WasBy != "2A1" {
		t.Errorf("got %+v", got)
	}
}

func TestSpacesAroundOneInTheFileGo(t *testing.T) {
	s, path := open(t)
	if err := os.WriteFile(path, []byte(`{"commands":[{"id":"c1","name":"A","text":" ls "}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.Text != "ls" {
		t.Errorf("got %q", got.Text)
	}
}

// inFile has another program change the list's file.
func inFile(t *testing.T, path, old, new string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), old) {
		t.Fatalf("no %q in the file (%v):\n%s", old, err, b)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), old, new, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What another program writes in the file is as new to the user as what a
// session saves, whatever the file says about it.
func TestWhatAnotherProgramWroteIsMarked(t *testing.T) {
	s, path := open(t)
	c := save(t, s, Ask{Name: "Release", Text: "make release"})
	if only(t, s).New {
		t.Fatal("the user's own is marked")
	}
	inFile(t, path, "make release", "make other")
	got := only(t, s)
	if !got.New || got.Text != "make other" || got.Was != "make release" || got.By != "" {
		t.Fatalf("changed in the file it's %+v", got)
	}
	if err := s.PutBack(c.ID, "make other", day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.New || got.Text != "make release" {
		t.Errorf("put back it's %+v", got)
	}
	inFile(t, path, "make release", "make other")
	if err := s.Used(c.ID, "make other", day); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.New || got.Was != "make release" {
		t.Errorf("once used it's %+v", got)
	}
	inFile(t, path, `"was": "make release"`, `"was": "make worse"`)
	if got := only(t, s); got.New || got.Was != "make release" {
		t.Errorf("with what it was changed in the file it's %+v", got)
	}
	inFile(t, path, `"name": "Release"`, `"name": "Check"`)
	if !only(t, s).New {
		t.Error("with another name in the file it isn't marked")
	}
}

func TestOneAddedInTheFileIsMarked(t *testing.T) {
	s, path := open(t)
	if err := os.WriteFile(path, []byte(`{"commands":[{"id":"c1","name":"A","text":"ls","by":"","was":"rm"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); !got.New || got.Was != "" {
		t.Errorf("it's %+v", got)
	}
	if err := s.Went("c1", "ls", true, day); err != nil {
		t.Fatal(err)
	}
	if !only(t, s).New {
		t.Error("InOut writing the file takes the mark off")
	}
}

// A session's change made the usual way shows what the user had, even when the
// file has been made to say it was something else.
func TestWhatItWasComesFromInOutsOwnRecord(t *testing.T) {
	s, path := open(t)
	save(t, s, Ask{Name: "Release", Text: "make old"})
	save(t, s, Ask{Name: "Release", Text: "make new", Agent: true, By: "2A1", Replace: true})
	inFile(t, path, `"was": "make old"`, `"was": "make worse"`)
	if got := only(t, s); !got.New || got.By != "2A1" || got.Was != "make old" {
		t.Errorf("it's %+v", got)
	}
}

// A session's command can't sit beside the user's under a name that looks the same.
func TestANameThatLooksTheSameIsTaken(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Save(Ask{Name: "Release it", Text: "make"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Ask{Name: "release\u00a0 it", Text: "make other", Agent: true}, time.Unix(2, 0)); err != ErrTaken {
		t.Errorf("it gave %v, want ErrTaken", err)
	}
}

// A name keeps what a language or an emoji is written with. A command is as strict as ever.
func TestANameIsKeptAsTyped(t *testing.T) {
	for _, name := range []string{"\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", "\U0001f469\u200d\U0001f467 build", "10\u00a0km", "a  b"} {
		got, err := (Ask{Name: " " + name + " ", Text: "ls"}).Tidy()
		if err != nil || got.Name != name {
			t.Errorf("%+q became %+q, %v", name, got.Name, err)
		}
		if _, err := (Ask{Name: "N", Text: "ls \u200c" + name}).Tidy(); err == nil {
			t.Errorf("a command with %+q in it can be saved", name)
		}
	}
	for _, name := range []string{"a\u200bb", "a\u3164b", "a\u200fb"} {
		if _, err := (Ask{Name: name, Text: "ls"}).Tidy(); err == nil {
			t.Errorf("the name %+q can be saved", name)
		}
	}
}

// Two saved before names were compared by how they look can each be changed, and a
// session's change goes to the one it names.
func TestTwoThatLookTheSameAreEachChanged(t *testing.T) {
	s, _ := open(t)
	err := s.change(func(f *file) error {
		f.Commands = []Command{{ID: "c1", Name: "a b", Text: "one"}, {ID: "c2", Name: "a  b", Text: "two"}}
		f.Next = 3
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.List()
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v, %v", all, err)
	}
	if _, err := s.Save(Ask{ID: "c2", From: "two", Name: "a  b", Text: "three"}, time.Unix(2, 0)); err != nil {
		t.Errorf("the later one can't be changed: %v", err)
	}
	if got, err := s.Save(Ask{Name: "a  b", Text: "four", Agent: true, Replace: true}, time.Unix(3, 0)); err != nil || got.ID != "c2" {
		t.Errorf("the session changed %+v, %v", got, err)
	}
}
