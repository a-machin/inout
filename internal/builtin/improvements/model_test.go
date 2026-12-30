package improvements

import (
	"errors"
	"flag"
	"fmt"
	"github.com/AaronMachin/inout/internal/testprocs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/theme"
)

var update = flag.Bool("update", false, "write the golden files")

func TestMain(m *testing.M) {
	time.Local = time.UTC
	run := testprocs.Guard()
	run.Exit(m.Run())
}

// fakeWindow is InOut's window. went runs as Goto is called.
type fakeWindow struct {
	went   []string
	onGoto func()
	closed bool
	esc    int
	err    error
}

func (f *fakeWindow) Goto(tab string) error {
	f.went = append(f.went, tab)
	if f.onGoto != nil {
		f.onGoto()
	}
	return f.err
}
func (f *fakeWindow) Open(string) (bool, error) { return !f.closed, nil }
func (f *fakeWindow) EscUnused() error          { f.esc++; return nil }

// tab is a Model with the fakes behind it.
type tab struct {
	*Model
	im  *fakeImprove
	win *fakeWindow
	dir string
}

const week = "2026-W52"

// open is the tab w by h on the sample run.
func open(t *testing.T, w, h int) *tab {
	t.Helper()
	dir := t.TempDir()
	writeRun(t, dir, readyRun(week, "2026-12-22T09:03:00Z"), sampleSummary)
	return openOn(t, dir, &fakeImprove{diffs: map[string]Diff{week: sampleDiff(week)}}, w, h)
}

func openOn(t *testing.T, dir string, im *fakeImprove, w, h int) *tab {
	t.Helper()
	win := &fakeWindow{}
	m := New(dir, im, win, themeColours(), func(d time.Duration) tea.Cmd { return nil })
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	x := &tab{m, im, win, dir}
	x.run(m.Init())
	return x
}

func themeColours() Colours {
	env := map[string]string{}
	for _, kv := range theme.Env(theme.Default()) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return ColoursFrom(func(k string) string { return env[k] })
}

// run runs cmd and feeds what it gives back, as the program would.
func (x *tab) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			x.run(c)
		}
	default:
		x.send(msg)
	}
}

func (x *tab) send(msg tea.Msg) {
	_, cmd := x.Update(msg)
	x.run(cmd)
}

var named = map[string]tea.KeyPressMsg{
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape},
	"pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown},
	"shift+up": {Code: tea.KeyUp, Mod: tea.ModShift}, "shift+down": {Code: tea.KeyDown, Mod: tea.ModShift},
}

func (x *tab) press(keys ...string) {
	for _, k := range keys {
		msg, ok := named[k]
		if !ok {
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		x.send(msg)
	}
}

// at is the change the cursor is on, as "path:number".
func (x *tab) at() string {
	r := x.list[x.cur].ref()
	return fmt.Sprintf("%s:%d", r.Path, r.Hunk)
}

func (x *tab) plain() string { return ansi.Strip(x.View().Content) }

func (x *tab) shows(t *testing.T, want string) {
	t.Helper()
	if !strings.Contains(x.plain(), want) {
		t.Errorf("%q isn't shown in:\n%s", want, x.plain())
	}
}

func (x *tab) hides(t *testing.T, not string) {
	t.Helper()
	if strings.Contains(x.plain(), not) {
		t.Errorf("%q is shown in:\n%s", not, x.plain())
	}
}

func (x *tab) hints() string {
	var ks []string
	for _, h := range x.Hints() {
		ks = append(ks, h.Key+" "+h.Label)
	}
	return strings.Join(ks, ", ")
}

func golden(t *testing.T, x *tab, name string) {
	t.Helper()
	var lines []string
	for _, l := range strings.Split(x.plain(), "\n") {
		lines = append(lines, strings.TrimRight(l, " "))
	}
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("differs from %s:\n%s\nwant:\n%s", path, got, want)
	}
}

// The tab is 137 by 40 in a 200 by 50 window, and 82 by 24 in a 100 by 30
// one.
func TestGoldenWide(t *testing.T)   { golden(t, open(t, 137, 40), "wide") }
func TestGoldenNarrow(t *testing.T) { golden(t, open(t, 82, 24), "narrow") }

func TestGoldenMarked(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "r", "enter")
	golden(t, x, "marked")
}

// Every line fills the width it is given and no more, whatever is in the
// diff, and nothing in it reaches the terminal as an escape.
func TestLinesFit(t *testing.T) {
	for _, size := range [][2]int{{137, 40}, {82, 24}, {20, 10}, {3, 3}, {1, 1}} {
		x := open(t, size[0], size[1])
		x.im.diffs[week].Files[0].Hunks[0].Text = "@@ x\n+a\tb \x1b[31mred\x1b[0m \x1b]0;title\a" + strings.Repeat("wide ", 60) + strings.Repeat("x", 300) + "\r\n"
		x.send(tea.FocusMsg{})
		x.press("a")
		out := x.View().Content
		if strings.Contains(out, "\x1b[31m") || strings.Contains(out, "\x1b]0") || strings.Contains(out, "\t") {
			t.Errorf("%v: the diff's own escapes are drawn", size)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: a line %d wide: %q", size, w, ansi.Strip(l))
			}
		}
	}
}

func TestMoving(t *testing.T) {
	x := open(t, 137, 40)
	steps := []struct{ key, at string }{
		{"j", ".claude/CLAUDE.md:2"}, {"down", ".claude/CLAUDE.md:3"}, {"j", ".config/inout/roles/builder.md:1"},
		{"k", ".claude/CLAUDE.md:3"}, {"up", ".claude/CLAUDE.md:2"},
		{"J", ".config/inout/roles/builder.md:1"}, {"shift+down", ".claude/settings.json:1"}, {"J", ".claude/settings.json:1"}, {"j", ".claude/settings.json:1"},
		{"K", ".config/inout/roles/builder.md:1"}, {"shift+up", ".claude/CLAUDE.md:1"}, {"K", ".claude/CLAUDE.md:1"}, {"k", ".claude/CLAUDE.md:1"},
		{"j", ".claude/CLAUDE.md:2"}, {"K", ".claude/CLAUDE.md:1"},
	}
	for i, s := range steps {
		if x.press(s.key); x.at() != s.at {
			t.Fatalf("step %d, %s: at %s, want %s", i, s.key, x.at(), s.at)
		}
	}
}

func TestVimKeysOff(t *testing.T) {
	x := open(t, 137, 40)
	x.Vim = func() bool { return false }
	if x.press("j", "J"); x.at() != ".claude/CLAUDE.md:1" {
		t.Errorf("at %s", x.at())
	}
	if x.press("down"); x.at() != ".claude/CLAUDE.md:2" {
		t.Errorf("at %s", x.at())
	}
	if h := x.hints(); strings.Contains(h, "j/k") || !strings.Contains(h, "↑/↓") {
		t.Errorf("hints %s", h)
	}
}

func TestCursorStaysInView(t *testing.T) {
	x := open(t, 82, 14)
	for range 4 {
		x.press("j")
		r := x.list[x.cur]
		x.shows(t, r.hunk.Header)
	}
}

// A change longer than the window scrolls to its end with the cursor still on
// it.
func TestScrollInsideALongChange(t *testing.T) {
	x := open(t, 82, 24)
	body := ""
	for i := range 60 {
		body += fmt.Sprintf("+line %d\n", i)
	}
	x.im.diffs[week].Files[0].Hunks[0] = hunk(1, "long", "@@ long", body)
	x.send(tea.FocusMsg{})
	x.hides(t, "line 59")
	for range 8 {
		x.press("pgdown")
	}
	for range 8 {
		x.press("pgup")
	}
	for range 5 {
		x.press("pgdown")
	}
	x.shows(t, "line 59")
	if x.at() != ".claude/CLAUDE.md:1" {
		t.Errorf("at %s", x.at())
	}
	x.press("a")
	if x.marks[x.list[0].key] != accepted {
		t.Error("the change isn't marked")
	}
}

func TestWheelAndClick(t *testing.T) {
	x := open(t, 82, 24)
	x.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 5, Y: 12})
	if x.top != 3 || x.cur != 0 {
		t.Errorf("top %d, at %d", x.top, x.cur)
	}
	x = open(t, 137, 40)
	for y, l := range strings.Split(x.plain(), "\n") {
		if strings.Contains(l, "Run them after each edit") {
			x.send(tea.MouseClickMsg{Button: tea.MouseLeft, X: 20, Y: y})
		}
	}
	if x.at() != ".claude/CLAUDE.md:3" {
		t.Errorf("at %s", x.at())
	}
}

func TestCloserLookIsMarked(t *testing.T) {
	x := open(t, 137, 40)
	n := 0
	for _, l := range strings.Split(x.plain(), "\n") {
		if strings.Contains(l, "look closely: this can run something on this machine") {
			n++
			if !strings.Contains(l, ".claude/settings.json") {
				t.Errorf("on the line %q", l)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d lines say it", n)
	}
}

func TestWholeAndBlocked(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week] = Diff{ID: week, Head: "abc", Files: []File{
		{Path: "a.png", Status: "added", Executable: true, Hunks: []Hunk{{Hunk: 1, ID: "w", Header: "binary file, 12 KB", Whole: true}}},
		{Path: "b.sh", Status: "modified", Blocked: "it isn't on the list of tracked files", Hunks: []Hunk{hunk(1, "z", "@@ b", "+x\n")}},
		{Path: "c.md", Status: "deleted", Hunks: []Hunk{hunk(1, "y", "@@ c", "-x\n")}},
	}}
	x.send(tea.FocusMsg{})
	x.shows(t, "binary file, 12 KB")
	x.shows(t, "a.png  new file  can be run as a program")
	x.shows(t, "c.md  deleted")
	x.shows(t, "can't be applied: it isn't on the list of tracked files")
	x.shows(t, "2 changes")
	x.press("j", "a")
	if len(x.marks) != 0 {
		t.Errorf("a blocked change is marked: %v", x.marks)
	}
	if h := x.hints(); strings.Contains(h, "a accept,") {
		t.Errorf("hints %s", h)
	}
}

func TestStates(t *testing.T) {
	running := Run{ID: week, State: "analysing", Started: "2026-12-22T09:03:00Z", Session: Session{Tab: "t9"}}
	failed := Run{ID: week, State: "failed", Started: "2026-12-22T09:03:00Z", Error: "no transcripts could be read"}
	stopped := failed
	stopped.Error = improve.StoppedByLow
	for name, c := range map[string]struct {
		runs  []Run
		want  []string
		hints string
	}{
		"none":            {nil, []string{"No weekly review yet."}, ""},
		"running":         {[]Run{running}, []string{"A new run started 22 Dec 09:03, 1 change so far"}, "s go to the session"},
		"failed":          {[]Run{failed}, []string{"The run that started 22 Dec 09:03 failed: no transcripts could be read"}, ""},
		"stopped by low":  {[]Run{stopped}, []string{"The run that started 22 Dec 09:03 stopped: token use was set to low"}, ""},
		"running and one": {[]Run{running, readyRun("2026-W51", "2026-12-15T09:03:00Z")}, []string{"2026-W51", "A new run started 22 Dec 09:03, 1 change so far", "@@ -12,2"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, r := range c.runs {
				writeRun(t, dir, r, "")
			}
			x := openOn(t, dir, &fakeImprove{diffs: map[string]Diff{"2026-W51": sampleDiff("2026-W51"), week: {Files: []File{{Path: "x", Hunks: []Hunk{{Hunk: 1}}}}}}}, 137, 40)
			for _, w := range c.want {
				x.shows(t, w)
			}
			if c.hints != "" && x.hints() != c.hints {
				t.Errorf("hints %q", x.hints())
			}
			x.press("a", "E", "enter", "J", "pgdown") // nothing to act on, and nothing breaks
		})
	}
}

func TestOnlyRunIsBroken(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, Run{ID: week}, "")
	if err := os.WriteFile(filepath.Join(dir, week, "run.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	openOn(t, dir, &fakeImprove{}, 137, 40).shows(t, "Can't read run.json for 2026-W52.")
}

func TestRunWithNoChanges(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week] = Diff{ID: week, Head: "abc"}
	x.send(tea.FocusMsg{})
	x.shows(t, "This run proposes no changes.")
}

// A read that fails leaves what was up, and says so until one works.
func TestFailedReadKeepsTheReview(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a")
	x.im.diffErr = errors.New("the repo is locked")
	x.send(tickMsg{})
	x.shows(t, "Can't read the run: the repo is locked")
	x.shows(t, "will accept")
	x.im.diffErr = nil
	x.send(tickMsg{})
	x.hides(t, "Can't read")
}

func TestReadsOnlyWhileShown(t *testing.T) {
	x := open(t, 137, 40)
	n := x.im.reads
	x.send(tickMsg{})
	if x.im.reads != n+1 {
		t.Errorf("%d reads on a tick", x.im.reads-n)
	}
	x.send(tea.BlurMsg{})
	x.send(tickMsg{})
	if x.im.reads != n+1 {
		t.Error("it reads while out of sight")
	}
	x.send(tea.FocusMsg{})
	if x.im.reads != n+2 {
		t.Error("it doesn't read when it's shown")
	}
}

func TestHints(t *testing.T) {
	x := open(t, 137, 40)
	if h := x.hints(); h != "a accept, r reject, s ask the session, A/R rest of the file, E accept all left, j/k change, J/K file" {
		t.Errorf("hints %s", h)
	}
	x.press("a")
	if h := x.hints(); !strings.HasPrefix(h, "⏎ apply what's marked, a accept") || len(x.Hints()) > 8 {
		t.Errorf("hints %s", h)
	}
	x.press("enter")
	if h := x.hints(); h != "y apply, n not yet" {
		t.Errorf("hints %s", h)
	}
}
