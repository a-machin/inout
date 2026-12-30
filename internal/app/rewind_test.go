package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/past"
	"github.com/AaronMachin/inout/internal/protocol"
)

var rewindStart = time.Date(2026, 1, 2, 14, 3, 0, 0, time.Local)

// rewinder is a window on tab a and what the server keeps of its screens.
type rewinder struct {
	*harness
	tab  *past.Tab
	now  time.Time
	asks int
}

func startRewinder(t *testing.T) *rewinder {
	t.Helper()
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	r := &rewinder{harness: h, tab: past.New(past.Usual).Tab(), now: rewindStart}
	h.m.now = func() time.Time { return r.now }
	return r
}

// shows has the session draw rows, over what it showed.
func (r *rewinder) shows(rows ...string) {
	r.t.Helper()
	r.fill(screenRows(rows...), protocol.Cursor{})
	full := make([]string, testTabH)
	copy(full, rows)
	r.tab.Keep(r.now, r.now, r.m.screens["a"].width(r.m), full)
}

func (s *screen) width(m *Model) int { w, _ := m.termArea(); return w }

// answer answers the window's asks, as the server does.
func (r *rewinder) answer() {
	r.t.Helper()
	for {
		n := 0
		for _, q := range r.srv.take() {
			if q.Type != protocol.TypeRewind {
				if q.Type == protocol.TypeKey || q.Type == protocol.TypePaste || q.Type == protocol.TypeMouse || q.Type == protocol.TypeWheel {
					r.t.Errorf("the program was sent %+v", q)
				}
				continue
			}
			n++
			r.asks++
			a := protocol.Message{Type: q.Type, ID: q.ID, Tab: q.Tab, Rewind: &protocol.Rewind{}}
			if s, ok := r.tab.Move(q.Rewind.Step, q.Rewind.By, time.Duration(q.Rewind.Ms)*time.Millisecond); ok {
				a.Rewind = &protocol.Rewind{Step: s.Step, Oldest: s.Oldest, Newest: s.Newest, At: s.At.UnixMilli(), Cols: s.Cols, Rows: s.Rows}
			}
			r.server(a)
		}
		if n == 0 {
			return
		}
	}
}

func (r *rewinder) keys(names ...string) {
	r.t.Helper()
	for _, n := range names {
		r.update(key(n))
		r.answer()
	}
}

func (r *rewinder) want(row, says string) {
	r.t.Helper()
	if got := strings.TrimSpace(r.tabRow(0)); got != row {
		r.t.Errorf("shows %q, want %q", got, row)
	}
	if p := r.plain(); !strings.Contains(p, "REWIND  "+says) && !strings.Contains(p, "REWIND "+says) {
		r.t.Errorf("the bar doesn't say %q:\n%s", says, p[strings.LastIndex(strings.TrimRight(p, "\n"), "\n")+1:])
	}
}

// eleven is a rewinder whose session drew "screen 0" to "screen 10", ten
// seconds apart.
func eleven(t *testing.T) *rewinder {
	r := startRewinder(t)
	for i := range 11 {
		r.now = rewindStart.Add(time.Duration(i) * 10 * time.Second)
		r.shows(fmt.Sprintf("screen %d", i))
	}
	r.now = r.now.Add(4 * time.Second)
	r.srv.take()
	return r
}

// At the end it says so, and whether there were screens before it.
func TestRewindSaysWhereItEnds(t *testing.T) {
	r := startRewinder(t)
	r.now = rewindStart
	r.shows("only one")
	r.keys("ctrl+b", "]")
	r.want("only one", "now, with nothing earlier kept")
	r.keys("left")
	r.want("only one", "now, with nothing earlier kept")
	r.keys("esc")

	r.now = r.now.Add(8 * time.Minute)
	r.shows("second")
	r.now = r.now.Add(7 * time.Minute)
	r.shows("third")
	r.now = r.now.Add(4 * time.Minute)
	r.tab.Forget(r.now)
	r.srv.take()
	r.keys("ctrl+b", "]", "home")
	r.want("second", "11 min 0 s ago, 14:11:00, the end: earlier ones have gone")
}

func TestRewindSteps(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]")
	r.want("screen 10", "now")
	r.keys("left")
	r.want("screen 9", "14 s ago, 14:04:30")
	r.keys("left", "left")
	r.want("screen 7", "34 s ago, 14:04:10")
	r.keys("right")
	r.want("screen 8", "24 s ago, 14:04:20")
	r.keys("up")
	r.want("screen 7", "34 s ago")
	r.keys("pgup")
	r.want("screen 1", "1 min 34 s ago, 14:03:10")
	r.keys("home")
	r.want("screen 0", "1 min 44 s ago, 14:03:00, the earliest kept")
	r.keys("left")
	r.want("screen 0", "1 min 44 s ago")
	r.keys("pgdown", "down")
	r.want("screen 7", "34 s ago")
	r.keys("end")
	r.want("screen 10", "now")
	if _, _, ok := r.m.termCursor(); ok {
		t.Error("the program's cursor shows on a past screen")
	}
	r.keys("esc")
	if r.m.mode != modeTab || r.m.offLive() || strings.TrimSpace(r.tabRow(0)) != "screen 10" {
		t.Errorf("esc left it in %v showing %q", r.m.mode, r.tabRow(0))
	}
}

func TestRewindStaysWhileTheSessionWritesOn(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]")
	r.now = r.now.Add(6 * time.Second)
	r.shows("newer")
	r.want("screen 10", "10 s ago, 14:04:40")
	r.keys("left")
	r.want("screen 9", "20 s ago")
	r.keys("right", "right")
	r.want("newer", "now")
	r.keys("left", "esc")
	if got := strings.TrimSpace(r.tabRow(0)); got != "newer" {
		t.Errorf("esc shows %q", got)
	}
}

// Nothing typed, pasted, clicked or scrolled goes to the program, one that
// tracks the mouse included.
func TestRewindSendsTheProgramNothing(t *testing.T) {
	r := eleven(t)
	s := r.m.screens["a"]
	s.wantsWheel, s.wantsMouse = true, true
	r.keys("ctrl+b", "]", "a", "y", "1", "space", "backspace", "tab", "ctrl+c")
	r.update(tea.PasteMsg{Content: "rm -r recipes"})
	r.answer()
	r.want("screen 10", "now")
	r.update(wheel(true, testTabX+3, testTabY+3))
	r.answer()
	r.want("screen 9", "14 s ago")
	r.update(wheel(false, testTabX+3, testTabY+3))
	r.answer()
	r.want("screen 10", "now")
	r.update(tea.MouseClickMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	r.update(tea.MouseReleaseMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	r.answer()
	r.want("screen 10", "now")
}

// Keys held down while an answer is on its way are one ask when it comes.
func TestRewindAddsUpHeldKeys(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]")
	r.asks = 0
	for range 5 {
		r.update(key("left"))
	}
	r.answer()
	r.want("screen 5", "54 s ago")
	if r.asks != 2 {
		t.Errorf("%d asks for five keys", r.asks)
	}
}

// They're taken in the order they were pressed.
func TestRewindTakesHeldKeysInOrder(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]")
	for _, c := range []struct {
		keys []string
		at   string
	}{
		{[]string{"left", "home", "right", "right"}, "screen 2"},
		{[]string{"end", "left", "up", "left"}, "screen 7"},
		{[]string{"left", "home", "end"}, "screen 10"},
	} {
		for _, k := range c.keys {
			r.update(key(k))
		}
		r.answer()
		if got := strings.TrimSpace(r.tabRow(0)); got != c.at {
			t.Errorf("%v came to %q, want %q", c.keys, got, c.at)
		}
	}
}

// A float with no terminal of its own has nothing to rewind, and what's behind
// it isn't.
func TestRewindIsntForWhatIsBehindAFloat(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", ",") // the settings
	if r.m.shell.float == nil {
		t.Fatal("no float opened")
	}
	r.m.do(keys.Rewind) // from the palette, or its key
	if r.m.copy != nil {
		t.Error("it rewound the session behind the float")
	}
}

// Going to another pane leaves the first on its live screen, however much it
// has printed since.
func TestRewindInASplitEndsLive(t *testing.T) {
	r := readTwo(t, "off")
	r.press("ctrl+b", "]")
	if !r.m.stepping() {
		t.Fatal("it didn't start")
	}
	r.server(protocol.Message{Type: protocol.TypeRewind, ID: r.m.copy.past.asked, Tab: "a",
		Rewind: &protocol.Rewind{Step: 1, Oldest: 1, Newest: 2, Cols: 80, Rows: []string{"earlier"}}})
	r.print("a", 20)
	r.press("ctrl+shift+l")
	r.settle()
	if r.m.focused != "b" || r.m.copy != nil {
		t.Fatalf("on %s, rewound %v", r.m.focused, r.m.copy != nil)
	}
	r.wantTop("left a rewound pane", "a", liveTop+20)
}

func TestRewindCopiesFromAPastScreen(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left", "left")
	r.update(tea.MouseClickMsg{X: testTabX, Y: testTabY, Button: tea.MouseLeft})
	r.update(tea.MouseMotionMsg{X: testTabX + 7, Y: testTabY, Button: tea.MouseLeft})
	r.update(tea.MouseReleaseMsg{X: testTabX + 7, Y: testTabY, Button: tea.MouseLeft})
	r.answer()
	r.wantCopied("screen 8")

	r.keys("ctrl+b", "]", "left", "enter")
	if !strings.Contains(r.plain(), " COPY ") || !strings.Contains(r.plain(), "14 s ago") {
		t.Errorf("Enter doesn't say it's copying from then:\n%s", r.plain())
	}
	r.keys("g", "g", "k", "/", "n", "o", "p", "e", "enter") // nothing above it is from then
	if r.m.copy == nil || r.m.scroll.top != r.m.copy.base {
		t.Fatal("it went above the past screen")
	}
	r.keys("y", "y")
	r.wantCopied("screen 9")
	if r.m.offLive() {
		t.Error("copying didn't go back to now")
	}
}

// A screen drawn at another size shows its last rows, with nothing left over.
func TestRewindToAnotherSize(t *testing.T) {
	r := startRewinder(t)
	var tall []string
	for i := range testTabH + 5 {
		tall = append(tall, fmt.Sprintf("tall %d", i))
	}
	r.tab.Keep(r.now, r.now, 300, append(tall, "", "", ""))
	r.now = r.now.Add(time.Second)
	r.tab.Keep(r.now, r.now, 20, []string{"short", "\x1b[31mred\x1b[m"})
	r.now = r.now.Add(time.Second)
	r.shows("as it is")
	r.srv.take()
	r.keys("ctrl+b", "]", "left")
	r.want("short", "1 s ago")
	if got := strings.TrimSpace(r.tabRow(2)); got != "" {
		t.Errorf("under it: %q", got)
	}
	r.keys("left")
	r.want("tall 5", "2 s ago")
	if got := strings.TrimSpace(r.tabRow(testTabH - 1)); got != fmt.Sprintf("tall %d", testTabH+4) {
		t.Errorf("its last row: %q", got)
	}
}

func TestRewindEndsWithWhatItWasOn(t *testing.T) {
	says := map[string]string{
		"nothing kept":            "Nothing of this session's screen is kept",
		"a server from before it": "This session's screen can't be rewound now",
	}
	for name, do := range map[string]func(*rewinder){
		"another tab": func(r *rewinder) {
			r.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 1, Full: true, Lines: map[int]string{0: "b"}, Cursor: &protocol.Cursor{}})
		},
		"another size":   func(r *rewinder) { r.update(tea.WindowSizeMsg{Width: 100, Height: 30}) },
		"the tab closed": func(r *rewinder) { r.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs[1:]}) },
		"nothing kept": func(r *rewinder) {
			r.server(protocol.Message{Type: protocol.TypeRewind, ID: r.m.copy.past.asked, Tab: "a", Rewind: &protocol.Rewind{}})
		},
		"a server from before it": func(r *rewinder) {
			r.server(protocol.Message{Type: protocol.TypeError, ID: r.m.copy.past.asked, Text: "unknown message"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := eleven(t)
			r.keys("ctrl+b", "]", "left")
			r.update(key("left")) // not answered yet
			do(r)
			if r.m.copy != nil || r.m.mode == modeCopy {
				t.Fatal("still rewound")
			}
			if !strings.Contains(r.m.notice, says[name]) {
				t.Errorf("it says %q", r.m.notice)
			}
			if name != "a server from before it" {
				return
			}
			late := fmt.Sprintf("rewind-%d", r.m.reqSeq)
			r.m.startRewind() // whose own answer hasn't come
			if r.m.copy == nil {
				t.Fatal("it doesn't start again")
			}
			r.server(protocol.Message{Type: protocol.TypeRewind, ID: late, Tab: "a", Rewind: &protocol.Rewind{Step: 1, Oldest: 1, Newest: 1, Rows: []string{"late"}}})
			if strings.Contains(r.plain(), "late") {
				t.Error("a late answer shows")
			}
		})
	}
}

// Whatever ends it but the user, what they press next is for the past screens and
// never reaches the program, not after a pause either.
func TestNoKeyForAPastScreenReachesTheProgram(t *testing.T) {
	for name, end := range map[string]func(*rewinder){
		"a resize":           func(r *rewinder) { r.update(tea.WindowSizeMsg{Width: 100, Height: 30}) },
		"the server is back": func(r *rewinder) { r.update(reconnectedMsg{srv: r.srv}) },
		"nothing kept": func(r *rewinder) {
			r.server(protocol.Message{Type: protocol.TypeRewind, ID: r.m.copy.past.asked, Tab: "a", Rewind: &protocol.Rewind{}})
		},
		"refused": func(r *rewinder) {
			r.server(protocol.Message{Type: protocol.TypeError, ID: r.m.copy.past.asked, Text: "unknown message"})
		},
	} {
		for _, reading := range []bool{false, true} {
			if reading && (name == "nothing kept" || name == "refused") {
				continue // no answer is waited for then
			}
			t.Run(fmt.Sprintf("%s, reading %v", name, reading), func(t *testing.T) {
				r := eleven(t)
				now := r.now
				r.m.now = func() time.Time { return now }
				r.keys("ctrl+b", "]", "left")
				if reading {
					r.keys("enter")
				} else {
					r.update(key("left"))
				}
				end(r)
				if r.m.copy != nil {
					t.Fatal("still rewound")
				}
				if name == "a resize" && !strings.Contains(r.m.notice, "the window changed size") {
					t.Errorf("it says %q", r.m.notice)
				}
				if r.m.stoppedAt.IsZero() || r.m.stopped.tab != "" {
					t.Errorf("a key would go to %q", r.m.stopped.tab)
				}
				r.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 40, Full: true, WantsWheel: true, WantsMouse: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
				x, y := r.m.termOrigin()
				r.update(tea.MouseWheelMsg{X: x + 2, Y: y + 2, Button: tea.MouseWheelUp})
				r.update(tea.MouseClickMsg{X: x + 2, Y: y + 2, Button: tea.MouseLeft})
				r.update(tea.MouseReleaseMsg{X: x + 2, Y: y + 2, Button: tea.MouseLeft})
				for _, k := range []string{"up", "enter", "esc"} {
					r.update(key(k))
				}
				now = now.Add(time.Minute)
				r.update(stopOverMsg{})
				r.answer() // which fails for a key sent to the program
			})
		}
	}
}

// A server's message with the cursor on a past screen ends nothing.
func TestReadingAPastScreenGoesOn(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left", "enter")
	r.shows("more")
	if r.m.copy == nil || !r.m.stoppedAt.IsZero() {
		t.Errorf("rewound %v, stopped %v", r.m.copy != nil, r.m.stoppedAt)
	}
}

func TestRewindWithTheServerAway(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left")
	r.m.link = linkReconnecting
	r.update(key("up"))
	if r.m.copy == nil {
		t.Fatal("an arrow ended it")
	}
	r.update(key("esc"))
	if r.m.copy != nil {
		t.Error("esc doesn't leave")
	}
	r.answer()
}

// sent is how many keys, pastes, clicks and turns of the wheel the program got.
func (r *rewinder) sent() int {
	n := 0
	for _, q := range r.srv.take() {
		switch q.Type {
		case protocol.TypeKey, protocol.TypePaste, protocol.TypeMouse, protocol.TypeWheel:
			n++
		}
	}
	return n
}

// The key that leaves is often pressed twice or held down. The program gets it
// only once the user has let go for a moment, and gets any other at once.
func TestTheKeyThatLeavesIsNotTheProgramsToo(t *testing.T) {
	for name, keys := range map[string][]string{
		"esc": {"esc"}, "esc from the cursor": {"enter", "esc", "esc"}, "enter after copying": {"enter", "v", "enter"},
	} {
		t.Run(name, func(t *testing.T) {
			r := eleven(t)
			now := r.now
			r.m.now = func() time.Time { return now }
			r.keys("ctrl+b", "]", "left")
			r.keys(keys...)
			if r.m.copy != nil {
				t.Fatal("still rewound")
			}
			last := keys[len(keys)-1]
			x, y := r.m.termOrigin()
			r.m.screens["a"].wantsWheel = true
			for i := range 20 {
				wait := 90 * time.Millisecond
				if i == 0 {
					wait = 660 * time.Millisecond // as long as some computers wait to repeat
				}
				now = now.Add(wait)
				r.update(key(last))
			}
			r.m.leftPast.wheel = now
			for range 5 {
				now = now.Add(100 * time.Millisecond)
				r.update(tea.MouseWheelMsg{X: x + 2, Y: y + 2, Button: tea.MouseWheelUp})
			}
			if n := r.sent(); n != 0 {
				t.Errorf("the program got %d", n)
			}
			now = now.Add(typingPause)
			r.update(key(last))
			if n := r.sent(); n != 1 {
				t.Errorf("a new press: the program got %d", n)
			}

			r.keys("ctrl+b", "]", "left", "esc")
			r.update(key("x"))
			r.update(key("esc"))
			if n := r.sent(); n != 2 {
				t.Errorf("x and esc: the program got %d", n)
			}
		})
	}
}

// Esc with the cursor on a past screen goes back to stepping, so the arrows and
// enter after it are still for the past screens.
func TestEscFromTheCursorStepsOn(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left", "enter", "v", "esc")
	if !r.m.stepping() || r.m.copy.sel != selNone {
		t.Fatal("it isn't stepping")
	}
	r.keys("left")
	r.want("screen 8", "24 s ago")
	if _, _, ok := r.m.termCursor(); ok {
		t.Error("the cursor still shows")
	}
	r.keys("esc")
	if r.m.copy != nil {
		t.Error("esc again doesn't leave")
	}
}

func TestEscFromTheCursorWithTheServerAway(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left", "enter")
	r.m.link = linkReconnecting
	for _, k := range []string{"esc", "up", "enter"} {
		r.update(key(k))
	}
	if !r.m.stepping() || len(r.m.stopped.msgs) != 0 || r.sent() != 0 {
		t.Errorf("stepping %v, held %d for the program", r.m.stepping(), len(r.m.stopped.msgs))
	}
}

func TestTheKeyThatLeavesWithTheServerAway(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left")
	r.m.link = linkReconnecting
	r.update(key("esc"))
	r.update(key("esc"))
	if len(r.m.stopped.msgs) != 0 || r.sent() != 0 || strings.Contains(r.m.notice, "held") {
		t.Errorf("the second is kept for the program: %q", r.m.notice)
	}
}

// Rewind that can't start says so, and the arrows after it aren't the program's.
func TestRewindThatCannotStartStopsTyping(t *testing.T) {
	for name, do := range map[string]func(*rewinder){
		"no screen yet":         func(r *rewinder) { delete(r.m.screens, "a") },
		"another tab is coming": func(r *rewinder) { r.m.do(keys.NewTab) },
		"the server is away":    func(r *rewinder) { r.m.link = linkReconnecting },
	} {
		t.Run(name, func(t *testing.T) {
			r := eleven(t)
			do(r)
			for _, k := range []string{"ctrl+b", "]", "up", "enter"} {
				r.update(key(k))
			}
			if !strings.Contains(r.m.notice, cantRewind) || r.m.stopped.tab != "" || r.m.pastEnded.IsZero() {
				t.Errorf("%q, held for %q", r.m.notice, r.m.stopped.tab)
			}
			if n := r.sent(); n != 0 {
				t.Errorf("the program got %d", n)
			}
		})
	}
}

// A copy dragged out of a past screen ends rewinding when the user may think it's
// still up, and the bar had said that enter copies: typing stops for a moment.
func TestDraggingACopyFromAPastScreenStopsTyping(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left")
	x, y := r.m.termOrigin()
	x += r.m.gutter
	r.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.update(tea.MouseMotionMsg{X: x + 5, Y: y, Button: tea.MouseLeft})
	r.update(tea.MouseReleaseMsg{X: x + 5, Y: y, Button: tea.MouseLeft})
	if r.m.copy != nil {
		t.Fatal("still rewound")
	}
	if r.m.stoppedAt.IsZero() || !strings.HasSuffix(r.m.notice, typeAgain) || strings.Contains(r.m.notice, "stopped") {
		t.Errorf("the bar says %q", r.m.notice)
	}
	r.update(key("enter"))
	if n := r.sent(); n != 0 || len(r.m.stopped.msgs) != 0 {
		t.Errorf("enter: %d sent, %d held", n, len(r.m.stopped.msgs))
	}
}

func TestRewindLook(t *testing.T) {
	r := eleven(t)
	r.keys("ctrl+b", "]", "left")
	golden(t, r.harness, "rewind")
}

// BenchmarkRewind is a step back in the window: the answer to it and the
// drawing after.
func BenchmarkRewind(b *testing.B) {
	m := busyWindow(b, 500)
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Project: "p0", Tabs: slices.Clone(m.allTabs[:10]), Projects: m.projects}})
	m.goToTab("t0")
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeScreen, Tab: "t0", Rows: 40, Full: true, Lines: map[int]string{0: "now"}, Cursor: &protocol.Cursor{}}})
	m.startRewind()
	if m.copy == nil {
		b.Fatalf("it didn't start: tab %q, link %v, screen %v, nothing open %v", m.termID(), m.link, m.screens[m.termID()] != nil, m.nothingOpenTerm())
	}
	_, h := m.termArea()
	rows := make([]string, h)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		for y := range rows {
			rows[y] = fmt.Sprintf("\x1b[38;5;%dm⏺\x1b[m row %d of screen %d %s", i%200, y, i, strings.Repeat("text ", 18))
		}
		m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeRewind, ID: m.copy.past.asked, Tab: m.termID(),
			Rewind: &protocol.Rewind{Step: 5, Oldest: 1, Newest: 9, At: 1, Cols: 100, Rows: rows}}})
		m.View()
		m.Update(key("left"))
	}
}
