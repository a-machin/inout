package app

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/side/draw"
)

// formatter stands in for the formatting of long texts: each waits for the
// test to let it go on. msgs is what the window's commands gave.
type formatter struct {
	h       *harness
	started chan string // the title of each text as it starts
	goOn    chan struct{}
	running atomic.Int32
	msgs    chan tea.Msg
}

func formatHarness(t *testing.T) *formatter {
	t.Helper()
	f := &formatter{h: sideHarness(t), started: make(chan string, 10), goOn: make(chan struct{}), msgs: make(chan tea.Msg, 100)}
	t.Cleanup(func() { close(f.goOn) })
	f.h.m.formatView = func(_ context.Context, v side.View, s draw.Styles) (*draw.Doc, error) {
		if f.running.Add(1) > 1 {
			t.Errorf("%q is being formatted with another", v.Title)
		}
		defer f.running.Add(-1)
		f.started <- v.Title
		<-f.goOn
		return draw.Parse(context.Background(), v, s)
	}
	return f
}

// do is an update, with the commands that come of it run as Bubble Tea does.
func (f *formatter) do(msg tea.Msg) {
	f.h.t.Helper()
	f.run(f.h.update(msg))
}

func (f *formatter) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				f.run(c)
			}
		default:
			f.msgs <- msg
		}
	}()
}

// opens is an agent opening a view on tab a.
func (f *formatter) opens(title, text string, rev int64) {
	f.h.t.Helper()
	f.h.sideNames(map[string]protocol.SideInfo{"a": {Title: title, Rev: rev}})
	f.do(serverMsg{gen: f.h.m.gen, msg: protocol.Message{Type: protocol.TypeSide, Tab: "a",
		Side: &side.View{Title: title, Text: text, Format: side.Markdown, Rev: rev, At: sideAt}}})
}

func (f *formatter) starts(title string) {
	f.h.t.Helper()
	select {
	case got := <-f.started:
		if got != title {
			f.h.t.Fatalf("%q started, want %q", got, title)
		}
	case <-time.After(20 * time.Second):
		f.h.t.Fatalf("%q never started", title)
	}
}

// finishes lets the text being formatted finish, and gives the window what
// came of it.
func (f *formatter) finishes() {
	f.h.t.Helper()
	f.goOn <- struct{}{}
	for {
		select {
		case msg := <-f.msgs:
			if _, ok := msg.(sideFormatted); ok {
				f.do(msg)
				return
			}
		case <-time.After(20 * time.Second):
			f.h.t.Fatal("formatting gave nothing")
		}
	}
}

// timeUp is the text being formatted having had its time.
func (f *formatter) timeUp() {
	f.h.t.Helper()
	if f.h.m.sideFormat == nil {
		f.h.t.Fatal("nothing is being formatted")
	}
	f.do(sideTimeUp{f.h.m.sideFormat})
}

// longText is more than the window formats as it draws, its first heading
// saying name.
func longText(name string) string {
	var b strings.Builder
	b.WriteString("## " + name + "\n\n")
	for i := 0; b.Len() < 2*sideSync; i++ {
		b.WriteString("### Part " + string(rune('A'+i%26)) + "\n\nSome **words** about it\nthat are in short lines\nas they were sent,\nand fewer once formatted.\n\n")
	}
	return b.String() + "```\n" + strings.Repeat("0123456789", 20) + "\n```\n"
}

// The window goes on while a text is being formatted: A types in the session,
// and reads the text as it was sent.
func TestSideTypingWhileFormatting(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	f.opens("Plan", longText("The plan"), 1)
	f.starts("Plan")
	h.wantSide("while it's formatted", "## The plan", true, true)
	h.srv.take()
	h.press("a", "b")
	if got := typedTo(h.srv.take(), "a"); got != "ab" {
		t.Fatalf("the session got %q, want ab", got)
	}
	h.press("ctrl+b", "v", "j", "j")
	h.plain()
	if got := h.m.sides["a"].top; got != 2 {
		t.Errorf("the plain text is at line %d, want 2", got)
	}
	h.press("g", "g", "esc")
	f.finishes()
	h.wantSide("formatted", "The plan", true, true)
	h.wantSide("formatted", "## The plan", false, true)
}

// A short text is formatted from the first, and a text that isn't markdown has
// nothing to format.
func TestSideShortTextIsNeverPlain(t *testing.T) {
	f := formatHarness(t)
	f.opens("Plan", "## The plan", 1)
	f.h.wantSide("short", "## The plan", false, true)
	f.do(serverMsg{gen: f.h.m.gen, msg: protocol.Message{Type: protocol.TypeSide, Tab: "a",
		Side: &side.View{Title: "Log", Text: strings.Repeat("a line\n", 10000), Format: side.Text, Rev: 1, At: sideAt}}})
	if f.h.m.sideFormat != nil {
		t.Error("a short text or a plain one is formatted beside the window")
	}
}

// The slowest markdown found, at the most the window formats as it draws.
// Each takes under 50 ms there; the limit is for -race and a busy machine.
func TestSideShortTextIsQuick(t *testing.T) {
	for _, p := range [][2]string{{"1. ", "\n"}, {"1. ", "\n\n"}, {"- ", "a"}, {"\\``\n", ""}, {"``\n\\", ""}, {"\n_<?", ""}, {"[a](b", ""}, {"[](", ""}, {"|a", "\n|-|-"}} {
		text := strings.Repeat(p[0], sideSync/len(p[0]))
		if p[1] != "" {
			text = strings.Repeat(p[0], sideSync/2/len(p[0])) + strings.Repeat(p[1], sideSync/2/len(p[1]))
		}
		start := time.Now()
		doc, err := draw.Parse(context.Background(), side.View{Text: text, Format: side.Markdown}, draw.Styles{})
		if err != nil {
			t.Fatal(err)
		}
		doc.Lay(45)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%q then %q took %v", p[0], p[1], d)
		}
	}
}

// After its time the text stays plain and says so, and what comes later is
// dropped.
func TestSideFormattingTooSlow(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	f.opens("Plan", longText("The plan"), 1)
	f.starts("Plan")
	h.wantSide("in its time", sideSlow, false, true)
	f.timeUp()
	h.wantSide("after its time", sideSlow, true, true)
	h.wantSide("after its time", "## The plan", true, true)
	f.finishes()
	h.wantSide("after a late result", sideSlow, true, true)
	h.wantSide("after a late result", "## The plan", true, true)
	if h.m.sideFormat != nil {
		t.Error("it's being formatted again")
	}
	// The note has gone with the next one, which gets its own time.
	f.opens("Plan", longText("The new plan"), 2)
	f.starts("Plan")
	h.wantSide("the next", sideSlow, false, true)
	f.finishes()
	h.wantSide("the next", "## The new plan", false, true)
	h.wantSide("the next", "The new plan", true, true)
	// The time of one that was done in time does nothing.
	f.do(sideTimeUp{&sideFormat{of: h.m.sides["a"].shown}})
	h.wantSide("a time that's over", sideSlow, false, true)
}

// One text at a time: the next waits, plain, and starts when the one before
// has finished. What comes of one that has been replaced or closed is dropped.
func TestSideFormatsOneAtATime(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	f.opens("Plan", longText("The plan"), 1)
	f.starts("Plan")
	f.opens("Diagram", longText("The diagram"), 2)
	f.timeUp() // the first's, which isn't there to say so
	h.wantSide("waiting", "## The diagram", true, true)
	h.wantSide("waiting", sideSlow, false, true)
	if n := len(f.started); n != 0 {
		t.Fatal("the second started with the first not done")
	}
	f.finishes()
	h.wantSide("the first's result", "## The diagram", true, true)
	f.starts("Diagram")
	f.finishes()
	h.wantSide("its own result", "## The diagram", false, true)
	h.wantSide("its own result", "The diagram", true, true)

	f.opens("List", longText("The list"), 3)
	f.starts("List")
	h.sideCloses()
	f.finishes()
	if len(h.m.sides) != 0 || h.m.sideFormat != nil {
		t.Errorf("a closed view came back: %+v", h.m.sides)
	}
}

// A view on a session A has left isn't started on until they're back.
func TestSideFormatsTheOpenOne(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	h.sideNames(map[string]protocol.SideInfo{"b": {Title: "Plan", Rev: 1}})
	h.sideCame("b", "Plan", longText("The plan"), 1)
	if h.m.sideFormat != nil {
		t.Fatal("another session's view is being formatted")
	}
	h.press("ctrl+b")
	f.do(key("2"))
	f.do(nil)
	f.starts("Plan")
}

// A stays on what they were reading as the text is formatted, and as the agent
// refreshes it again and again.
func TestSidePlaceKeptAsItsFormatted(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	text := longText("The plan")
	at := strings.LastIndex(text[:len(text)/2], "### Part")
	text = text[:at] + "### Here\n\n" + text[at:]
	f.opens("Plan", text, 1)
	f.starts("Plan")
	h.plain()
	st := func() *sideState { return h.m.sides["a"] }
	line := func() int {
		h.plain()
		for i, l := range st().lay.Lines {
			if strings.Contains(ansi.Strip(l), "Here") {
				return i
			}
		}
		t.Fatal("no line has it")
		return 0
	}
	st().top = line()
	f.finishes()
	if got, want := st().top, line(); got != want {
		t.Fatalf("formatted, it's at line %d, want %d", got, want)
	}
	st().across = 12
	h.plain()
	// A refresh keeps what's drawn until the new text is ready, so nothing
	// moves, and A can scroll meanwhile.
	for rev := int64(2); rev < 6; rev++ {
		was := h.plain()
		f.opens("Plan", text+strings.Repeat("\nmore\n", int(rev)), rev)
		f.starts("Plan")
		if now := h.plain(); now != was {
			t.Fatalf("refresh %d changed the window before it was formatted", rev)
		}
		f.finishes()
		if got, want := st().top, line(); got != want || st().across != 12 {
			t.Fatalf("refresh %d, formatted: at line %d and %d across, want %d and 12", rev, got, st().across, want)
		}
	}
	// A new title starts at the top, as it does with a short text.
	f.opens("Diagram", text, 9)
	h.plain()
	if st().top != 0 || st().across != 0 {
		t.Errorf("a new title starts at %d, %d", st().top, st().across)
	}
}

// The same text sent again is at the same row after it, wherever A was.
func TestSideSameTextSameRow(t *testing.T) {
	f := formatHarness(t)
	h := f.h
	text := longText("The plan")
	f.opens("Plan", text, 1)
	f.starts("Plan")
	f.finishes()
	h.plain()
	rows := len(h.m.sides["a"].lay.Lines)
	_, shown := h.m.sideText()
	if rows < 2*shown {
		t.Fatalf("%d rows is too few to scroll through", rows)
	}
	for row := range rows - shown + 1 {
		h.m.sides["a"].top = row
		f.opens("Plan", text, int64(row)+2)
		f.starts("Plan")
		h.plain()
		f.finishes()
		h.plain()
		if got := h.m.sides["a"].top; got != row {
			t.Errorf("row %d went to %d", row, got)
		}
	}
}

// While a refresh is formatted the one before stays, and A scrolls it. When
// its time is up the new text shows, plain. Another title, a close or another
// session doesn't wait for it.
func TestSideRefreshKeepsTheOneBefore(t *testing.T) {
	drawn := func(t *testing.T) *formatter {
		f := formatHarness(t)
		f.opens("Plan", longText("The first"), 1)
		f.starts("Plan")
		f.finishes()
		f.opens("Plan", longText("The second"), 2)
		f.starts("Plan")
		f.h.wantSide("a refresh", "The first", true, true)
		f.h.wantSide("a refresh", "## ", false, true)
		return f
	}
	f := drawn(t)
	f.h.press("ctrl+b", "v", "j", "j")
	f.h.plain()
	if got := f.h.m.sides["a"].top; got != 2 {
		t.Errorf("scrolled to %d, want 2", got)
	}
	f.h.press("g", "g")
	// A third comes before the second is done: the first still shows, then the
	// third.
	f.opens("Plan", longText("The third"), 3)
	f.finishes()
	f.h.wantSide("the second's result", "The first", true, true)
	f.starts("Plan")
	f.timeUp()
	f.h.wantSide("its time up", sideSlow, true, true)
	f.h.wantSide("its time up", "## The third", true, true)

	f = drawn(t)
	f.opens("Diagram", longText("The diagram"), 3)
	f.h.wantSide("another title", "## The diagram", true, true)

	f = drawn(t)
	f.h.sideCloses()
	f.h.wantSide("closed", "The first", false, true)

	f = drawn(t)
	f.h.press("ctrl+b", "2")
	f.h.wantSide("another session", "The first", false, true)
	f.h.press("ctrl+b", "1")
	f.finishes()
	f.h.wantSide("back, and formatted", "The second", true, true)
}

// A text that stops the formatting some other way than by taking too long is
// shown plain and says so, and the log has why.
func TestSideCantBeFormatted(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	f := formatHarness(t)
	f.h.m.formatView = func(context.Context, side.View, draw.Styles) (*draw.Doc, error) {
		f.started <- "Plan"
		<-f.goOn
		return nil, errors.New("it panicked: index out of range")
	}
	f.opens("Plan", longText("The plan"), 1)
	f.starts("Plan")
	f.finishes()
	f.h.wantSide("broken", sideBroken, true, true)
	f.h.wantSide("broken", "## The plan", true, true)
	if f.h.m.sideFormat != nil || !strings.Contains(logged.String(), "app: couldn't format a side view: it panicked: index out of range") {
		t.Errorf("the log is %q", logged.String())
	}
}

// Formatting really is stopped at its time, and the next text gets its turn.
func TestSideSlowTextIsStopped(t *testing.T) {
	f := formatHarness(t)
	f.h.m.formatView = draw.Parse
	f.opens("Plan", "## The plan\n\n"+strings.Repeat("[a](b", 50000), 1)
	for end := time.After(30 * time.Second); f.h.m.sideFormat != nil; {
		select {
		case msg := <-f.msgs:
			f.do(msg)
		case <-end:
			t.Fatal("it's still being formatted")
		}
	}
	f.h.wantSide("stopped", sideSlow, true, true)
}
