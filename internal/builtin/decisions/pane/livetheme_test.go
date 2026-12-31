package pane

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// dayTheme shares no colour with lookTheme.
var dayTheme = Theme{"background": "#fafbff", "border": "#c3c7d6", "selected": "#d5d9ea", "highlight": "#e3dcff", "text": "#22242e", "accent": "#5b3fd1", "muted": "#666b80", "done": "#3f7d20"}

// swapped checks that m, sent dayTheme, draws the same text in it, with no
// colour of the old one left, and does nothing else.
func swapped(t *testing.T, what string, m tea.Model) tea.Model {
	t.Helper()
	before := view(m)
	next, cmd := m.Update(dayTheme)
	if cmd != nil {
		t.Errorf("%s: a new theme did more than draw", what)
	}
	if got := view(next); got != before {
		t.Errorf("%s: it drew\n%s\nthen, in the new theme,\n%s", what, before, got)
	}
	drawn := next.View().Content
	for name, old := range lookTheme {
		if r, g, b := rgb(old); strings.Contains(drawn, fmt.Sprintf("8;2;%d;%d;%d", r, g, b)) {
			t.Errorf("%s: the old %s is still drawn", what, name)
		}
	}
	if r, g, b := rgb(dayTheme["text"]); !strings.Contains(drawn, fmt.Sprintf("8;2;%d;%d;%d", r, g, b)) {
		t.Errorf("%s: the new text colour isn't drawn", what)
	}
	return next
}

func rgb(hex string) (r, g, b int) {
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return r, g, b
}

// A theme change recolours the strip and the panel where they are: scrolled,
// with an answer half typed, which goes on from where it was.
func TestAThemeChangeKeepsWhatIsTyped(t *testing.T) {
	for _, strip := range []bool{true, false} {
		what := map[bool]string{true: "strip", false: "panel"}[strip]
		s := snapshot()
		s.Decisions = s.Decisions[:1]
		s.Decisions[0].Session, s.Decisions[0].Folder = s.Session, t.TempDir()
		s.Decisions[0].Problem = strings.Repeat("Two installs read one file. ", 40)
		m := tea.Model(New(Config{Theme: lookTheme, Strip: strip, Act: (&acts{}).act}))
		m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 14})
		m = stripStep(stripStep(m, s), tea.FocusMsg{})
		if !strip {
			m = press(t, m, "enter")
		}
		for range 3 {
			m = stripStep(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		}
		m = swapped(t, what+" scrolled", m)

		nm := m.(Model)
		nm.cfg.Theme = lookTheme
		m = press(t, nm, "t", "h", "a", "l", "f")
		if !strings.Contains(view(m), "half") {
			t.Fatalf("%s: nothing typed:\n%s", what, view(m))
		}
		m = swapped(t, what+" half typed", m)
		if m = press(t, m, "!"); !strings.Contains(view(m), "half!") {
			t.Errorf("%s: typing went on somewhere else:\n%s", what, view(m))
		}
	}
}

// So does the decisions tab, in each of its views.
func TestAThemeChangeReachesEveryViewOfTheTab(t *testing.T) {
	d := od("d1", "First", func(d *Decision) { d.Folder = t.TempDir() })
	r := waitingOn(t, 100, 30, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t3"}, Session: "A", Name: "a", Decisions: []Decision{d}}}}})
	before := func() TabModel {
		m := r.tab()
		m.cfg.Theme, m.waiting.cfg.Theme, m.board.cfg.Theme, m.dash.theme = lookTheme, lookTheme, lookTheme, lookTheme
		return m
	}
	r.press("enter", "t")
	r.typed("half")
	if !strings.Contains(view(r.m), "half") {
		t.Fatalf("nothing typed:\n%s", view(r.m))
	}
	r.m = swapped(t, "an open decision", before())
	r.press("!")
	if !strings.Contains(view(r.m), "half!") {
		t.Errorf("typing went on somewhere else:\n%s", view(r.m))
	}
	for _, v := range []tabView{viewDash, viewWaiting, viewBoard} {
		m, _ := before().show(v)
		swapped(t, fmt.Sprint("view ", v), m)
	}
}

// themeServer answers each connection with the next of answers, a line to each,
// and closes it. It keeps what it was asked.
func themeServer(t *testing.T, answers ...[]string) (sock string, asked chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock = filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	asked = make(chan string, len(answers))
	go func() {
		defer ln.Close() // nobody is there afterwards
		for _, lines := range answers {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			asked <- line
			for _, l := range lines {
				c.Write([]byte(l + "\n"))
			}
			c.Close()
		}
	}()
	return sock, asked
}

// followed runs followTheme for as many waits, and gives the themes it sent
// and how long it waited each time.
func followed(sock string, times int) (themes []Theme, waits []time.Duration) {
	followTheme(Config{Socket: sock, Tab: "p1"}, func(m tea.Msg) { themes = append(themes, m.(Theme)) }, func(d time.Duration) bool {
		waits = append(waits, d)
		return len(waits) < times
	})
	return themes, waits
}

// The program asks InOut for the theme and hears each change, and asks again
// after InOut's server has restarted.
func TestItFollowsTheTheme(t *testing.T) {
	theme := func(accent string) string {
		return fmt.Sprintf(`{"type":"theme","data":{"light":false,"colours":{"accent":%q,"key_cap":"#222222"}}}`, accent)
	}
	sock, asked := themeServer(t, []string{theme("#000001"), theme("#000002")}, []string{theme("#000003")})
	themes, waits := followed(sock, 2)
	var got []string
	for _, th := range themes {
		got = append(got, th["accent"]+th["key_cap"])
	}
	if want := []string{"#000001#222222", "#000002#222222", "#000003#222222"}; !slices.Equal(got, want) {
		t.Errorf("themes %v, want %v", got, want)
	}
	for _, w := range waits {
		if w != retryWait {
			t.Errorf("waited %v after InOut answered, want %v", w, retryWait)
		}
	}
	select {
	case line := <-asked:
		if line != `{"caller":"p1","op":"theme-watch","type":"call"}`+"\n" {
			t.Errorf("asked %s", line)
		}
	default:
		t.Error("InOut was never asked")
	}
}

// An InOut from before the call refuses it: the colours stay as they were, and
// it's asked less and less often, as InOut may be updated under the program.
func TestAnOlderInOutLeavesTheColours(t *testing.T) {
	refusal := []string{`{"type":"reply","error":"the server doesn't know the call \"theme-watch\""}`}
	empty := []string{`{"type":"theme","data":{"colours":{}}}`, `{"type":"theme"}`, `nonsense`}
	sock, _ := themeServer(t, refusal, refusal, empty)
	themes, waits := followed(sock, 8) // the last ones find nobody there
	if len(themes) != 0 {
		t.Errorf("sent %v", themes)
	}
	if waits[0] != time.Second || waits[1] != 2*time.Second || waits[7] != themeWaitMost {
		t.Errorf("waited %v", waits)
	}
	if _, waits := followed("", 1); len(waits) != 0 {
		t.Error("it went looking for InOut with no socket")
	}
}
