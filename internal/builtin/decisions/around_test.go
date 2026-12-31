package decisions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/charmbracelet/x/ansi"
)

func TestBadge(t *testing.T) {
	for _, c := range []struct {
		waiting, held int
		text, style   string
	}{
		{3, 0, "◆ 3", "needs-you"},
		{3, 2, "◆ 3", "needs-you"},
		{0, 2, "↗", "muted"},
		{0, 0, "", ""},
	} {
		text, style := Badge(c.waiting, c.held)
		if text != c.text || style != c.style {
			t.Errorf("Badge(%d, %d) = %q, %q; want %q, %q", c.waiting, c.held, text, style, c.text, c.style)
		}
	}
}

func TestStrip(t *testing.T) {
	for _, c := range []struct {
		in   stripCounts
		want string
	}{
		{stripCounts{all: 4, here: 1}, "◆ 4 decisions (1 here) · ctrl+shift+d"},
		{stripCounts{all: 4, hard: 1}, "◆ 4 decisions (1 hard) · ctrl+shift+d"},
		{stripCounts{all: 4, here: 1, hard: 1}, "◆ 4 decisions (1 here) · ctrl+shift+d"},
		{stripCounts{all: 1}, "◆ 1 decision · ctrl+shift+d"},
		{stripCounts{ready: 1}, "◆ 1 not sent · ctrl+shift+d"},
		{stripCounts{all: 2, ready: 1}, "◆ 2 decisions · 1 unsent · ctrl+shift+d"},
		{stripCounts{all: 12, ready: 10}, "◆ 12 · 10 unsent · ctrl+shift+d"},
		{stripCounts{queued: 2}, "◆ 2 queued · ctrl+shift+d"},
		{stripCounts{}, ""},
	} {
		if got := Strip(c.in); got != c.want {
			t.Errorf("Strip(%+v) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestTopBar(t *testing.T) {
	for _, c := range []struct {
		waiting, calls int
		want           string
	}{
		{7, 3, "◆7 ◇3"},
		{7, 0, "◆7"},
		{0, 3, "◇3"},
		{0, 0, ""},
	} {
		if got := TopBar(c.waiting, c.calls); got != c.want {
			t.Errorf("TopBar(%d, %d) = %q; want %q", c.waiting, c.calls, got, c.want)
		}
	}
}

// fakeClock fires its timers when a test advances it.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*fakeTimer
}

type fakeTimer struct {
	d       time.Duration
	at      time.Duration
	f       func()
	stopped bool
}

func (t *fakeTimer) Stop() { t.stopped = true }

var fakeEpoch = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fakeEpoch.Add(c.now)
}

// fakeHoldClock is the fake clock as the holds see it.
type fakeHoldClock struct{ c *fakeClock }

func (h fakeHoldClock) Now() time.Time { return h.c.Now() }
func (h fakeHoldClock) AfterFunc(d time.Duration, f func()) deliver.Stopper {
	t := h.c.AfterFunc(d, f).(*fakeTimer)
	return fakeHoldStop{h.c, t}
}

type fakeHoldStop struct {
	c *fakeClock
	t *fakeTimer
}

func (f fakeHoldStop) Stop() bool {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	was := !f.t.stopped
	f.t.stopped = true
	return was
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{d: d, at: c.now + d, f: f}
	c.timers = append(c.timers, t)
	return t
}

// ticks is how many one-second timers are waiting (the strip countdown).
func (c *fakeClock) ticks() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped && t.d == time.Second {
			n++
		}
	}
	return n
}

// Advance moves time on, running each timer that falls due as it goes.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now + d
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var next *fakeTimer
		for _, t := range c.timers {
			if !t.stopped && t.at <= target && (next == nil || t.at < next.at) {
				next = t
			}
		}
		if next == nil {
			c.now = target
			c.mu.Unlock()
			return
		}
		next.stopped = true
		if next.at > c.now {
			c.now = next.at
		}
		c.mu.Unlock()
		next.f()
	}
}

// fakeHost records the calls the plugin makes. fail answers a method with
// an error.
type fakeHost struct {
	mu    sync.Mutex
	calls []fakeCall
	fail  func(method string, params map[string]any) error
	tabs  []tabRecord
	// noList is InOut not answering tabs/list.
	noList bool
}

type fakeCall struct {
	Method string
	Params map[string]any
}

func (h *fakeHost) Call(method string, params, result any) error {
	b, _ := json.Marshal(params)
	var p map[string]any
	json.Unmarshal(b, &p)
	h.mu.Lock()
	h.calls = append(h.calls, fakeCall{method, p})
	fail := h.fail
	tabs, noList := h.tabs, h.noList
	h.mu.Unlock()
	if method == "tabs/list" && noList {
		return deliver.ErrNoAnswer
	}
	if method == "tabs/list" && result != nil {
		b, _ := json.Marshal(tabs)
		return json.Unmarshal(b, result)
	}
	if fail != nil {
		return fail(method, p)
	}
	return nil
}

// with is the calls to one method (and slot, when given), oldest first.
func (h *fakeHost) with(method, slot string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, c := range h.calls {
		if c.Method == method && (slot == "" || c.Params["slot"] == slot) {
			out = append(out, c.Params)
		}
	}
	return out
}

type aroundRig struct {
	home  string
	host  *fakeHost
	clock *fakeClock
	a     *around
	seen  time.Time
}

func newRig(t *testing.T, tabs ...tabRecord) *aroundRig {
	t.Helper()
	home := t.TempDir()
	r := &aroundRig{home: home, host: &fakeHost{tabs: tabs}, clock: &fakeClock{}}
	root := filepath.Join(home, ".claude", "decisions")
	r.a = newAround(r.host, root, func() ([]store.Located, int, error) {
		return store.Every(home)
	}, func() time.Time { return r.seen }, r.clock)
	return r
}

// add writes one decision into a repository's folder.
func (r *aroundRig) add(t *testing.T, repo string, d store.Decision) {
	t.Helper()
	if err := store.Open(filepath.Join(r.home, ".claude", "decisions", repo)).Add(&d); err != nil {
		t.Fatal(err)
	}
}

func (r *aroundRig) toasts() []map[string]any { return r.host.with("toast/show", "") }

var tab3 = tabRecord{ID: "tabc", Number: 3, Name: "Plugin work", Session: "s3"}

// Clicking the ◆ row opens the overlay.
func TestTopBarRunsTheOverlay(t *testing.T) {
	if topBarCommand != "decisions.overlay" {
		t.Errorf("topBarCommand = %q, want decisions.overlay", topBarCommand)
	}
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Tab: "tabc"})
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	bar := r.host.with("tab/decorate", "topbar")
	if len(bar) != 1 || bar[0]["command"] != "decisions.overlay" {
		t.Errorf("top bar %v, want its command decisions.overlay", bar)
	}
}

func TestTopBarCountsEverything(t *testing.T) {
	r := newRig(t, tab3)
	r.seen = time.Now().Add(-time.Hour)
	// Seven waiting, across sessions (one with no open tab) and repositories.
	for i := 0; i < 4; i++ {
		r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Tab: "tabc"})
	}
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "live", Session: "s9", State: "live"})
	r.add(t, "elsewhere", store.Decision{Kind: "question", Title: "q", Session: "s8"})
	r.add(t, "elsewhere", store.Decision{Kind: "question", Title: "q", Session: "s8"})
	// Not waiting: answered, parked, and sent; and Claude's call and one
	// already decided, still open, which the every-session view doesn't
	// list either.
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", State: "ready"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Section: "claudes-call"})
	r.add(t, "elsewhere", store.Decision{Kind: "question", Title: "q", Session: "s8", Section: "already-decided"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", State: "parked"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", State: "sent"})
	// Three calls Claude took since the user looked.
	for i := 0; i < 3; i++ {
		r.add(t, "elsewhere", store.Decision{Kind: "go-ahead", Title: "call", Session: "s8", State: "sent", DecidedBy: "claude"})
	}
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	bar := r.host.with("tab/decorate", "topbar")
	if len(bar) != 1 {
		t.Fatalf("top bar set %v, want once", bar)
	}
	b := bar[0]
	if b["text"] != "◆7 ◇3" || b["style"] != "needs-you" || b["command"] != "decisions.overlay" {
		t.Errorf("top bar %v", b)
	}
	if _, has := b["tab"]; has {
		t.Errorf("top bar names a tab: %v", b)
	}

	// Nothing waits any more: it goes muted with just the calls.
	r.seen = time.Now().Add(time.Hour)
	r.a.Refresh()
	r.a.Refresh()
	if bar := r.host.with("tab/decorate", "topbar"); len(bar) != 2 || bar[1]["text"] != "◆7" {
		t.Errorf("top bar after looking %v", bar)
	}
}

// The badge counts what the every-session view lists for the tab: Claude's
// calls and decisions already decided aren't waiting for the user.
func TestBadgeCountsWhatTheEverySessionViewLists(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Section: "claudes-call"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Section: "already-decided"})
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	every, _, _ := store.Every(r.home)
	listed := 0
	for _, p := range everyFor(world{root: filepath.Join(r.home, ".claude", "decisions"), tabs: r.a.Tabs(), every: every,
		step: func(string, string) int { return 0 }, title: func(string, string) string { return "" }}) {
		for _, tb := range p.Tabs {
			listed += len(tb.Decisions)
		}
	}
	badge := r.host.with("tab/decorate", "tab.badge")
	if listed != 1 || len(badge) != 1 || badge[0]["text"] != "◆ 1" {
		t.Errorf("listed %d, badge %v", listed, badge)
	}
}

// An answer Claude was handed counts as sent: no strip, no badge.
func TestAnAnswerHandedToClaudeIsNotInTheStrip(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "c", Session: "s3", State: "ready", ToldAt: "2026-12-04T00:00:00.000Z", ToldTo: "s3"})
	r.a.Refresh()
	for _, s := range r.host.with("tab/decorate", "strip") {
		if txt, _ := s["text"].(string); strings.Contains(txt, "sent") {
			t.Errorf("strip %v counts a told answer", s)
		}
	}
}

func TestSlotsSetOnlyWhenChanged(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "b", Session: "s3", Tab: "tabc"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "c", Session: "s3", State: "ready"})
	held := store.Decision{Kind: "question", Title: "d", Session: "s3", State: "ready", HeldFor: &store.HeldFor{Tab: "tabc", Session: "s3", At: "2026-12-04T00:00:00.000Z"}}
	r.add(t, "pantry", held)
	r.a.Refresh()
	r.a.Refresh()
	badge := r.host.with("tab/decorate", "tab.badge")
	if len(badge) != 1 || badge[0]["text"] != "◆ 2" || badge[0]["style"] != "needs-you" || badge[0]["tab"] != "tabc" {
		t.Errorf("badge %v", badge)
	}
	strip := r.host.with("tab/decorate", "strip")
	if len(strip) != 1 || strip[0]["text"] != "◆ 1 not sent · 1 queued · ctrl+shift+d" {
		t.Errorf("strip %v", strip)
	}
}

func TestSlotsClearWhenNothingIsLeft(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.a.Refresh()
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", "pantry"))
	d, _ := st.Read("d1")
	d.State = "sent"
	st.Write(d)
	r.a.Refresh()
	badge := r.host.with("tab/decorate", "tab.badge")
	if len(badge) != 2 || badge[1]["text"] != "" {
		t.Errorf("badge %v, want set then cleared", badge)
	}
}

func TestPollNoticesChangesFromOtherProcesses(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.clock.Advance(2 * time.Second)
	if n := len(r.host.with("tab/decorate", "")); n != 0 {
		t.Fatalf("decorated with nothing to show: %d", n)
	}
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.clock.Advance(2 * time.Second)
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 || badge[0]["text"] != "◆ 1" {
		t.Errorf("badge %v", badge)
	}
	// A change to a file's contents (the pane answering) shows too.
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", "pantry"))
	d, _ := st.Read("d1")
	d.State = "ready"
	time.Sleep(10 * time.Millisecond)
	st.Write(d)
	r.clock.Advance(2 * time.Second)
	if strip := r.host.with("tab/decorate", "strip"); len(strip) != 1 || strip[0]["text"] != "◆ 1 not sent · ctrl+shift+d" {
		t.Errorf("strip %v", strip)
	}
}

func TestPollReadsOnlyWhenTheFolderChanged(t *testing.T) {
	r := newRig(t, tab3)
	reads := 0
	every := r.a.every
	r.a.every = func() ([]store.Located, int, error) { reads++; return every() }
	r.a.Start()
	start := reads
	r.clock.Advance(10 * time.Second)
	if reads != start {
		t.Errorf("read the store %d times with nothing changed", reads-start)
	}
}

func TestTabEventsMoveSessionsAndCloseForgets(t *testing.T) {
	r := newRig(t)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.a.Refresh()
	if n := len(r.host.with("tab/decorate", "tab.badge")); n != 0 {
		t.Fatalf("badge for an unknown tab")
	}
	r.a.TabChanged(tab3)
	r.a.Refresh()
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 || badge[0]["tab"] != "tabc" {
		t.Errorf("badge %v", badge)
	}
	// /clear gives the tab a new session: its old decisions aren't its own.
	r.a.State("tabc", "s4", "", 0)
	r.a.Refresh()
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 2 || badge[1]["text"] != "" {
		t.Errorf("badge %v", badge)
	}
	r.a.TabClosed("tabc")
	r.a.TabChanged(tabRecord{ID: "tabc", Number: 3, Session: "s3"})
	r.a.Refresh()
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 3 {
		t.Errorf("a reopened tab id should start unset: %v", badge)
	}
}

func TestStripFitsInFortyColumns(t *testing.T) {
	for all := 0; all <= 120; all += 3 {
		for here := 0; here <= 120; here += 13 {
			for hard := 0; hard <= 120; hard += 17 {
				for ready := 0; ready <= 120; ready += 7 {
					for queued := 0; queued <= 120; queued += 19 {
						c := stripCounts{all, here, hard, ready, queued}
						got := Strip(c)
						if utf8.RuneCountInString(got) > 40 {
							t.Fatalf("Strip(%+v) = %q is %d columns", c, got, utf8.RuneCountInString(got))
						}
						if got != "" && !strings.HasSuffix(got, "ctrl+shift+d") {
							t.Fatalf("Strip(%+v) = %q lost the key", c, got)
						}
					}
				}
			}
		}
	}
	for _, c := range []stripCounts{{all: 120, here: 120, hard: 120, ready: 120, queued: 120}, {all: 99, ready: 99}, {all: 120, here: 1, hard: 1, queued: 120}} {
		if got := Strip(c); utf8.RuneCountInString(got) > 40 || !strings.HasSuffix(got, "ctrl+shift+d") {
			t.Errorf("Strip(%+v) = %q", c, got)
		}
	}
}

func TestDecorateRefusedIsNotAskedAgain(t *testing.T) {
	r := newRig(t, tab3)
	r.host.fail = func(string, map[string]any) error { return &rpcError{Code: -32003, Message: "no such tab in the bar"} }
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.a.Refresh()
	r.a.Refresh()
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 {
		t.Errorf("badge asked %d times, want once", len(badge))
	}
}

func TestDecorateNoAnswerIsTriedAgain(t *testing.T) {
	r := newRig(t, tab3)
	r.host.fail = func(method string, _ map[string]any) error {
		return fmt.Errorf("%w: timed out", deliver.ErrNoAnswer)
	}
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc"})
	r.a.Refresh()
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 {
		t.Fatalf("badge asked %d times, want once", len(badge))
	}
	r.host.mu.Lock()
	r.host.fail = nil
	r.host.mu.Unlock()
	r.a.Refresh()
	badge := r.host.with("tab/decorate", "tab.badge")
	if len(badge) != 2 || badge[1]["text"] != "◆ 1" {
		t.Errorf("badge %v, want asked again", badge)
	}
	r.a.Refresh()
	if n := len(r.host.with("tab/decorate", "tab.badge")); n != 2 {
		t.Errorf("badge asked %d times after it was set", n)
	}
}

func TestSessionInTwoTabsBelongsToTheLowerNumber(t *testing.T) {
	for i := 0; i < 20; i++ {
		r := newRig(t, tabRecord{ID: "tabz", Number: 5, Session: "s3"}, tabRecord{ID: "taba", Number: 2, Session: "s3"})
		r.a.Start()
		r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3"})
		r.a.Refresh()
		badge := r.host.with("tab/decorate", "tab.badge")
		if len(badge) != 1 || badge[0]["tab"] != "taba" {
			t.Fatalf("badge %v, want only tab 2", badge)
		}
	}
}

func TestNoToastForADecisionInNoKnownTab(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "gone", Tab: "tabx"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "b"})
	r.a.Refresh()
	r.clock.Advance(2 * time.Second)
	if got := r.toasts(); len(got) != 0 {
		t.Errorf("toasts %v, want none", got)
	}
}

func TestSignatureSeesARewriteOfTheSameSizeNeverButADifferentSize(t *testing.T) {
	r := newRig(t, tab3)
	dir := filepath.Join(r.home, ".claude", "decisions", "pantry")
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3"})
	before := r.a.signature(time.Time{})
	path := filepath.Join(dir, "d1.json")
	info, _ := os.Stat(path)
	b, _ := os.ReadFile(path)
	os.WriteFile(path, append(b, ' '), 0o644)
	os.Chtimes(path, info.ModTime(), info.ModTime())
	if r.a.signature(time.Time{}) == before {
		t.Error("a longer file with the same modification time wasn't noticed")
	}
}

func TestRequestsRunTogetherAsOneFurtherRefresh(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	reads := make(chan struct{}, 100)
	release := make(chan struct{})
	every := r.a.every
	var once sync.Once
	r.a.every = func() ([]store.Located, int, error) {
		reads <- struct{}{}
		once.Do(func() { <-release })
		return every()
	}
	r.a.Request()
	<-reads // the first refresh is under way
	for i := 0; i < 20; i++ {
		r.a.Request()
	}
	close(release)
	waitFor(t, "the refreshes to finish", func() bool {
		r.a.reqMu.Lock()
		defer r.a.reqMu.Unlock()
		return !r.a.running
	})
	if n := len(reads); n != 1 {
		t.Errorf("%d further refreshes after 20 requests, want 1", n)
	}
}

// A decision being checked isn't counted anywhere until the check leaves it
// waiting for the user.
func TestStripLeavesOutBeingChecked(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "choice", Title: "checking", Session: "s3", Tab: "tabc", Checking: true})
	r.add(t, "pantry", store.Decision{Kind: "choice", Title: "in a check", Session: "s3", Tab: "tabc", State: "clarity-check"})
	r.add(t, "pantry", store.Decision{Kind: "choice", Title: "open", Session: "s3", Tab: "tabc"})
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	strip := r.host.with("tab/decorate", "strip")
	if len(strip) != 0 {
		t.Errorf("strip %v", strip)
	}
	if bar := r.host.with("tab/decorate", "topbar"); len(bar) != 1 || bar[0]["text"] != "◆1" {
		t.Errorf("top bar %v, want ◆1", bar)
	}
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 || badge[0]["text"] != "◆ 1" {
		t.Errorf("badge %v, want ◆ 1", badge)
	}
}

func TestNoToastForANewDecision(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "new", Session: "s3", Tab: "tabc"})
	r.a.Refresh()
	r.clock.Advance(5 * time.Second)
	if got := r.toasts(); len(got) != 0 {
		t.Errorf("toasts %v, want none", got)
	}
	strip := r.host.with("tab/decorate", "strip")
	if len(strip) != 0 {
		t.Errorf("strip %v", strip)
	}
}

func TestStripCountsDown(t *testing.T) {
	two := tabRecord{ID: "tabb", Number: 2, Name: "Two", Session: "s2"}
	r := newRig(t, two, tab3)
	holds := deliver.NewHolds(fakeHoldClock{r.clock}, deliver.HoldFor, func() {})
	r.a.SetHolds(holds)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Tab: "tabc"})
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	last := func(tab string) any {
		var text any
		for _, s := range r.host.with("tab/decorate", "strip") {
			if s["tab"] == tab {
				text = s["text"]
			}
		}
		return text
	}
	if got := last("tabb"); got != nil {
		t.Fatalf("before the hold: %v", got)
	}
	holds.Hold("tabb", "tabc", "s3", []string{"pantry/d112"}, []string{"d112"}, func(deliver.Hold) {})
	r.a.Refresh()
	if got := last("tabb"); got != "Sent d112 to tab 3 · u undo ▰▰▰▰▰▰▰▰▰▰" {
		t.Fatalf("at the start: %v", got)
	}
	r.clock.Advance(time.Second)
	if got := last("tabb"); got != "Sent d112 to tab 3 · u undo ▰▰▰▰▰▰▰▰▱▱" {
		t.Errorf("a second on: %v", got)
	}
	if got := last("tabc"); got != nil {
		t.Errorf("another tab: %v", got)
	}
	r.clock.Advance(5 * time.Second)
	r.a.Refresh()
	if got := last("tabb"); got != "" {
		t.Errorf("after the hold: %v", got)
	}
	// Nothing held: no further tick is waiting.
	if n := r.clock.ticks(); n != 0 {
		t.Errorf("%d ticks waiting after the hold ended, want none", n)
	}
	reads := 0
	every := r.a.every
	r.a.every = func() ([]store.Located, int, error) { reads++; return every() }
	r.clock.Advance(10 * time.Second)
	if reads != 0 {
		t.Errorf("%d reads after the hold ended, want none", reads)
	}
}

// However often Refresh runs during a hold, one tick is waiting, and the
// tick's own refresh doesn't tell the panes.
func TestCountdownKeepsOneTickAndStaysQuietToThePanes(t *testing.T) {
	r := newRig(t, tab3)
	holds := deliver.NewHolds(fakeHoldClock{r.clock}, deliver.HoldFor, func() {})
	r.a.SetHolds(holds)
	changed := 0
	r.a.changed = func() { changed++ }
	r.a.Start()
	holds.Hold("tabc", "tabc", "s3", []string{"pantry/d1"}, []string{"d1"}, func(deliver.Hold) {})
	r.a.Refresh()
	r.a.Refresh()
	r.a.Refresh()
	if n := r.clock.ticks(); n != 1 {
		t.Fatalf("%d ticks pending, want 1", n)
	}
	before := changed
	r.clock.Advance(time.Second)
	if changed != before {
		t.Errorf("the tick told the panes (%d times)", changed-before)
	}
	if n := r.clock.ticks(); n != 1 {
		t.Errorf("%d ticks pending after a tick, want 1", n)
	}
	r.a.Refresh()
	if changed != before+1 {
		t.Errorf("a plain refresh told the panes %d times, want once", changed-before)
	}
}

// With InOut's motion off the line counts in seconds, as the strip does
// (pane.UndoLeft). The setting is read once for each hold.
func TestStripCountsInSecondsWithMotionOff(t *testing.T) {
	r := newRig(t, tabRecord{ID: "tabb", Number: 2, Name: "Two", Session: "s2"}, tab3)
	holds := deliver.NewHolds(fakeHoldClock{r.clock}, deliver.HoldFor, func() {})
	r.a.SetHolds(holds)
	off, reads := true, 0
	r.a.motionOff = func() bool { reads++; return off }
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	last := func() any {
		var text any
		for _, s := range r.host.with("tab/decorate", "strip") {
			if s["tab"] == "tabb" {
				text = s["text"]
			}
		}
		return text
	}
	hold := func(id string) {
		holds.Hold("tabb", "tabc", "s3", []string{"pantry/" + id}, []string{id}, func(deliver.Hold) {})
		r.a.Refresh()
	}
	hold("d112")
	eq(t, "at the start", last(), any("Sent d112 to tab 3 · u undo 5s"))
	r.clock.Advance(time.Second)
	eq(t, "a second on", last(), any("Sent d112 to tab 3 · u undo 4s"))
	eq(t, "times the setting was read", reads, 1)
	off = false
	hold("d113")
	eq(t, "with motion back on", last(), any("Sent d113 to tab 3 · u undo ▰▰▰▰▰▰▰▰▰▰"))
	r.clock.Advance(time.Second)
	eq(t, "a second on, with motion on", last(), any("Sent d113 to tab 3 · u undo ▰▰▰▰▰▰▰▰▱▱"))
}

// Serve isn't told where InOut's settings are: the decisions tab says.
func TestTheDecisionsTabSaysWhereTheSettingsAre(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"motion":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAround(&fakeHost{}, t.TempDir(), nil, nil, &fakeClock{})
	eq(t, "before it says", a.motionOff(), false)
	said := make(chan string, 1)
	_, r := standaloneWith(t, overlayTwoTabWorld, paneDeps{settings: func(p string) { said <- p }})
	r.connectAs(pane.Hello{Mode: "tab", Settings: path})
	select {
	case got := <-said:
		a.Settings(got)
	case <-time.After(5 * time.Second):
		t.Fatal("serve wasn't told")
	}
	eq(t, "once it has", a.motionOff(), true)
}

func TestHoldStripWording(t *testing.T) {
	now := fakeEpoch
	until := now.Add(3500 * time.Millisecond)
	for _, c := range []struct {
		h    deliver.Hold
		tab  string
		want string
	}{
		{deliver.Hold{Tab: "x", IDs: []string{"d112"}, Until: until}, "tab 3", "Sent d112 to tab 3 · u undo ▰▰▰▰▰▰▰▱▱▱"},
		{deliver.Hold{Tab: "x", IDs: []string{"d1", "d2", "d3"}, Until: until}, "tab 3", "Sent 3 answers · u undo ▰▰▰▰▰▰▰▱▱▱"},
		{deliver.Hold{Tab: "", IDs: []string{"d112"}, Until: until}, "", "Sent d112, reopening · u undo ▰▰▰▰▰▰▰▱▱▱"},
	} {
		if got := HoldStrip(c.h, c.tab, now, false); got != c.want {
			t.Errorf("HoldStrip = %q; want %q", got, c.want)
		}
	}
}

// InOut cuts the strip at 40 columns, and what it cut was the countdown.
func TestHoldStripKeepsItsCountdownInTheRoomInOutGives(t *testing.T) {
	now := fakeEpoch
	many := []string{"d1101", "d1102", "d1103", "d1104", "d1105"}
	for _, c := range []struct {
		h             deliver.Hold
		tab           string
		bar, inSecond string // before the countdown
	}{
		{deliver.Hold{Tab: "x", IDs: []string{"d112"}}, "tab 3 in stock", "Sent d112", "Sent d112 to tab 3 in stock"},
		{deliver.Hold{Tab: "x", IDs: []string{"d112"}}, "tab 12 in decisions-revamp", "Sent d112", "Sent d112"},
		{deliver.Hold{Tab: "x", IDs: many}, "tab 12 in decisions-revamp", "Sent 5 answers", "Sent 5 answers"},
		{deliver.Hold{IDs: many}, "", "Sent 5 answers", "Sent 5 answers, reopening"},
		{deliver.Hold{Tab: "x", Kind: deliver.HoldWithdraw, IDs: many}, "tab 3", "Not needed: d1101, …", "Not needed: d1101, d1102, d…"},
	} {
		c.h.Until = now.Add(4 * time.Second)
		for still, want := range map[bool]string{false: c.bar + " · u undo ▰▰▰▰▰▰▰▰▱▱", true: c.inSecond + " · u undo 4s"} {
			got := HoldStrip(c.h, c.tab, now, still)
			if got != want || ansi.StringWidth(got) > 40 {
				t.Errorf("%d columns: %q, want %q", ansi.StringWidth(got), got, want)
			}
		}
	}
}

func TestHoldStripNotNeeded(t *testing.T) {
	now := fakeEpoch
	h := deliver.Hold{Kind: deliver.HoldWithdraw, Tab: "x", IDs: []string{"d112"}, Until: now.Add(3500 * time.Millisecond)}
	if got, want := HoldStrip(h, "tab 3", now, false), "Not needed: d112 · u undo ▰▰▰▰▰▰▰▱▱▱"; got != want {
		t.Errorf("HoldStrip = %q; want %q", got, want)
	}
}

// The top bar and badges count what waits from sessions with a tab open,
// and from others only what was added in the last week. The
// every-session view still lists them all.
func TestCountsCoverOpenTabsAndTheLastWeek(t *testing.T) {
	r := newRig(t, tab3)
	old := time.Now().Add(-8 * 24 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	recent := time.Now().Add(-6 * 24 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "open tab, old", Session: "s3", Tab: "tabc"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "closed, recent", Session: "s8"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "closed, old", Session: "s8"})
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "closed, no date", Session: "s9"})
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", "pantry"))
	for id, at := range map[string]string{"d1": old, "d2": recent, "d3": old, "d4": "not a date"} {
		d, _ := st.Read(id)
		d.CreatedAt = at
		st.Write(d)
	}
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	if bar := r.host.with("tab/decorate", "topbar"); len(bar) != 1 || bar[0]["text"] != "◆3" {
		t.Errorf("top bar %v, want ◆3", bar)
	}
	if badge := r.host.with("tab/decorate", "tab.badge"); len(badge) != 1 || badge[0]["text"] != "◆ 1" {
		t.Errorf("badge %v", badge)
	}
	every, _, _ := store.Every(r.home)
	listed := 0
	for _, p := range everyFor(world{root: filepath.Join(r.home, ".claude", "decisions"), tabs: r.a.Tabs(), every: every,
		step: func(string, string) int { return 0 }, title: func(string, string) string { return "" }}) {
		for _, tb := range p.Tabs {
			listed += len(tb.Decisions)
		}
	}
	if listed != 4 {
		t.Errorf("every session lists %d, want 4", listed)
	}
}

// A held answer isn't "not sent" in its tab's strip: the hold's countdown,
// on the tab s was pressed over, says where it is.
func TestStripLeavesOutHeldAnswers(t *testing.T) {
	two := tabRecord{ID: "tabb", Number: 2, Name: "Two", Session: "s2"}
	r := newRig(t, two, tab3)
	holds := deliver.NewHolds(fakeHoldClock{r.clock}, deliver.HoldFor, func() {})
	r.a.SetHolds(holds)
	r.add(t, "pantry", choice("Where the config lives", "s3", readyWith(1)))
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	last := func(tab string) any {
		var text any
		for _, s := range r.host.with("tab/decorate", "strip") {
			if s["tab"] == tab {
				text = s["text"]
			}
		}
		return text
	}
	if got := last("tabc"); got != "◆ 1 not sent · ctrl+shift+d" {
		t.Fatalf("before the hold: %v", got)
	}
	key := filepath.Join(r.home, ".claude", "decisions", "pantry") + "/d1"
	holds.Hold("tabb", "tabc", "s3", []string{key}, []string{"d1"}, func(deliver.Hold) {})
	r.a.Refresh()
	if got := last("tabc"); got != "" {
		t.Errorf("during the hold: %v", got)
	}
}

// The card InOut shows for a blocked session names what blocks it, oldest first,
// and hears when that changes though the count doesn't.
func TestAttentionSaysWhatBlocks(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", "pantry"))
	change := func(id string, f func(d *store.Decision)) {
		d, err := st.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		f(d)
		if err := st.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, title := range []string{"Which bell sound", "Which colour the bell should be"} {
		r.add(t, "pantry", store.Decision{Kind: "question", Title: title, Session: "s3", Tab: "tabc", Waiting: "blocked"})
	}
	change("d1", func(d *store.Decision) { d.CreatedAt = "2026-12-31T10:00:00.000Z" })
	change("d2", func(d *store.Decision) { d.CreatedAt = "2026-12-31T09:00:00.000Z" })
	r.a.Refresh()
	calls := func() []map[string]any { return r.host.with("tab/attention", "") }
	eq(t, "about", calls()[0]["about"], any([]any{
		map[string]any{"id": "pantry/d2", "title": "Which colour the bell should be"},
		map[string]any{"id": "pantry/d1", "title": "Which bell sound"},
	}))
	r.a.Refresh()
	eq(t, "calls with nothing changed", len(calls()), 1)
	change("d2", func(d *store.Decision) { d.Title = "What colour the bell is" })
	r.a.Refresh()
	eq(t, "calls after a new title", len(calls()), 2)
}

// A decision Claude is blocked on sets the tab's attention under the plugin's
// own name, and answering it clears that, nothing else.
func TestBlockedDecisionSetsAttentionUntilAnswered(t *testing.T) {
	r := newRig(t, tab3)
	r.a.Start()
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s3", Tab: "tabc", Waiting: "carrying-on"})
	r.a.Refresh()
	if got := r.host.with("tab/attention", ""); len(got) != 0 {
		t.Fatalf("a carrying-on decision set attention: %v", got)
	}
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "b", Session: "s3", Tab: "tabc", Waiting: "blocked", Blocks: "the migration"})
	r.a.Refresh()
	got := r.host.with("tab/attention", "")
	if len(got) != 1 || got[0]["tab"] != "tabc" || got[0]["text"] == "" || got[0]["mark"] != "◆" {
		t.Fatalf("attention calls %v, want one on tabc", got)
	}
	r.a.Refresh()
	if n := len(r.host.with("tab/attention", "")); n != 1 {
		t.Errorf("an unchanged refresh called again: %d calls", n)
	}
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", "pantry"))
	d, _ := st.Read("d2")
	d.State = "sent"
	st.Write(d)
	r.a.Refresh()
	got = r.host.with("tab/attention", "")
	if len(got) != 2 || got[1]["text"] != "" {
		t.Errorf("attention calls %v, want set then cleared", got)
	}
}

// Open decisions are on the badges, the top bar and InOut's own prompt, so
// the key strip doesn't say them a second time.
func TestKeyStripDoesNotRepeatTheCount(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: tab3.Session, Tab: tab3.ID})
	r.a.Start()
	r.a.Refresh()
	for _, d := range r.host.with("tab/decorate", "strip") {
		if d["text"] != "" {
			t.Errorf("strip says %q", d["text"])
		}
	}
}

// When InOut doesn't answer, each call takes five seconds to say so. A round
// stops at the first, and what it didn't set is tried again a little later.
func TestARoundStopsAtTheFirstCallNotAnswered(t *testing.T) {
	var tabs []tabRecord
	for i := 1; i <= 6; i++ {
		tabs = append(tabs, tabRecord{ID: fmt.Sprint("t", i), Number: i, Session: fmt.Sprint("s", i)})
	}
	r := newRig(t, tabs...)
	for i := 1; i <= 6; i++ {
		r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: fmt.Sprint("s", i), Waiting: "blocked"})
	}
	r.host.fail = func(string, map[string]any) error { return deliver.ErrNoAnswer }
	if err := r.a.Start(); err != nil {
		t.Fatal(err)
	}
	asked := func() int { return len(r.host.with("tab/decorate", "")) + len(r.host.with("tab/attention", "")) }
	if n := asked(); n != 1 {
		t.Fatalf("%d calls in a round InOut didn't answer, want 1", n)
	}
	r.host.mu.Lock()
	r.host.fail = nil
	r.host.mu.Unlock()
	r.clock.Advance(retryAfter)
	if n := len(r.host.with("tab/decorate", "tab.badge")); n != 7 {
		t.Errorf("%d badges asked for, want the one that failed and then all 6", n)
	}
	if n := len(r.host.with("tab/attention", "")); n != 6 {
		t.Errorf("%d attentions, want 6", n)
	}
	before := asked()
	r.clock.Advance(10 * retryAfter)
	if n := asked(); n != before {
		t.Errorf("still retrying once InOut has answered: %d more calls", n-before)
	}
}

// The attention call stops the round too.
func TestARoundStopsAtAnAttentionNotAnswered(t *testing.T) {
	r := newRig(t, tab3, tabRecord{ID: "tabd", Number: 4, Session: "s4"})
	for _, s := range []string{"s3", "s4"} {
		r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: s, Waiting: "blocked"})
	}
	r.host.fail = func(m string, _ map[string]any) error {
		if m == "tab/attention" {
			return deliver.ErrNoAnswer
		}
		return nil
	}
	r.a.Start()
	if n := len(r.host.with("tab/attention", "")); n != 1 {
		t.Errorf("%d attention calls, want 1", n)
	}
	if n := len(r.host.with("tab/decorate", "topbar")); n != 0 {
		t.Errorf("the round went on to the top bar after a call that wasn't answered")
	}
}

// setFail changes what the host answers.
func (r *aroundRig) setFail(f func(string, map[string]any) error) {
	r.host.mu.Lock()
	r.host.fail = f
	r.host.mu.Unlock()
}

// A call InOut didn't answer may have happened all the same, so a badge that
// is no longer wanted is cleared though it was never known to be set.
func TestABadgeSetWithoutAnAnswerIsCleared(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Waiting: "blocked"})
	r.setFail(func(string, map[string]any) error { return deliver.ErrNoAnswer })
	r.a.Start()
	if err := os.RemoveAll(filepath.Join(r.home, ".claude", "decisions", "pantry")); err != nil {
		t.Fatal(err)
	}
	r.setFail(nil)
	r.clock.Advance(retryAfter)
	got := r.host.with("tab/decorate", "tab.badge")
	if len(got) < 2 || got[len(got)-1]["text"] != "" {
		t.Errorf("the badge was asked for as %v, want it cleared last", got)
	}
}

// The same for the attention.
func TestAnAttentionSetWithoutAnAnswerIsCleared(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3", Waiting: "blocked"})
	r.setFail(func(m string, _ map[string]any) error {
		if m == "tab/attention" {
			return deliver.ErrNoAnswer
		}
		return nil
	})
	r.a.Start()
	if err := os.RemoveAll(filepath.Join(r.home, ".claude", "decisions", "pantry")); err != nil {
		t.Fatal(err)
	}
	r.setFail(nil)
	r.clock.Advance(retryAfter)
	got := r.host.with("tab/attention", "")
	if len(got) < 2 || got[len(got)-1]["text"] != "" {
		t.Errorf("the attention was asked for as %v, want it cleared last", got)
	}
}

// A redraw that finds a decision written since the last look tells the panes,
// as the poll after it sees nothing new.
func TestAQuietRefreshTellsThePanesOfAChange(t *testing.T) {
	r := newRig(t, tab3)
	told := 0
	r.a.changed = func() { told++ }
	r.a.Start()
	told = 0
	r.a.refresh(false)
	if told != 0 {
		t.Fatalf("told %d times with nothing changed", told)
	}
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3"})
	r.a.refresh(false)
	if told != 1 {
		t.Errorf("told %d times of the new decision, want 1", told)
	}
}

// Without the list of tabs there is nowhere to put a badge, so it is asked
// for again.
func TestTheTabsAreListedAgainWhenNotAnswered(t *testing.T) {
	r := newRig(t, tab3)
	r.add(t, "pantry", store.Decision{Kind: "question", Title: "q", Session: "s3"})
	r.host.noList = true
	if err := r.a.Start(); err == nil {
		t.Error("Start didn't say the tabs weren't listed")
	}
	if n := len(r.host.with("tabs/list", "")); n != 1 {
		t.Errorf("asked %d times at the start, want 1", n)
	}
	r.host.mu.Lock()
	r.host.noList = false
	r.host.mu.Unlock()
	r.clock.Advance(retryAfter)
	if n := len(r.host.with("tab/decorate", "tab.badge")); n != 1 {
		t.Errorf("%d badges once the tabs were listed, want 1", n)
	}
}
