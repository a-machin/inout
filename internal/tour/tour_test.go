package tour

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const till = "package till\n\nfunc Total(prices []int) int {\n\tsum := 0\n\tfor _, p := range prices {\n\t\tsum += p\n\t}\n\treturn sum\n}\n"

func folder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "till.go"), []byte(till), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func stop(line int, code string) Stop {
	return Stop{Title: "Adds up", Why: "It didn't before.", Check: "An empty list?", File: "till.go", Line: line, Code: code}
}

func TestCheckedPutsTheNumberRight(t *testing.T) {
	dir := folder(t)
	for _, c := range []struct {
		line int
		code string
	}{{6, "\t\tsum += p"}, {6, "sum += p"}, {2, "sum  +=  p"}, {99, "sum += p"}} {
		got, err := Checked(dir, []Stop{stop(c.line, c.code)})
		if err != nil || got[0].Line != 6 {
			t.Errorf("%d %q: %+v, %v", c.line, c.code, got, err)
		}
	}
	got, err := Checked(dir, []Stop{{Title: "a", Why: "b", File: filepath.Join(dir, "till.go"), Line: 3, Code: "func Total(prices []int) int {"}})
	if err != nil || got[0].File != "till.go" {
		t.Errorf("by its full path: %+v, %v", got, err)
	}
}

func TestCheckedRefuses(t *testing.T) {
	dir := folder(t)
	outside := filepath.Join(t.TempDir(), "other.go")
	if err := os.WriteFile(outside, []byte("sum += p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	with := func(f func(*Stop)) Stop { s := stop(6, "sum += p"); f(&s); return s }
	for name, c := range map[string]struct {
		stops []Stop
		why   string
	}{
		"none":        {nil, "one to six stops"},
		"seven":       {make([]Stop, 7), "one to six stops"},
		"no title":    {[]Stop{with(func(s *Stop) { s.Title = " " })}, "stop 1 has no title"},
		"no why":      {[]Stop{stop(6, "sum += p"), with(func(s *Stop) { s.Why = "" })}, "stop 2 has no why"},
		"long":        {[]Stop{with(func(s *Stop) { s.Why = strings.Repeat("x", 700) })}, "stop 1's why is 700 characters"},
		"not there":   {[]Stop{stop(6, "sum -= p")}, "hasn't that line"},
		"a brace":     {[]Stop{stop(7, "}")}, "stop 1's code is too little to find"},
		"no file":     {[]Stop{with(func(s *Stop) { s.File = "gone.go" })}, "stop 1: gone.go can't be read in "},
		"outside":     {[]Stop{with(func(s *Stop) { s.File = outside })}, "is outside"},
		"up and out":  {[]Stop{with(func(s *Stop) { s.File = "../other.go" })}, "is outside"},
		"through one": {[]Stop{with(func(s *Stop) { s.File = "link.go" })}, "can't be read"},
	} {
		if _, err := Checked(dir, c.stops); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", name, err, c.why)
		}
	}
}

func TestLookFollowsTheCode(t *testing.T) {
	dir := folder(t)
	stops, err := Checked(dir, []Stop{stop(6, "sum += p")})
	if err != nil {
		t.Fatal(err)
	}
	look := func(text string) View {
		t.Helper()
		if text == "" {
			os.Remove(filepath.Join(dir, "till.go"))
		} else if err := os.WriteFile(filepath.Join(dir, "till.go"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Look(dir, stops)[0]
	}
	if v := look(till); v.State != Same || v.Line != 6 || v.From != 1 || v.Lines[5] != "        sum += p" {
		t.Errorf("as it was: %+v", v)
	}
	if v := look("// Till.\n" + till); v.State != Moved || v.Line != 7 || v.Was != 6 {
		t.Errorf("moved: %+v", v)
	}
	if v := look(strings.Replace(till, "sum += p", "sum += p * 2", 1)); v.State != Changed || len(v.Lines) != 0 {
		t.Errorf("changed: %+v", v)
	}
	if v := look(""); v.State != Gone || len(v.Lines) != 0 {
		t.Errorf("gone: %+v", v)
	}
	var long strings.Builder
	for i := range 500 {
		long.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	long.WriteString("sum := 0\nfor _, p := range prices {\nsum += p\n\x1b[31mred \u202eback\u2066\n")
	if v := look(long.String()); v.Line != 503 || len(v.Lines) > 2*Around+1 || v.Lines[v.Line-v.From] != "sum += p" || strings.Contains(strings.Join(v.Lines, ""), "\x1b") || strings.ContainsAny(strings.Join(v.Lines, ""), "\u202e\u2066") {
		t.Errorf("a long file: from %d, %d lines", v.From, len(v.Lines))
	}
}

// Words that are there twice are told apart by the lines round them, so
// another's never shown in their place.
func TestSameWordsTwice(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "till.go"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("one\nsum += p\ntwo\nthree\nfour\nsum += p\nfive\n")
	if _, err := Checked(dir, []Stop{stop(4, "sum += p")}); err == nil || !strings.Contains(err.Error(), "2 times") {
		t.Errorf("which one it means isn't known: %v", err)
	}
	stops, err := Checked(dir, []Stop{stop(2, "sum += p")})
	if err != nil {
		t.Fatal(err)
	}
	write("one\nsum -= p\ntwo\nthree\nfour\nsum += p\nfive\n")
	if v := Look(dir, stops)[0]; v.State != Unsure || len(v.Lines) != 0 {
		t.Errorf("shows the other one: %+v", v)
	}
	write("one\nsum += p\ntwo\nthree\nfour\nsum += p\nfive\n")
	last, err := Checked(dir, []Stop{stop(6, "sum += p")})
	if err != nil {
		t.Fatal(err)
	}
	write("new\none\nsum += p\ntwo\nthree\nfour\nsum += p\nfive\n")
	if v := Look(dir, last)[0]; v.State != Moved || v.Line != 7 {
		t.Errorf("moved whole: %+v", v)
	}
}

// A line that was there once and has been rewritten isn't "moved" to a new one
// with the same words, and what's kept to tell them apart has no code in it.
func TestSameWordsInANewPlace(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "till.go"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("one\ntwo\nsum += p\nthree\nfour\n")
	stops, err := Checked(dir, []Stop{stop(3, "sum += p")})
	if err != nil {
		t.Fatal(err)
	}
	if kept := strings.Join(stops[0].Round, " "); strings.Contains(kept, "two") || strings.Contains(kept, "three") {
		t.Errorf("keeps the lines round it: %q", kept)
	}
	write("one\ntwo\nsum -= p\nthree\nfour\nfive\nsix\nsum += p\nseven\n")
	if v := Look(dir, stops)[0]; v.State != Unsure {
		t.Errorf("shows a new line as the old one: %+v", v)
	}
	write("one\nnew\nsum += p\nnew\none\ntwo\nsum += p\nthree\nfour\n")
	if v := Look(dir, stops)[0]; v.State != Moved || v.Line != 7 {
		t.Errorf("shows a new one put where it was: %+v", v)
	}
	write("new\none\ntwo\nsum += p\nedited\nfour\n")
	if v := Look(dir, stops)[0]; v.State != Moved || v.Line != 4 {
		t.Errorf("lost it for an edit beside it: %+v", v)
	}
}

// Of two alike in all but what follows, the one that's left isn't taken for the
// one that was rewritten, and twins keep their order as they move.
func TestTwinsArentMixedUp(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "till.go"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const head = "data, err := os.ReadFile(p)\nif err != nil {\n"
	at := func(line int) []Stop {
		stops, err := Checked(dir, []Stop{stop(line, "return nil, err")})
		if err != nil {
			t.Fatal(err)
		}
		return stops
	}
	write(head + "return nil, err\n}\nprices(data)\n" + head + "return nil, err\n}\ntaxes(data)\n")
	stops := at(3)
	write(head + "return nil, wrap(err)\n}\nprices(data)\n" + head + "return nil, err\n}\ntaxes(data)\n")
	if v := Look(dir, stops)[0]; v.State != Unsure {
		t.Errorf("shows the other one: %+v", v)
	}

	const twin = head + "return nil, err\n}\nuse(data)\n"
	write(twin + twin)
	stops = at(8)
	if v := Look(dir, stops)[0]; v.State != Same {
		t.Errorf("as it was: %+v", v)
	}
	write("1\n2\n3\n4\n5\n" + twin + twin) // the first is at 8 now
	if v := Look(dir, stops)[0]; v.State != Moved || v.Line != 13 {
		t.Errorf("the first twin has the second's place: %+v", v)
	}
	write(twin + twin + twin)
	if v := Look(dir, stops)[0]; v.State != Unsure {
		t.Errorf("of three, any may be it: %+v", v)
	}
}
