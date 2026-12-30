package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
)

// timedRun is a pacedRun with a log on its clock, and a terminal that takes
// writing to give it a drawing.
type timedRun struct {
	*pacedRun
	log *perflog.Log
	dir string
}

func timedWindowRun(t *testing.T, cost time.Duration) *timedRun {
	r := &timedRun{pacedRun: pacedWindowRun(t, cost), dir: t.TempDir()}
	r.log = perflog.New(perflog.Options{Dir: r.dir, Who: perflog.Window, Now: func() time.Time { return r.at }})
	t.Cleanup(perflog.Use(r.log))
	return r
}

// written is Bubble Tea giving the terminal the last drawing, which it takes
// d to take.
func (r *timedRun) written(d time.Duration) {
	from := r.at
	r.at = r.at.Add(d)
	r.p.timing.wrote(100, from)
}

// slow is what the log has as slow, of the sorts Ash feels and busy.
func (r *timedRun) slow() []perflog.Entry {
	r.t.Helper()
	r.log.Flush()
	list, err := perflog.Load(r.dir, time.Time{}, r.at.Add(time.Hour))
	if err != nil {
		r.t.Fatal(err)
	}
	felt := []string{"key", "click", "wheel", "paste", "switch", "several", "busy"}
	return slices.DeleteFunc(list, func(e perflog.Entry) bool { return e.Kind != perflog.KindSlow || !slices.Contains(felt, e.What) })
}

func TestASlowKeySaysWhichPartWasSlow(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	r.send(key("a"))
	r.at = r.at.Add(120 * time.Millisecond)
	r.rows(r.open(), "a")
	r.at = r.at.Add(8 * time.Millisecond)
	r.written(3 * time.Millisecond)
	list := r.slow()
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	// The drawing put off for the answer was due after 16 ms, and is made
	// with it.
	if e := list[0]; e.What != "key" || e.Ms != 136 || e.Handle != 0 || e.Answer != 120 || e.Hold != 0 || e.Draw != 5 || e.Write != 11 {
		t.Errorf("%+v", e)
	}
}

func TestAQuickKeyIsntSlow(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	for range 10 {
		r.send(key("a"))
		r.at = r.at.Add(10 * time.Millisecond)
		r.rows(r.open(), "a")
		r.written(time.Millisecond)
		r.wait(time.Second)
	}
	if list := r.slow(); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

// Keys typed into a tab that is behind are answered in order, so the first
// rows are the answer to the first of them and not to the latest.
func TestTypingIntoATabThatIsBehind(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	for range 4 {
		r.send(key("a"))
		r.wait(90 * time.Millisecond)
	}
	r.rows(r.open(), "a")
	r.written(time.Millisecond)
	list := r.slow()
	if len(list) != 1 || list[0].What != "several" || list[0].More != 3 || list[0].Answer < 350 {
		t.Errorf("%+v", list)
	}
}

// The tab under a float was on screen all along, so nothing comes for it.
func TestClosingAFloatIsntASlowSwitch(t *testing.T) {
	had := []protocol.ShownTab{{Tab: "a", Cols: 80, Rows: 20}, {Tab: "b", Cols: 40, Rows: 10}}
	for _, c := range []struct {
		tab  string
		now  protocol.ShownTab
		want bool
	}{{"a", had[0], true}, {"a", protocol.ShownTab{Tab: "a", Cols: 90, Rows: 20}, false}, {"c", protocol.ShownTab{Tab: "c", Cols: 80, Rows: 20}, false}} {
		if got := stillThere(c.tab, had, []protocol.ShownTab{c.now}); got != c.want {
			t.Errorf("%s at %d: %v", c.tab, c.now.Cols, got)
		}
	}
}

// The next key can come while the terminal is still taking the drawing.
func TestATerminalSlowToTakeADrawing(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	r.send(key("a"))
	r.rows(r.open(), "a")
	from := r.p.timing.write()
	r.at = r.at.Add(150 * time.Millisecond)
	r.send(protocolNews(r))
	r.at = r.at.Add(150 * time.Millisecond)
	r.p.timing.wrote(100, from)
	if list := r.slow(); len(list) != 1 || list[0].What != "key" || list[0].Write < 290 {
		t.Errorf("%+v", list)
	}
}

// A drawing put off leaves the window free until it's made.
func TestWaitingToDrawIsntBusy(t *testing.T) {
	r := timedWindowRun(t, 60*time.Millisecond)
	for range 20 {
		r.send(protocolNews(r))
		r.wait(300 * time.Millisecond)
	}
	if list := r.slow(); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

func TestASwitchIsOnScreenOnceItsTabIs(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	was := r.open()
	r.send(key("ctrl+shift+n"))
	if r.open() == was {
		t.Fatal("no switch")
	}
	r.written(time.Millisecond) // the new tab, with nothing in it yet
	r.at = r.at.Add(200 * time.Millisecond)
	r.rows(r.open(), "here")
	r.written(time.Millisecond)
	if list := r.slow(); len(list) != 1 || list[0].What != "switch" || list[0].Answer < 200 || list[0].Unanswered {
		t.Errorf("%+v", list)
	}
}

func TestASwitchNobodyWaitsForIsStillSlow(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	r.send(key("ctrl+shift+n"))
	r.written(time.Millisecond)
	r.wait(3 * time.Second)
	r.send(key("ctrl+shift+n"))
	if list := r.slow(); len(list) != 1 || list[0].What != "switch" || !list[0].Unanswered {
		t.Errorf("%+v", list)
	}
}

// A program needn't answer a key, and a drawing that looks the same isn't
// written, so neither has been slow however long it is until the next.
func TestWhatHasNoAnswerIsntSlow(t *testing.T) {
	r := timedWindowRun(t, 5*time.Millisecond)
	r.send(key("a"))
	r.wait(5 * time.Second)
	r.send(key("b"))
	r.wait(5 * time.Second)
	r.send(tea.WindowSizeMsg{Width: r.p.window.model().w, Height: r.p.window.model().h})
	r.send(key("ctrl+b")) // the prefix, which is the window's own
	r.wait(5 * time.Second)
	r.send(key("esc"))
	r.wait(5 * time.Second)
	r.send(protocolNews(r))
	if list := r.slow(); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

// What a program draws of its own minutes after a key it ignored isn't that
// key's answer. A machine too busy to answer for a few seconds still is slow.
func TestAKeyAProgramIgnoredIsntSlow(t *testing.T) {
	for after, want := range map[time.Duration]int{8 * time.Second: 1, 12 * time.Minute: 0} {
		r := timedWindowRun(t, 5*time.Millisecond)
		r.send(key("a"))
		r.wait(after)
		r.rows(r.open(), "a")
		r.written(time.Millisecond)
		r.wait(time.Second)
		if list := r.slow(); len(list) != want {
			t.Errorf("after %s: %+v", after, list)
		}
	}
}

func protocolNews(r *timedRun) tea.Msg {
	return serverMsg{gen: r.p.window.model().gen, msg: protocol.Message{Type: protocol.TypeInfo, Text: "news"}}
}

// A key pressed while the window does one thing after another waits for all
// of them, which its own time doesn't show.
func TestAStretchWithNoBreakIsBusy(t *testing.T) {
	r := timedWindowRun(t, 60*time.Millisecond)
	for range 6 {
		r.send(tea.WindowSizeMsg{Width: 200, Height: 50})
	}
	r.at = r.at.Add(time.Minute)
	r.send(protocolNews(r))
	list := r.slow()
	if len(list) != 1 || list[0].What != "busy" || list[0].Ms != 360 || r.at.Sub(list[0].At) < 50*time.Second {
		t.Errorf("%+v", list)
	}
}

// Bubble Tea reads the terminal's size and whether it is one from the file.
func TestTheTimedTerminalIsStillTheFile(t *testing.T) {
	r := timedWindowRun(t, time.Millisecond)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	out := r.p.Terminal(write)
	if n, err := out.Write([]byte("hello")); n != 5 || err != nil || out.Fd() != write.Fd() {
		t.Errorf("%d, %v", n, err)
	}
	got := make([]byte, 5)
	if read.Read(got); string(got) != "hello" {
		t.Errorf("%q", got)
	}
}

func TestTimingAMessageCostsNoMemory(t *testing.T) {
	r := timedWindowRun(t, time.Millisecond)
	m, msg := r.p.window.model(), tea.Msg(protocolNews(r))
	perflog.Sent("terminal", 1)
	n := testing.AllocsPerRun(1000, func() {
		r.p.timing.updated(m, msg, r.p.timing.begin(), "", nil, false)
		r.p.timing.drew(r.p.timing.drawing())
		r.p.timing.wrote(100, r.at)
	})
	if n != 0 {
		t.Errorf("%v allocations a message", n)
	}
}

// Everything the window times is written, with a marked word typed, pasted,
// shown and said, and the word isn't in the log.
func TestTheWindowsLogNeverHasWhatWasSaid(t *testing.T) {
	const word = "xyzzyplugh"
	r := timedWindowRun(t, 5*time.Millisecond)
	r.log = perflog.New(perflog.Options{Dir: r.dir, Who: perflog.Window, All: true, Now: func() time.Time { return r.at }})
	t.Cleanup(perflog.Use(r.log))
	m := r.p.window.model()
	for _, c := range word {
		r.send(key(string(c)))
		r.rows(r.open(), word+string(c))
		r.written(time.Millisecond)
	}
	r.send(tea.PasteMsg{Content: word})
	r.rows(r.open(), word)
	r.written(time.Millisecond)
	tabs := slices.Clone(m.allTabs)
	for i := range tabs {
		tabs[i].Name, tabs[i].Cwd, tabs[i].Look = word, "/"+word, word
	}
	r.send(serverMsg{gen: m.gen, came: r.at, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: m.projects, Project: "p3"}})
	r.send(serverMsg{gen: m.gen, came: r.at, msg: protocol.Message{Type: protocol.TypeToast, Name: word, Text: word}})
	r.written(time.Millisecond)
	r.log.Flush()
	files, _ := filepath.Glob(filepath.Join(r.dir, "*"))
	all := ""
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all += string(b)
	}
	for _, want := range []string{`"key"`, `"paste"`, `"draw"`, `"waited"`, `"app.serverMsg"`, `"tea.PasteMsg"`} {
		if !strings.Contains(all, want) {
			t.Errorf("nothing timed for %s", want)
		}
	}
	if strings.Contains(all, word) {
		t.Error("it has the word")
	}
}

// What the log adds to one key: taken, answered, drawn and written, with the
// real clock and this process's real processor time.
// InOut has opened once the terminal has taken the window, not when the
// loading screen is up or the window is worked out.
func TestOpeningEndsWithTheWindowOnScreen(t *testing.T) {
	dir := t.TempDir()
	l := perflog.New(perflog.Options{Dir: dir, Who: perflog.Window})
	t.Cleanup(perflog.Use(l))
	opened := func() []perflog.Entry {
		l.Flush()
		list, err := perflog.Load(dir, time.Time{}, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(list, func(e perflog.Entry) bool { return e.What != "open" })
	}
	var none timing
	none.step("Starting InOut") // as in the tests, with nothing timing it
	none.shows(showsWindow)
	none.wrote(1, none.write())

	o := &timing{opening: perflog.Open(time.Now().Add(-5 * time.Second))}
	o.step("Starting InOut")
	o.wrote(10, o.write()) // what sets the terminal up
	o.shows(showsLoading)
	o.wrote(10, o.write())
	time.Sleep(10 * time.Millisecond)
	from := o.write() // begun before the window was drawn
	o.shows(showsWindow)
	o.wrote(10, from)
	if list := opened(); len(list) != 0 {
		t.Fatalf("it has opened with only the loading screen up: %+v", list)
	}
	o.wrote(10, o.write())
	o.shows(showsWindow)
	o.wrote(10, o.write())
	list := opened()
	if len(list) != 1 || list[0].Unanswered || list[0].Ms < 5000 || list[0].Blank < 5000 || list[0].Blank > list[0].Ms-9 || o.opening != nil {
		t.Errorf("%+v", list)
	}
}

func BenchmarkTimingAKeyToTheScreen(b *testing.B) {
	b.Cleanup(perflog.Use(perflog.New(perflog.Options{Dir: b.TempDir(), Who: perflog.Window})))
	m, t := busyWindow(b, 0), &timing{}
	open := m.termID()
	m.inputTab = open
	press := tea.Msg(key("a"))
	rows := tea.Msg(serverMsg{gen: m.gen, came: time.Now(), msg: protocol.Message{Type: protocol.TypeScreen, Tab: open}})
	b.ReportAllocs()
	for b.Loop() {
		t.updated(m, press, t.begin(), open, m.sentShown, true)
		t.updated(m, rows, t.begin(), open, m.sentShown, false)
		t.drew(t.drawing())
		t.wrote(100, t.write())
	}
}

// And to one message that is only drawn, such as a session printing.
func BenchmarkTimingADrawing(b *testing.B) {
	b.Cleanup(perflog.Use(perflog.New(perflog.Options{Dir: b.TempDir(), Who: perflog.Window})))
	m, t := busyWindow(b, 0), &timing{}
	msg := tea.Msg(serverMsg{gen: m.gen, came: time.Now(), msg: protocol.Message{Type: protocol.TypeInfo, Text: "news"}})
	b.ReportAllocs()
	for b.Loop() {
		t.updated(m, msg, t.begin(), "", nil, false)
		t.drew(t.drawing())
		t.wrote(100, t.write())
	}
}
