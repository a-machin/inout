package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pastInputs is every kind of input, each as it comes to the window. at is a
// cell on the program's screen.
func pastInputs(x, y int) map[string][]tea.Msg {
	in := map[string][]tea.Msg{
		"a paste":       {tea.PasteMsg{Content: "rm -r recipes"}},
		"a click":       {tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}},
		"a right click": {tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseRight}},
		"a drag":        {tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x + 4, Y: y, Button: tea.MouseLeft}},
		"wheel up":      {tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp}},
		"wheel down":    {tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}},
	}
	for _, k := range []string{"left", "right", "up", "down", "pgup", "pgdown", "home", "end", "enter", "esc", "q", "y", "v", "h", "x", "space", "tab", "backspace", "ctrl+c", "ctrl+d"} {
		in[k] = []tea.Msg{key(k)}
	}
	return in
}

// pastTable is a session eleven screens on whose program wants all there is of
// the mouse, on a clock the test moves.
type pastTable struct {
	*rewinder
	got []string // what programs were given
}

func startPastTable(t *testing.T) *pastTable {
	p := &pastTable{rewinder: eleven(t)}
	p.m.now = func() time.Time { return p.now }
	p.screens()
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

// settled is all that can still send what was held: Ash pausing, the server
// back, its tabs and screens.
func (p *pastTable) settled() {
	for range 2 {
		p.now = p.now.Add(2 * time.Second)
		p.update(stopOverMsg{})
		p.take()
		if p.m.link != linkUp {
			p.update(reconnectedMsg{srv: p.srv})
			p.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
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
	x, y := func() (int, int) { p := startPastTable(t); a := p.m.progArea(); return a.X + 3, a.Y + 3 }()
	for name, msgs := range pastInputs(x, y) {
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
		"the server back, with its tabs": {both, []func(*pastTable){away, back, tabs(threeTabs)}},
		"nothing kept":                   {stepping, []func(*pastTable){answer(protocol.TypeRewind)}},
		"refused":                        {stepping, []func(*pastTable){answer(protocol.TypeError)}},
		"the tab closed":                 {both, []func(*pastTable){tabs(threeTabs[1:])}},
		"moved to another tab": {both, []func(*pastTable){func(p *pastTable) {
			p.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 40, Full: true, WantsWheel: true, WantsMouse: true, Lines: map[int]string{0: "b"}, Cursor: &protocol.Cursor{}})
		}}},
	} {
		for _, reading := range end.reading {
			for in := range pastInputs(0, 0) {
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
					a := p.m.progArea()
					// Once with a past screen up, as it may be what leaves it.
					p.input(pastInputs(a.X+3, a.Y+3)[in]...)
					if !up {
						p.input(pastInputs(a.X+3, a.Y+3)[in]...)
						p.input(pastInputs(a.X+3, a.Y+3)[in]...)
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

func TestNoInputAfterRewindDidNotStartReachesAProgram(t *testing.T) {
	for name, do := range map[string]func(*pastTable){
		"no screen yet":          func(p *pastTable) { delete(p.m.screens, "a") },
		"the server away":        func(p *pastTable) { p.m.link = linkReconnecting },
		"another tab on its way": func(p *pastTable) { p.m.do(keys.NewTab) },
		"a float on its way":     func(p *pastTable) { p.m.do(keys.Float) },
	} {
		for in := range pastInputs(0, 0) {
			t.Run(name+"/"+in, func(t *testing.T) {
				p := startPastTable(t)
				do(p)
				p.take()
				p.input(key("ctrl+b"), key("]"))
				if p.m.copy != nil {
					t.Fatal("it started")
				}
				a := p.m.progArea()
				for range 3 {
					p.input(pastInputs(a.X+3, a.Y+3)[in]...)
				}
				p.settled()
				if len(p.got) != 0 {
					t.Errorf("programs were given %v", p.got)
				}
			})
		}
	}
}

// What Ash leaves with, held down or running on. Anything else after it is
// theirs for the program.
func TestWhatLeavesAPastScreenDoesNotRunOn(t *testing.T) {
	for _, reading := range []bool{false, true} {
		for _, leave := range [][]string{{"esc"}, {"q"}, {"v", "enter"}, {"v", "y"}} {
			last := leave[len(leave)-1]
			t.Run(map[bool]string{true: "from the cursor, "}[reading]+last, func(t *testing.T) {
				p := startPastTable(t)
				if len(leave) > 1 != reading && last != "q" && last != "esc" {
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
