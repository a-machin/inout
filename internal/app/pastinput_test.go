package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/past"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pastInputs is every kind of input, each as it comes to the window: x, y is
// a cell on the program's screen, and hint a button of its own on the bar.
func pastInputs(x, y int, hint image.Point) map[string][]tea.Msg {
	click := func(x, y int) []tea.Msg {
		return []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}}
	}
	in := map[string][]tea.Msg{
		"a paste":                            {tea.PasteMsg{Content: "rm -r recipes"}},
		"a click on the bar":                 click(hint.X, hint.Y),
		"a click on the bar, up, enter":      append(click(hint.X, hint.Y), key("up"), key("enter")),
		"a plugin's key that isn't for here": {key("ctrl+shift+y")},
		"a click":                            click(x, y),
		"a right click":                      {tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseRight}},
		"a drag":                             {tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x + 4, Y: y, Button: tea.MouseLeft}},
		"wheel up":                           {tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp}},
		"wheel down":                         {tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}},
	}
	for _, k := range []string{"left", "right", "up", "down", "pgup", "pgdown", "home", "end", "enter", "esc", "q", "y", "v", "h", "x", "space", "tab", "backspace", "ctrl+c", "ctrl+d"} {
		in[k] = []tea.Msg{key(k)}
	}
	return in
}

var pastPlugins = protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{{ID: "tally.float", Title: "Tally: float only", When: []string{"float"}, Plugin: "tally", PluginName: "Tally"}},
	Keys:     []protocol.PluginKey{{Key: "ctrl+shift+y", Command: "tally.float", When: []string{"float"}}},
}

// rewindDirect is a key without the prefix that the user has given rewinding.
const rewindDirect = "ctrl+shift+u"

// pastTable is a session eleven screens on whose program wants all there is of
// the mouse, on a clock the test moves.
type pastTable struct {
	*rewinder
	got  []string    // what programs were given
	hint image.Point // a button of the program's own on the bar
}

// inputs is every input for where things are now.
func (p *pastTable) inputs() map[string][]tea.Msg {
	a := p.m.progArea()
	hint := p.hint
	hint.Y = p.m.shellLayout().Bar.Y
	return pastInputs(a.X+3, a.Y+3, hint)
}

// pastTabs are threeTabs, the first with a program that has a button.
func pastTabs() []protocol.TabInfo {
	tabs := slices.Clone(threeTabs)
	for i := range tabs {
		tabs[i].Hints = []protocol.TabHint{{Key: "o", Label: "bake it all at once", Press: "o"}}
	}
	return tabs
}

func startPastTable(t *testing.T) *pastTable {
	p := &pastTable{rewinder: eleven(t)}
	p.m.now = func() time.Time { return p.now }
	p.m.set.Keys = map[string]string{"rewind": rewindDirect}
	p.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &pastPlugins})
	p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pastTabs()})
	p.screens()
	rows := strings.Split(strings.TrimRight(p.plain(), "\n"), "\n")
	bar := rows[len(rows)-1]
	i := strings.Index(bar, "bake it")
	if i < 0 {
		t.Fatalf("the bar has no button: %q", bar)
	}
	p.hint = image.Point{X: ansi.StringWidth(bar[:i]) + 2}
	p.take()
	p.got = nil
	return p
}

func (p *pastTable) screens() {
	for _, id := range []string{"a", "b"} {
		if p.m.listed(id) {
			p.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Rows: 40, Full: true, WantsWheel: true, WantsMouse: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
		}
	}
}

func (p *pastTable) take() {
	for _, q := range p.srv.take() {
		switch q.Type {
		case protocol.TypeKey, protocol.TypePaste, protocol.TypeWheel, protocol.TypeMouse:
			p.got = append(p.got, q.Type+" to "+q.Tab)
		case protocol.TypeRewind:
			a := protocol.Message{Type: q.Type, ID: q.ID, Tab: q.Tab, Rewind: &protocol.Rewind{}}
			if s, ok := p.tab.Move(q.Rewind.Step, q.Rewind.By, time.Duration(q.Rewind.Ms)*time.Millisecond); ok {
				a.Rewind = &protocol.Rewind{Step: s.Step, Oldest: s.Oldest, Newest: s.Newest, At: s.At.UnixMilli(), Cols: s.Cols, Rows: s.Rows}
			}
			p.server(a)
		}
	}
}

// input is msgs coming a tenth of a second after what was before them.
func (p *pastTable) input(msgs ...tea.Msg) {
	for _, msg := range msgs {
		p.now = p.now.Add(100 * time.Millisecond)
		p.update(msg)
		p.take()
	}
}

// settled is all that can still send what was held: the user pausing, the server
// back, its tabs and screens.
func (p *pastTable) settled() {
	for range 2 {
		p.now = p.now.Add(2 * time.Second)
		p.update(stopOverMsg{})
		p.take()
		if p.m.link != linkUp {
			p.update(reconnectedMsg{srv: p.srv})
			p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pastTabs()})
		}
		p.screens()
		p.take()
	}
}

func (p *pastTable) rewind(reading bool) {
	p.input(key("ctrl+b"), key("]"), key("left"))
	if reading {
		p.input(key("enter"))
	}
	if p.m.copy == nil || p.m.copy.past == nil || p.m.copy.past.reading != reading {
		p.t.Fatal("it isn't rewound")
	}
}

// Each input reaches the program when there's no rewinding, or what follows
// would show nothing.
func TestEachInputReachesTheProgramOtherwise(t *testing.T) {
	for name, msgs := range startPastTable(t).inputs() {
		t.Run(name, func(t *testing.T) {
			p := startPastTable(t)
			p.input(msgs...)
			if len(p.got) == 0 {
				t.Error("nothing came")
			}
		})
	}
}

// Every input, with a past screen up and in the first moment after rewinding
// has ended in every way it can, or hasn't started. None of it ever reaches a
// program, however long after.
func TestNoInputForAPastScreenReachesAProgram(t *testing.T) {
	size := func(w, h int) func(*pastTable) {
		return func(p *pastTable) { p.input(tea.WindowSizeMsg{Width: w, Height: h}) }
	}
	away := func(p *pastTable) { p.m.link = linkReconnecting }
	back := func(p *pastTable) { p.update(reconnectedMsg{srv: p.srv}) }
	tabs := func(tabs []protocol.TabInfo) func(*pastTable) {
		return func(p *pastTable) { p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs}) }
	}
	answer := func(kind string) func(*pastTable) {
		return func(p *pastTable) {
			p.update(key("left")) // asked, and not answered yet
			id := p.m.copy.past.asked
			p.srv.take()
			p.server(protocol.Message{Type: kind, ID: id, Tab: "a", Text: "unknown message", Rewind: &protocol.Rewind{}})
		}
	}
	both, stepping := []bool{false, true}, []bool{false}
	for name, end := range map[string]struct {
		reading []bool
		do      []func(*pastTable)
	}{
		"still up":                       {both, nil},
		"still up, server away":          {both, []func(*pastTable){away}},
		"a resize":                       {both, []func(*pastTable){size(100, 30)}},
		"two resizes":                    {both, []func(*pastTable){size(100, 30), size(130, 36)}},
		"too small, and back":            {both, []func(*pastTable){size(20, 5), size(120, 32)}},
		"the server back":                {both, []func(*pastTable){away, back}},
		"the server back, with its tabs": {both, []func(*pastTable){away, back, tabs(pastTabs())}},
		"nothing kept":                   {stepping, []func(*pastTable){answer(protocol.TypeRewind)}},
		"refused":                        {stepping, []func(*pastTable){answer(protocol.TypeError)}},
		"the tab closed":                 {both, []func(*pastTable){tabs(pastTabs()[1:])}},
		"the program started again": {both, []func(*pastTable){func(p *pastTable) {
			again := pastTabs()
			again[0].Gen++
			p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: again})
		}}},
		"typing stopped again": {both, []func(*pastTable){size(100, 30), func(p *pastTable) { p.m.stopTyping("The tab didn't open") }}},
		"typing let on":        {both, []func(*pastTable){size(100, 30), func(p *pastTable) { p.m.typeAnew() }}},
		"moved to another tab": {both, []func(*pastTable){func(p *pastTable) {
			p.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 40, Full: true, WantsWheel: true, WantsMouse: true, Lines: map[int]string{0: "b"}, Cursor: &protocol.Cursor{}})
		}}},
	} {
		for _, reading := range end.reading {
			for in := range pastInputs(0, 0, image.Point{}) {
				up := strings.HasPrefix(name, "still up")
				t.Run(name+map[bool]string{true: ", from the cursor"}[reading]+"/"+in, func(t *testing.T) {
					p := startPastTable(t)
					p.rewind(reading)
					for _, do := range end.do {
						do(p)
						p.take()
					}
					if up == (p.m.copy == nil || p.m.copy.past == nil) {
						t.Fatalf("rewound: %v", !up)
					}
					if p.m.link == linkUp {
						p.screens()
					}
					// Once with a past screen up, as it may be what leaves it.
					p.input(p.inputs()[in]...)
					if !up {
						p.input(p.inputs()[in]...)
						p.input(p.inputs()[in]...)
					}
					p.settled()
					if len(p.got) != 0 {
						t.Errorf("programs were given %v", p.got)
					}
				})
			}
		}
	}
}

// In a window with its lists beside the session, what the mouse does on them
// just after rewinding ended isn't the pause that lets typing on again: it may
// have been for the past screen, and what's pressed next too.
func TestTheMouseElsewhereIsNoPauseAfterRewinding(t *testing.T) {
	for _, on := range []string{"a column's title", "a notice", "another session", "this session's row", "the wheel over the lists"} {
		t.Run(on, func(t *testing.T) {
			p := startPastTable(t)
			p.m.zoomed = false
			p.input(tea.WindowSizeMsg{Width: 170, Height: 40})
			p.screens()
			p.rewind(false)
			p.input(tea.WindowSizeMsg{Width: 168, Height: 38})
			p.screens()
			if p.m.pastEnded.IsZero() {
				t.Fatal("it hasn't ended")
			}
			at := image.Point{X: 1}
			switch on {
			case "a column's title":
			case "a notice":
				p.m.startToast(&toast{kind: toastNote, tab: "a", line: "the scones are done", until: p.now.Add(time.Minute)})
				if !toastShows(p.harness) {
					t.Fatal("it doesn't show")
				}
				r := toastAt(p.harness)
				at = image.Point{X: r.X + 2, Y: r.Y}
			default:
				name := "logs"
				if on == "this session's row" {
					name = "zsh"
				}
				at.Y = -1
				for y, line := range strings.Split(p.plain(), "\n") {
					if i := strings.Index(line, name); y > 0 && i >= 0 && !p.m.overSessions(ansi.StringWidth(line[:i]), y) {
						at = image.Point{X: ansi.StringWidth(line[:i]) + 1, Y: y}
						break
					}
				}
			}
			if at.Y < 0 || p.m.overSessions(at.X, at.Y) {
				t.Fatalf("%v isn't on the lists:\n%s", at, p.plain())
			}
			var msg tea.Msg = tea.MouseClickMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft}
			if on == "the wheel over the lists" {
				msg = tea.MouseWheelMsg{X: at.X, Y: at.Y, Button: tea.MouseWheelDown}
			}
			p.now = p.now.Add(750 * time.Millisecond)
			p.input(msg)
			p.now = p.now.Add(150 * time.Millisecond)
			p.input(key("up"), key("enter"))
			if len(p.got) != 0 {
				t.Errorf("programs were given %v", p.got)
			}
			if p.m.stoppedAt.IsZero() {
				t.Error("nothing says to pause")
			}
			p.settled()
			p.m.Focus(BlockTerminal)
			p.input(key("x"))
			if len(p.got) != 1 {
				t.Errorf("then x: %v", p.got)
			}
		})
	}
}

// A click on a past screen starts a selection, with the user's keys in the strip
// under the session too, and one that ends rewinding all the same isn't the user
// leaving it.
func TestAClickOnAPastScreenIsNoWayOut(t *testing.T) {
	click := func(p *pastTable) {
		a := p.m.progArea()
		p.input(tea.MouseClickMsg{X: a.X + 3, Y: a.Y + 1, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: a.X + 3, Y: a.Y + 1, Button: tea.MouseLeft})
	}
	in := func(h *harness) *pastTable {
		p := &pastTable{rewinder: &rewinder{harness: h, tab: past.New(past.Usual).Tab(), now: rewindStart}}
		h.m.now = func() time.Time { return p.now }
		for i := range 5 {
			p.tab.Keep(p.now, p.now, 80, []string{fmt.Sprintf("screen %d", i)})
			p.now = p.now.Add(time.Second)
		}
		return p
	}
	fromStrip := func(t *testing.T) *pastTable {
		h := dockWindow(t)
		p := in(h)
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, WantsWheel: true, WantsMouse: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
		h.m.dock.in = true
		h.m.syncShow()
		p.take()
		p.got = nil
		p.rewind(false)
		return p
	}
	t.Run("from the strip, on the session's border", func(t *testing.T) {
		p := fromStrip(t)
		a := p.m.progArea()
		p.input(tea.MouseClickMsg{X: a.X - 1, Y: a.Y + 3, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: a.X - 1, Y: a.Y + 3, Button: tea.MouseLeft})
		if p.m.copy != nil {
			t.Fatal("it's still rewound, so this shows nothing")
		}
		p.input(key("up"), key("enter"))
		p.settled()
		if len(p.got) != 0 {
			t.Errorf("programs were given %v", p.got)
		}
	})
	t.Run("another pane taken out", func(t *testing.T) {
		p := in(splitWindow(t))
		p.rewind(false)
		r := p.m.paneRect("b")
		x := r.X + r.W - 1
		for x > r.X && p.m.unsplitAt(x, r.Y) != "b" {
			x--
		}
		p.input(tea.MouseClickMsg{X: x, Y: r.Y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: r.Y, Button: tea.MouseLeft})
		if len(p.m.splits) != 0 || p.m.copy != nil {
			t.Fatalf("splits %v, still rewound %v, so this shows nothing", p.m.splits, p.m.copy != nil)
		}
		p.input(key("up"), key("enter"))
		p.settled()
		if len(p.got) != 0 {
			t.Errorf("programs were given %v", p.got)
		}
	})
	t.Run("from the strip", func(t *testing.T) {
		p := fromStrip(t)
		click(p)
		if p.m.copy == nil || p.m.copy.past == nil {
			t.Error("the click ended rewinding")
		}
		p.input(key("up"), key("enter"))
		if len(p.got) != 0 {
			t.Errorf("programs were given %v", p.got)
		}
	})
	t.Run("ended by it", func(t *testing.T) {
		p := startPastTable(t)
		p.rewind(false)
		a := p.m.progArea()
		msg := tea.MouseClickMsg{X: a.X + 3, Y: a.Y + 1, Button: tea.MouseLeft}
		p.m.past = p.m.forPast(msg)
		p.m.leaveCopy()
		p.m.rewindGone(p.m.notice, msg)
		p.input(key("up"), key("enter"))
		p.settled()
		if len(p.got) != 0 {
			t.Errorf("programs were given %v", p.got)
		}
	})
}

func TestNoInputAfterRewindDidNotStartReachesAProgram(t *testing.T) {
	refused := func(p *pastTable) {
		p.server(protocol.Message{Type: protocol.TypeError, ID: p.m.asked[len(p.m.asked)-1].id, Text: "no room"})
	}
	after := map[string]func(*pastTable){"another tab on its way, refused": refused}
	for name, do := range map[string]func(*pastTable){
		"another tab on its way, refused": func(p *pastTable) { p.m.do(keys.NewTab) },
		"no screen yet":                   func(p *pastTable) { delete(p.m.screens, "a") },
		"the server away":                 func(p *pastTable) { p.m.link = linkReconnecting },
		"another tab on its way":          func(p *pastTable) { p.m.do(keys.NewTab) },
		"a float on its way":              func(p *pastTable) { p.m.do(keys.Float) },
		"typing stopped":                  func(p *pastTable) { p.m.stopTyping("The tab closed") },
	} {
		for in := range pastInputs(0, 0, image.Point{}) {
			for _, by := range [][]string{{"ctrl+b", "]"}, {rewindDirect}} {
				t.Run(name+", by "+strings.Join(by, " ")+"/"+in, func(t *testing.T) {
					p := startPastTable(t)
					do(p)
					p.take()
					for _, k := range by {
						p.input(key(k))
					}
					if (p.m.copy != nil) != (name == "typing stopped") {
						t.Fatalf("rewound %v", p.m.copy != nil)
					}
					if then := after[name]; then != nil {
						then(p)
					}
					for range 3 {
						p.input(p.inputs()[in]...)
					}
					p.settled()
					if len(p.got) != 0 {
						t.Errorf("programs were given %v", p.got)
					}
				})
			}
		}
	}
}

// Keys kept while the agents to pick from were on their way are done all at
// once when they come. Rewinding can't start among them, as the picked one's tab
// is on its way.
func TestNoKeptKeyForAPastScreenReachesAProgram(t *testing.T) {
	p := startPastTable(t)
	p.input(key("ctrl+b"), key("C"))
	if !p.m.agentsComing() {
		t.Fatal("no agents are on their way")
	}
	for _, k := range []string{"enter", "ctrl+b", "]", "left", "up", "enter", "q"} {
		p.input(key(k))
	}
	answerAgents(t, p.harness, someAgents)
	p.take()
	if p.m.pastEnded.IsZero() {
		t.Fatal("it wasn't asked to rewind")
	}
	p.settled()
	came := append(pastTabs(), protocol.TabInfo{ID: "n", Name: "goose", Kind: "shell", Cwd: "/home/me/one", Order: 3})
	p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: came})
	p.server(protocol.Message{Type: protocol.TypeScreen, Tab: "n", Focused: "n", Rows: 40, Full: true, Lines: map[int]string{0: "n"}, Cursor: &protocol.Cursor{}})
	p.settled()
	if len(p.got) != 0 {
		t.Errorf("programs were given %v", p.got)
	}
}

// What the user leaves with, held down or running on. Anything else after it is
// theirs for the program.
func TestWhatLeavesAPastScreenDoesNotRunOn(t *testing.T) {
	for _, reading := range []bool{false, true} {
		for _, leave := range [][]string{{"esc"}, {"v", "enter"}, {"v", "y"}} {
			last := leave[len(leave)-1]
			t.Run(map[bool]string{true: "from the cursor, "}[reading]+last, func(t *testing.T) {
				p := startPastTable(t)
				if len(leave) > 1 != reading && last != "esc" {
					t.Skip("it copies, which takes the cursor")
				}
				p.rewind(reading)
				for _, k := range leave {
					p.input(key(k))
				}
				if reading && last == "esc" {
					p.input(key(last)) // the first goes back to stepping
				}
				if p.m.copy != nil {
					t.Fatal("still rewound")
				}
				a := p.m.progArea()
				for range 8 {
					p.input(tea.MouseWheelMsg{X: a.X + 3, Y: a.Y + 3, Button: tea.MouseWheelUp})
				}
				p.now = p.now.Add(-800 * time.Millisecond) // the key is held from when it left, not after the wheel
				for range 8 {
					p.input(key(last))
				}
				p.settled()
				if len(p.got) != 0 {
					t.Errorf("programs were given %v", p.got)
				}
				p.input(key("x"), key(last))
				if len(p.got) != 2 {
					t.Errorf("then x and %s: %v", last, p.got)
				}
			})
		}
	}
}

// Copying takes the user out of the past screen, and what they press next may still
// be for it: the bar had said that enter copies, or the selection was wrong.
func TestNothingFollowsACopyFromAPastScreenToAProgram(t *testing.T) {
	drag := func(p *pastTable) {
		a := p.m.progArea()
		p.input(tea.MouseClickMsg{X: a.X + 1, Y: a.Y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: a.X + 5, Y: a.Y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: a.X + 5, Y: a.Y, Button: tea.MouseLeft})
	}
	keyed := func(ks ...string) func(*pastTable) {
		return func(p *pastTable) {
			for _, k := range append([]string{"enter"}, ks...) {
				p.input(key(k))
			}
		}
	}
	for how, leave := range map[string]func(*pastTable){"a drag": drag, "y": keyed("v", "y"), "enter": keyed("v", "enter"), "p": keyed("v", "p")} {
		for in := range pastInputs(0, 0, image.Point{}) {
			t.Run(how+"/"+in, func(t *testing.T) {
				p := startPastTable(t)
				p.rewind(false)
				leave(p)
				if p.m.copy != nil {
					t.Fatal("still rewound")
				}
				for range 3 {
					p.input(p.inputs()[in]...)
				}
				drag(p)
				p.settled()
				if len(p.got) != 0 {
					t.Errorf("programs were given %v", p.got)
				}
				p.m.Focus(BlockTerminal)
				if p.m.mode == modeTab && p.m.shell.float == nil {
					if p.input(key("x")); len(p.got) != 1 {
						t.Errorf("then x: %v", p.got)
					}
				}
			})
		}
	}
}

// What a plugin opens on being sent some of a past screen is for the user to type in
// at once, and the program behind it still gets nothing.
func TestAPluginSentSomeOfAPastScreenHasTheKeysAtOnce(t *testing.T) {
	p := startPastTable(t)
	info := pastPlugins
	info.Commands = append(slices.Clone(info.Commands), notesSelection.Commands...)
	info.Selections = notesSelection.Selections
	p.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	p.rewind(true)
	p.input(key("v"), key("Y"))
	if p.m.copy != nil || p.m.pastSent.plugin == "" {
		t.Fatalf("still rewound %v, sent %q", p.m.copy != nil, p.m.pastSent.plugin)
	}
	p.input(key("x"))
	if len(p.got) != 0 {
		t.Fatalf("programs were given %v", p.got)
	}
	p.m.openPalette(false) // stands in for the plugin's own
	p.input(key("s"), key("p"))
	if got := p.m.palette.input.Value(); got != "sp" {
		t.Errorf("what it opened has %q", got)
	}
	if len(p.got) != 0 {
		t.Errorf("programs were given %v", p.got)
	}
}

// Other ways out, and what's pressed when the user takes it that the past screen is
// still up.
func TestOtherWaysOutOfAPastScreenLetNothingThrough(t *testing.T) {
	press := func(p *pastTable, ks ...string) {
		for _, k := range ks {
			p.input(key(k))
		}
	}
	plugin := func(p *pastTable) {
		info := p.m.plugins
		info.Selections = notesSelection.Selections
		info.Commands = append(slices.Clone(info.Commands), notesSelection.Commands...)
		p.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	}
	strip := func(t *testing.T) *pastTable {
		h := dockWindow(t)
		p := &pastTable{rewinder: &rewinder{harness: h, tab: past.New(past.Usual).Tab(), now: rewindStart}}
		h.m.now = func() time.Time { return p.now }
		p.tab.Keep(p.now, p.now, 80, []string{"screen 0"})
		p.tab.Keep(p.now.Add(time.Second), p.now.Add(time.Second), 80, []string{"screen 1"})
		p.now = p.now.Add(2 * time.Second)
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
		h.m.dock.in = true
		h.m.syncShow()
		p.take()
		p.got = nil
		return p
	}
	for name, do := range map[string]func(*testing.T) *pastTable{
		"sent to a plugin from the strip": func(t *testing.T) *pastTable {
			p := strip(t)
			plugin(p)
			h := p.m.dock.in
			p.rewind(true)
			if press(p, "v", "Y"); !h || p.m.pastSent.plugin == "" {
				t.Fatalf("in the strip %v, sent %q", h, p.m.pastSent.plugin)
			}
			return p
		},
		"sent to a plugin, and moved to another tab": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			plugin(p)
			p.rewind(true)
			press(p, "v", "Y")
			p.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 40, Full: true, Lines: map[int]string{0: "b"}, Cursor: &protocol.Cursor{}})
			return p
		},
		"copy mode's key from the cursor, and esc": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+x", "ctrl+x")
			if !p.m.stepping() {
				t.Error("it isn't stepping")
			}
			return p
		},
		"the prefix, let go": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b", "esc")
			return p
		},
		"the prefix and a key that does nothing": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b", "f12")
			return p
		},
		"the prefix, and a move to a pane there isn't": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b", "up")
			return p
		},
		"the prefix, and an action with nothing to do": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b", "=")
			return p
		},
		"the prefix, and a paste": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b")
			p.input(tea.PasteMsg{Content: "rm -r recipes"})
			return p
		},
		"the prefix, and the mouse": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b")
			p.now = p.now.Add(300 * time.Millisecond)
			p.input(p.inputs()["wheel up"]...)
			p.input(p.inputs()["a click"]...)
			press(p, "esc")
			return p
		},
		"the prefix, from the strip": func(t *testing.T) *pastTable {
			p := strip(t)
			p.rewind(false)
			press(p, "ctrl+b", "esc")
			return p
		},
		"the prefix, and up out of the strip": func(t *testing.T) *pastTable {
			p := strip(t)
			p.rewind(false)
			if press(p, "ctrl+b", "up"); p.m.dock.in {
				t.Fatal("still in the strip")
			}
			return p
		},
		"the prefix, and down into the strip": func(t *testing.T) *pastTable {
			p := strip(t)
			p.m.dockLeave()
			p.take()
			p.got = nil
			p.rewind(false)
			if press(p, "ctrl+b", "down"); !p.m.dock.in {
				t.Fatal("not in the strip")
			}
			return p
		},
		"the prefix, the window moved, and let go": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b")
			p.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 40, Full: true, Lines: map[int]string{0: "b"}, Cursor: &protocol.Cursor{}})
			if p.m.focused != "b" {
				t.Fatal("it hasn't moved")
			}
			press(p, "esc")
			return p
		},
		"the prefix, let go, with an earlier tab on its way": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.m.do(keys.NewTab)
			p.m.goToTab("b")
			p.take()
			if p.m.forTab() || !p.m.onTheWay() {
				t.Fatalf("for the tab %v, on its way %v", p.m.forTab(), p.m.onTheWay())
			}
			p.rewind(false)
			press(p, "ctrl+b", "esc")
			return p
		},
		"sent to a plugin, and another's float opens": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			plugin(p)
			p.rewind(true)
			press(p, "v", "Y")
			p.m.shell.float = &spaceFloat{owner: "a", tab: "b"}
			if p.m.pastSent.opened(p.m) {
				t.Error("it counts as the plugin's own")
			}
			p.m.shell.float = nil
			return p
		},
		"the prefix, let go just after a copy": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(true)
			press(p, "v", "y", "ctrl+b", "esc")
			return p
		},
		"the prefix, and the server away": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(false)
			press(p, "ctrl+b")
			p.m.link = linkReconnecting
			press(p, "esc")
			return p
		},
		"nowhere to pin it, by the bar": func(t *testing.T) *pastTable {
			p := startPastTable(t)
			p.rewind(true)
			press(p, "v")
			bar := tea.MouseClickMsg{X: 1, Y: p.m.shellLayout().Bar.Y, Button: tea.MouseLeft}
			p.m.past = p.m.forPast(bar)
			was := p.m.notice
			p.m.noPins()
			p.m.rewindGone(was, bar)
			return p
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := do(t)
			press(p, "up", "enter", "enter")
			p.settled()
			if len(p.got) != 0 {
				t.Errorf("programs were given %v", p.got)
			}
		})
	}
}

// The prefix from a past screen still does what it does: what it opens or goes to
// has the keys at once.
func TestThePrefixFromAPastScreenStillWorks(t *testing.T) {
	for name, c := range map[string]struct {
		key string
		ok  func(m *Model) bool
	}{
		"the palette":  {":", func(m *Model) bool { return m.paletteUp() }},
		"another tab":  {"2", func(m *Model) bool { return m.focused == "b" }},
		"a new tab":    {"c", func(m *Model) bool { return m.forTab() }},
		"help":         {"?", func(m *Model) bool { return m.shell.float != nil }},
		"rewind again": {"]", func(m *Model) bool { return m.stepping() }},
	} {
		t.Run(name, func(t *testing.T) {
			p := startPastTable(t)
			p.rewind(false)
			p.input(key("ctrl+b"), key(c.key))
			if !c.ok(p.m) || !p.m.stoppedAt.IsZero() {
				t.Errorf("done %v, typing stopped %v: %q", c.ok(p.m), !p.m.stoppedAt.IsZero(), p.m.notice)
			}
		})
	}
}

// A plugin's key after the prefix opens what it opens once the server has said
// so, and that has the keys at once. Another plugin's hasn't.
func TestAPluginsKeyAfterThePrefixFromAPastScreen(t *testing.T) {
	for _, plugin := range []string{"tally", "someone-else"} {
		p := startPastTable(t)
		info := pastPlugins
		info.Commands = append(slices.Clone(info.Commands), protocol.PluginCommand{ID: "tally.ask", Title: "Tally: ask", Plugin: "tally", PluginName: "Tally"})
		info.Keys = append(slices.Clone(info.Keys), protocol.PluginKey{Key: "prefix T", Command: "tally.ask"})
		p.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
		p.rewind(false)
		p.input(key("ctrl+b"), key("T"))
		p.m.mode, p.m.plugInput = modePluginInput, &pluginInput{plugin: plugin, tab: "a", input: NewInput("", false)}
		if got := p.m.pastSent.opened(p.m); got != (plugin == "tally") {
			t.Errorf("%s: its own %v, sent to %q", plugin, got, p.m.pastSent.plugin)
		}
		if len(p.got) != 0 {
			t.Errorf("programs were given %v", p.got)
		}
	}
}

// A question that waited for rewinding to end opens as it does, and a click that
// was for the past screen or rewinding's bar isn't its answer, or any pop-up's.
func TestAClickAsRewindingEndsAnswersNothing(t *testing.T) {
	for name, end := range map[string]func(p *pastTable){
		"left by esc":             func(p *pastTable) { p.input(key("esc"), key("esc")) },
		"copied, then the prefix": func(p *pastTable) { p.input(key("v"), key("y"), key("ctrl+b")) },
		"copied":                  func(p *pastTable) { p.input(key("v"), key("y")) },
		"by itself": func(p *pastTable) {
			p.update(tea.WindowSizeMsg{Width: 150, Height: 45})
			p.take()
		},
	} {
		for _, bar := range []bool{false, true} {
			t.Run(fmt.Sprint(name, ", on the bar ", bar), func(t *testing.T) {
				p := startPastTable(t)
				p.rewind(true)
				p.server(askMsg("q1", true))
				if p.m.mode == modeConfirm {
					t.Fatal("it didn't wait")
				}
				end(p)
				p.server(askMsg("q1", true))
				if p.m.mode != modeConfirm {
					t.Fatalf("mode %v", p.m.mode)
				}
				sweep := func() {
					lines := strings.Split(p.plain(), "\n")
					for y := range lines {
						if on := y == p.m.shellLayout().Bar.Y; on != bar {
							continue
						}
						for x := 0; x < 150 && p.m.mode == modeConfirm; x += 2 {
							p.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
							p.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
						}
					}
				}
				p.now = p.now.Add(600 * time.Millisecond)
				if sweep(); p.m.mode != modeConfirm {
					t.Error("a click answered it")
				}
				p.now = p.now.Add(700 * time.Millisecond)
				if sweep(); p.m.mode != modeConfirm {
					t.Error("the next click, soon after that one, answered it")
				}
				p.now = p.now.Add(2 * time.Second)
				if sweep(); p.m.mode == modeConfirm {
					t.Error("no click answers it after a pause")
				}
			})
		}
	}
}

// A plugin's float, as one with a decision in it, or an agent's shell waits for rewinding to end the
// same way, and has no click that was for the past screen.
func TestAClickAsRewindingEndsIsNotForAFloat(t *testing.T) {
	shell := protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatShell: true, ProjectID: "pa", Running: true}
	for _, c := range []struct {
		by, id string
		tab    protocol.TabInfo
		open   protocol.Message
	}{
		{"esc", "pt", tallyPanelTab, pluginOpens["panel"].open},
		{"the bar", "pt", tallyPanelTab, pluginOpens["panel"].open},
		{"esc", "fs", shell, protocol.Message{Type: protocol.TypeShell, Tab: "fs"}},
		{"esc from the float's other shell", "fs", shell, protocol.Message{Type: protocol.TypeShell, Tab: "fs"}},
	} {
		by := c.by
		t.Run(by+", "+c.id, func(t *testing.T) {
			h := waitWindow(t)
			tally := c.tab
			tally.Hints = []protocol.TabHint{{Key: "y", Label: "yes, bake them", Press: "y"}}
			bring(h, overlayOf("ov", "a1"), tally)
			p := &pastTable{rewinder: &rewinder{harness: h, tab: past.New(past.Usual).Tab(), now: rewindStart}}
			h.m.now = func() time.Time { return p.now }
			p.tab.Keep(p.now, p.now, 80, []string{"screen 0"})
			p.tab.Keep(p.now.Add(time.Second), p.now.Add(time.Second), 80, []string{"screen 1"})
			p.now = p.now.Add(2 * time.Second)
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
			if by != "esc" && by != "the bar" {
				other := shell
				other.ID = "f0"
				bring(h, overlayOf("ov", "a1"), tally, other)
				h.server(protocol.Message{Type: protocol.TypeShell, Tab: "f0"})
				h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "f0", Rows: 20, Full: true, Lines: map[int]string{0: "live"}, Cursor: &protocol.Cursor{}})
				if h.m.termID() != "f0" {
					t.Fatalf("on %q", h.m.termID())
				}
			}
			p.rewind(false)
			h.server(c.open)
			if h.m.termID() == c.id {
				t.Fatal("it didn't wait")
			}
			p.now = p.now.Add(3 * time.Second)
			if by != "the bar" {
				p.input(key("esc"))
			} else {
				bar := h.m.shellLayout().Bar
				rows := strings.Split(p.plain(), "\n")
				i := strings.Index(rows[bar.Y], "back to now")
				if i < 0 {
					t.Fatal(rows[bar.Y])
				}
				p.input(tea.MouseClickMsg{X: ansi.StringWidth(rows[bar.Y][:i]) + 1, Y: bar.Y, Button: tea.MouseLeft})
			}
			if p.m.copy != nil {
				t.Fatal("it's still rewound")
			}
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: c.id, Rows: 20, Full: true, WantsMouse: true, Lines: map[int]string{0: "y yes"}, Cursor: &protocol.Cursor{}})
			t.Logf("open as it ended: %v", h.m.shell.float != nil)
			click := func() {
				p.got = nil
				r := h.m.shellLayout().Term
				if f := h.m.shell.float; f != nil {
					r = h.m.slotRect(f)
				}
				p.input(tea.MouseClickMsg{X: r.X + r.W/2, Y: r.Y + r.H/2, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: r.X + r.W/2, Y: r.Y + r.H/2, Button: tea.MouseLeft})
			}
			onBar := func() {
				p.got = nil
				for x := 0; x < 150; x++ {
					p.update(tea.MouseClickMsg{X: x, Y: h.m.shellLayout().Bar.Y, Button: tea.MouseLeft})
					p.update(tea.MouseReleaseMsg{X: x, Y: h.m.shellLayout().Bar.Y, Button: tea.MouseLeft})
				}
				p.take()
			}
			p.now = p.now.Add(600 * time.Millisecond)
			if onBar(); len(p.got) != 0 {
				t.Errorf("from the bar its program was given %v", p.got)
			}
			if click(); slices.Contains(p.got, protocol.TypeMouse+" to "+c.id) {
				t.Errorf("its program was given %v", p.got)
			}
			p.settled()
			if h.m.shell.float == nil {
				t.Fatal("it never opened")
			}
			if click(); !slices.Contains(p.got, protocol.TypeMouse+" to "+c.id) {
				t.Errorf("after a pause its program was given %v", p.got)
			}
			if onBar(); !slices.Contains(p.got, protocol.TypeKey+" to "+c.id) {
				t.Errorf("after a pause the bar gave its program %v", p.got)
			}
		})
	}
}

// The key that left, pressed again and again at any pace a held key or an
// impatient finger has.
func TestTheLeavingKeyPressedAgainReachesNoProgram(t *testing.T) {
	for _, every := range []time.Duration{30 * time.Millisecond, 90 * time.Millisecond, 250 * time.Millisecond, 400 * time.Millisecond, 700 * time.Millisecond} {
		t.Run(every.String(), func(t *testing.T) {
			p := startPastTable(t)
			p.rewind(false)
			p.input(key("esc"))
			for range 6 {
				p.now = p.now.Add(every - 100*time.Millisecond)
				p.input(key("esc"))
			}
			if len(p.got) != 0 {
				t.Errorf("programs were given %v", p.got)
			}
			p.settled()
			if p.input(key("esc")); len(p.got) != 1 {
				t.Errorf("after a pause: %v", p.got)
			}
		})
	}
}

// Letters typed at a past screen, as when the user thinks they're at the prompt, may
// step or select, and never leave it for the program to have the rest.
func TestTypingAtAPastScreenReachesNoProgram(t *testing.T) {
	for _, reading := range []bool{false, true} {
		for _, text := range []string{"make quiche", "very good pie", "yes please", "quit"} {
			t.Run(fmt.Sprintf("%s, from the cursor %v", text, reading), func(t *testing.T) {
				p := startPastTable(t)
				p.rewind(reading)
				for _, c := range text {
					k := string(c)
					if k == " " {
						k = "space"
					}
					p.input(key(k))
				}
				p.input(key("enter"))
				p.settled()
				if len(p.got) != 0 {
					t.Errorf("programs were given %v", p.got)
				}
			})
		}
	}
}

// A program is given input by toProgram and nothing else, so that what's for a
// past screen can't find another way. To send some, call it.
func TestOnlyToProgramGivesAProgramInput(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 50 {
		t.Fatal(len(files), err)
	}
	makes := regexp.MustCompile(`Type:\s*protocol\.Type(Key|Paste|Wheel|Mouse)\b|\.Type = protocol\.Type(Key|Paste|Wheel|Mouse)\b`)
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !makes.MatchString(line) {
				continue
			}
			if n++; !strings.Contains(line, "m.toProgram(") {
				t.Errorf("%s:%d makes input for a program and doesn't give it to toProgram: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	if n < 9 {
		t.Errorf("it found %d of them", n)
	}
}
