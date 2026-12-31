package decisions

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

var offNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func offWaiting(id, session string, age time.Duration) store.Located {
	return store.Located{Repo: "inout-1a2b3c4d", Decision: &store.Decision{ID: id, Number: int(id[1] - '0'), Session: session, State: "open", Section: "needs-you", Title: id,
		CreatedAt: offNow.Add(-age).Format(time.RFC3339)}}
}

// askWith has the book ask InOut once, answered with ps or err, and says
// whether that changed what is archived.
func askWith(t *testing.T, b *sessionBook, ps []inoutProject, err error) bool {
	t.Helper()
	var changed atomic.Bool
	b.ask = func(socket, caller string) ([]inoutProject, error) { return ps, err }
	b.Socket("/s")
	b.Stale()
	b.Ask("t1", offNow, func() { changed.Store(true) })
	for range 500 {
		b.mu.Lock()
		asking := b.asking
		b.mu.Unlock()
		if !asking {
			time.Sleep(5 * time.Millisecond)
			return changed.Load()
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("InOut was never asked")
	return false
}

func TestAnArchivedProjectsDecisionsDontCount(t *testing.T) {
	dir := t.TempDir()
	b := newSessionBook(dir)
	b.began = time.Time{}
	open := map[string]tabRecord{"t1": {ID: "t1", Session: "A", ProjectID: "p1"}, "t2": {ID: "t2", Session: "B", ProjectID: "p2"}, "t3": {ID: "t3", Session: "C"}}
	b.See(open, offNow)
	every := []store.Located{offWaiting("d1", "A", time.Hour), offWaiting("d2", "B", time.Hour), offWaiting("d3", "C", time.Hour)}
	eq(t, "none archived", b.Off(every, open, offNow), map[string]string{})
	if !askWith(t, b, []inoutProject{{ID: "p1", Archived: true}, {ID: "p2"}}, nil) {
		t.Error("archiving one changed nothing")
	}
	// InOut archives a quiet project by itself, and leaves its tabs open.
	eq(t, "with its tab open", b.Off(every, open, offNow), map[string]string{})
	want := map[string]string{"A": offArchived}
	b.Closed(open["t1"], offNow)
	delete(open, "t1")
	eq(t, "with its tab closed", b.Off(every, open, offNow), want)
	eq(t, "after serve starts again", newSessionBook(dir).Off(every, open, offNow), want)
	if askWith(t, b, nil, errors.New("InOut didn't answer")) {
		t.Error("no answer changed something")
	}
	eq(t, "with no answer", b.Off(every, open, offNow), want)
	if !askWith(t, b, []inoutProject{{ID: "p1"}, {ID: "p2"}}, nil) {
		t.Error("unarchiving it changed nothing")
	}
	eq(t, "unarchived", b.Off(every, open, offNow), map[string]string{})
}

// Brought back after its tabs have been gone for days, it counts for a day.
func TestAProjectBroughtBackLateCounts(t *testing.T) {
	b := newSessionBook(t.TempDir())
	b.Closed(tabRecord{ID: "t1", Session: "A", ProjectID: "p1"}, offNow.Add(-72*time.Hour))
	askWith(t, b, []inoutProject{{ID: "p1", Archived: true}}, nil)
	every := []store.Located{offWaiting("d1", "A", 96*time.Hour)}
	eq(t, "archived", b.Off(every, nil, offNow), map[string]string{"A": offArchived})
	askWith(t, b, []inoutProject{{ID: "p1"}}, nil)
	eq(t, "brought back", b.Off(every, nil, offNow), map[string]string{})
	eq(t, "a day later", b.Off(every, nil, offNow.Add(24*time.Hour)), map[string]string{"A": offEnded})
}

// After a weekend off, InOut opens its tabs one by one: one not back yet hasn't
// ended. One closed before then has.
func TestATabStillComingBackHasntEnded(t *testing.T) {
	dir := t.TempDir()
	old := newSessionBook(dir)
	old.See(map[string]tabRecord{"t1": {ID: "t1", Session: "A"}, "t2": {ID: "t2", Session: "B"}}, offNow)
	old.Closed(tabRecord{ID: "t2", Session: "B"}, offNow)
	old.Close(offNow)
	b := newSessionBook(dir)
	monday := offNow.Add(60 * time.Hour)
	b.began = monday
	every := []store.Located{offWaiting("d1", "A", time.Hour), offWaiting("d2", "B", time.Hour)}
	eq(t, "at once", b.Off(every, nil, monday.Add(time.Minute)), map[string]string{"B": offEnded})
	eq(t, "never came back", b.Off(every, nil, monday.Add(restoreWait)), map[string]string{"A": offEnded, "B": offEnded})
}

// A Claude in a float isn't in InOut's tab records, but its calls are heard.
func TestASessionHeardFromHasntEnded(t *testing.T) {
	b := newSessionBook(t.TempDir())
	every := []store.Located{offWaiting("d1", "A", 72*time.Hour)}
	b.Heard("A", offNow.Add(-time.Hour))
	eq(t, "heard an hour ago", b.Off(every, nil, offNow), map[string]string{})
}

func TestAnEndedSessionsDecisionsDontCount(t *testing.T) {
	b := newSessionBook(t.TempDir())
	b.began = time.Time{}
	tabs := map[string]tabRecord{"t1": {ID: "t1", Session: "A"}}
	every := []store.Located{offWaiting("d1", "A", 72*time.Hour), offWaiting("d2", "B", 72*time.Hour), offWaiting("d3", "C", time.Hour), offWaiting("d4", "", 72*time.Hour)}
	b.See(tabs, offNow)
	// B was never seen and is old, C was never seen and is new.
	eq(t, "A open", b.Off(every, tabs, offNow), map[string]string{"B": offEnded})
	none := map[string]tabRecord{}
	eq(t, "A just closed", b.Off(every, none, offNow.Add(22*time.Hour)), map[string]string{"B": offEnded})
	eq(t, "a day later", b.Off(every, none, offNow.Add(24*time.Hour)), map[string]string{"A": offEnded, "B": offEnded, "C": offEnded})
	eq(t, "A opened again", b.Off(every[:1], tabs, offNow.Add(48*time.Hour)), map[string]string{})
}

func TestInOutIsAskedAtMostEveryTenSeconds(t *testing.T) {
	b := newSessionBook(t.TempDir())
	n := make(chan string, 10)
	b.ask = func(socket, caller string) ([]inoutProject, error) { n <- socket + " " + caller; return nil, nil }
	ask := func(after time.Duration) {
		b.Ask("t1", offNow.Add(after), func() {})
		time.Sleep(20 * time.Millisecond)
	}
	ask(0)
	eq(t, "with no socket", len(n), 0)
	b.Socket("/s")
	ask(0)
	ask(9 * time.Second)
	eq(t, "asked", len(n), 1)
	eq(t, "how", <-n, "/s t1")
	ask(10 * time.Second)
	eq(t, "ten seconds on", len(n), 1)
	b.Stale()
	ask(11 * time.Second)
	eq(t, "after a tab changed", len(n), 2)
}

// The counts leave them out, and Waiting has them in groups of their own.
func TestWhatIsOffIsLeftOutOfEveryCount(t *testing.T) {
	ready := offWaiting("d5", "B", time.Hour)
	ready.Decision.State, ready.Decision.Answer = "ready", &store.Answer{Text: "x"}
	w := world{root: "/r", now: offNow, off: map[string]string{"B": offEnded, "C": offArchived},
		tabs:  map[string]tabRecord{"t1": {ID: "t1", Number: 1, Session: "A", ProjectID: "p1"}},
		every: []store.Located{offWaiting("d1", "A", time.Hour), offWaiting("d2", "B", time.Hour), offWaiting("d3", "C", time.Hour), ready},
		step:  func(string, string) int { return 2 }, title: func(string, string) string { return "" }}
	eq(t, "top bar", waitingForUser(w), 1)
	eq(t, "older", everyOlder(w), 0)
	var listed []string
	for _, p := range everyFor(w) {
		for _, tab := range p.Tabs {
			for _, d := range tab.Decisions {
				listed = append(listed, d.ID)
			}
		}
	}
	eq(t, "every session", listed, []string{"d1"})
	type row struct{ off, id string }
	var rows []row
	o := overlayFor(w, "t1", nil)
	for _, g := range o.Groups {
		for _, d := range g.Decisions {
			rows = append(rows, row{g.Off, d.ID})
		}
	}
	eq(t, "waiting", rows, []row{{"", "d1"}, {"", "d5"}, {offArchived, "d3"}, {offEnded, "d2"}})
	eq(t, "the project's count", o.Groups[0].Project.Waiting, 1)
}

// The top bar, by whether the project is archived and its tab closed.
func TestAroundLeavesOutAnArchivedProject(t *testing.T) {
	host := &fakeHost{tabs: []tabRecord{{ID: "t1", Number: 1, Order: 1, Session: "A", ProjectID: "p1"}}}
	d := offWaiting("d1", "A", 0)
	d.Decision.Waiting, d.Decision.CreatedAt = "blocked", time.Now().Format(time.RFC3339)
	a := newAround(host, t.TempDir(), func() ([]store.Located, int, error) { return []store.Located{d}, 0, nil }, func() time.Time { return time.Time{} }, &fakeClock{})
	a.book = newSessionBook(t.TempDir())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	last := func() map[string]any {
		host.mu.Lock()
		defer host.mu.Unlock()
		out := map[string]any{}
		for _, c := range host.calls {
			switch c.Method {
			case "tab/attention":
				out["attention"] = c.Params["text"]
			case "tab/decorate":
				out[c.Params["slot"].(string)] = c.Params["text"]
			}
		}
		return out
	}
	before := last()
	if before["attention"] == "" || before["tab.badge"] == "" {
		t.Fatalf("not counted to begin with: %v", before)
	}
	askWith(t, a.book, []inoutProject{{ID: "p1", Archived: true}}, nil)
	a.Refresh()
	if got := last(); !reflect.DeepEqual(got, before) {
		t.Errorf("archived with its tab open: %v, want %v", got, before)
	}
	a.TabClosed("t1")
	if !a.offChanged() {
		t.Error("the poll wouldn't see it")
	}
	a.Refresh()
	if got := last(); got["topbar"] == before["topbar"] {
		t.Errorf("archived: %v", got)
	}
	askWith(t, a.book, []inoutProject{{ID: "p1"}}, nil)
	if !a.offChanged() {
		t.Error("the poll wouldn't see it come back")
	}
	a.Refresh()
	if got := last(); got["topbar"] != before["topbar"] {
		t.Errorf("brought back: %v, want %v", got, before)
	}
}

// Before InOut has said which tabs there are, no session has ended.
func TestNothingIsOffBeforeTheTabsAreKnown(t *testing.T) {
	d := offWaiting("d1", "A", 72*time.Hour)
	a := newAround(&fakeHost{noList: true}, t.TempDir(), func() ([]store.Located, int, error) { return nil, 0, nil }, func() time.Time { return time.Time{} }, &fakeClock{})
	a.book = newSessionBook(t.TempDir())
	a.Start()
	if off := a.Off([]store.Located{d}); len(off) != 0 {
		t.Errorf("%v", off)
	}
}

func TestAPaneTellsServeInOutsSocket(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", nil))
	p := r.connectAs(pane.Hello{Mode: "tab", Socket: "/none"})
	p.until("the list", func(s pane.Snapshot) bool { return s.Overlay != nil && s.Overlay.Waiting == 1 })
}
