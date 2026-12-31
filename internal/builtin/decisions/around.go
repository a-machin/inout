package decisions

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/charmbracelet/x/ansi"
)

// Badge is the tab badge: how many decisions wait for the user from the tab's
// Claude, or an arrow when only answers held for its next message remain.
func Badge(waiting, held int) (text, style string) {
	switch {
	case waiting > 0:
		return fmt.Sprintf("◆ %d", waiting), "needs-you"
	case held > 0:
		return "↗", "muted"
	}
	return "", ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// stripKey is the hint every strip ends with: it opens the decisions tab.
const stripKey = "ctrl+shift+d"

// stripCounts is what a tab's strip says. all is every decision waiting for
// the user; here the part of that from this tab's session; hard the part of all
// that is hard to undo or leaves the machine; ready and queued are this
// tab's answers not yet sent and answers going with its next message.
type stripCounts struct{ all, here, hard, ready, queued int }

// Strip is the line in the key strip while the tab is focused. It tries
// seven wordings, longest first, and uses the first that fits the strip's 40
// columns. The key hint always stays.
func Strip(c stripCounts) string {
	if c.all == 0 && c.ready == 0 && c.queued == 0 {
		return ""
	}
	build := func(here, hard, short, queued, unsent, bare bool) string {
		var parts []string
		switch {
		case c.all > 0 && bare:
			parts = append(parts, strconv.Itoa(c.all))
		case c.all > 0:
			head := plural(c.all, "decision", "decisions")
			var in []string
			if here && c.here > 0 {
				in = append(in, fmt.Sprintf("%d here", c.here))
			}
			if hard && c.hard > 0 && short {
				in = append(in, fmt.Sprintf("%d hard", c.hard))
			} else if hard && c.hard > 0 {
				in = append(in, fmt.Sprintf("%d hard to undo", c.hard))
			}
			if len(in) > 0 {
				head += " (" + strings.Join(in, ", ") + ")"
			}
			parts = append(parts, head)
		}
		if c.ready > 0 {
			if unsent {
				parts = append(parts, fmt.Sprintf("%d unsent", c.ready))
			} else {
				parts = append(parts, fmt.Sprintf("%d not sent", c.ready))
			}
		}
		if queued && c.queued > 0 {
			parts = append(parts, fmt.Sprintf("%d queued", c.queued))
		}
		return "◆ " + strings.Join(parts, " · ") + " · " + stripKey
	}
	for _, try := range []string{
		build(true, true, false, true, false, false),
		build(true, true, true, true, false, false),
		build(true, false, false, true, false, false),
		build(true, false, false, false, false, false),
		build(false, false, false, false, false, false),
		build(false, false, false, false, true, false),
		build(false, false, false, false, true, true),
	} {
		if utf8.RuneCountInString(try) <= 40 {
			return try
		}
	}
	return build(false, false, false, false, true, true)
}

// stripRoom is how many columns InOut gives the strip. It cuts the rest off.
const stripRoom = 40

// HoldStrip is the strip of the tab the user pressed s over while the send waits
// out its undo window. tab names the tab the answers go to (tabLabel, ""
// when the session has none open). still is that InOut's motion is off. Short
// of room it says less about where they go, so the countdown always shows.
func HoldStrip(h deliver.Hold, tab string, now time.Time, still bool) string {
	left := " · u undo " + pane.UndoLeft(h.Until.Sub(now), still)
	what := "Sent " + strings.Join(h.IDs, ", ")
	if len(h.IDs) != 1 {
		what = fmt.Sprintf("Sent %d answers", len(h.IDs))
	}
	tries := []string{what}
	switch {
	case h.Kind == deliver.HoldWithdraw:
		what = "Not needed: " + strings.Join(h.IDs, ", ")
		tries = []string{what}
	case h.Tab == "":
		tries = []string{what + ", reopening", what}
	case tab != "":
		// Without its project a number means the top level's tab.
		tries = []string{what + " to " + tab, what}
	}
	room := stripRoom - ansi.StringWidth(left)
	for _, try := range tries {
		if ansi.StringWidth(try) <= room {
			return try + left
		}
	}
	return ansi.Truncate(what, room, "…") + left
}

// TopBar is the item at the top of the window: decisions waiting anywhere,
// then Claude's calls since the user last looked.
func TopBar(waiting, calls int) string {
	var parts []string
	if waiting > 0 {
		parts = append(parts, fmt.Sprintf("◆%d", waiting))
	}
	if calls > 0 {
		parts = append(parts, fmt.Sprintf("◇%d", calls))
	}
	return strings.Join(parts, " ")
}

const (
	// topBarCommand is what clicking the top bar item runs: it opens the
	// decisions tab.
	topBarCommand = "decisions.overlay"
	// everyCommand shows the pane on every session. The command palette runs
	// it; p in the decisions tab sends serve's every action,
	// which does the same. The top bar no longer does.
	everyCommand = "decisions.every"
	// tickEvery is how often the strip redraws while a send is held.
	tickEvery = time.Second
	// retryAfter is how long after InOut didn't answer a round is tried again.
	retryAfter = 5 * time.Second
	// pollEvery is how often the store folders are looked at for changes
	// the plugin wasn't told about (the pane and the mod write there too).
	pollEvery = 2 * time.Second
)

// stopper is a timer that can be cancelled.
type stopper interface{ Stop() }

// clock is time as around uses it, so a test needn't wait.
type clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) stopper
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) AfterFunc(d time.Duration, f func()) stopper {
	return timerStopper{time.AfterFunc(d, f)}
}

type timerStopper struct{ t *time.Timer }

func (s timerStopper) Stop() { s.t.Stop() }

// tabRecord is the part of a tab record around uses.
type tabRecord struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	// Order is the tab's place in the whole bar, unique (0 from an older
	// InOut, or outside the bar). Number is its place in its own project's
	// list, so it repeats across projects.
	Order   int    `json:"order"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	// Project is the tab's git root, ProjectName its InOut project's name
	// ("" at the top level).
	Project     string `json:"project"`
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	// Key is the tab's key in its InOut project ("5K1"), "" with none.
	Key string `json:"key"`
	// Role is what the session was started as, and State what its Claude is
	// doing since Since (unix seconds).
	Role  string `json:"role"`
	State string `json:"state"`
	Since int64  `json:"since"`
	// Placed is an agent having put the tab where it is, and Reopened the
	// closed tab it was.
	Placed   threshold.Placed `json:"placed"`
	Reopened string           `json:"reopened"`
}

// around puts what waits for the user in front of them: a badge and a strip line on
// each tab and a count in the top bar.
type around struct {
	host deliver.Host
	root string // ~/.claude/decisions
	// every reads every repository's decisions, and says how many files
	// couldn't be read.
	every      func() ([]store.Located, int, error)
	lastLooked func() time.Time
	clock      clock

	// book says which sessions' decisions don't count, nil for all counting.
	book *sessionBook

	// interval is a field so a test needn't wait.
	interval time.Duration

	refreshMu sync.Mutex // one refresh at a time, so slots are set in order
	// motionOff is whether InOut's motion is off, and still what it said for
	// each hold as its countdown began, by id. refreshMu guards still.
	motionOff func() bool
	still     map[string]bool

	reqMu   sync.Mutex // guards dirty and running
	dirty   bool       // a refresh was asked for since the last one began
	running bool       // a goroutine is refreshing

	mu     sync.Mutex // guards what follows, never held across a call to InOut
	tabs   map[string]tabRecord
	set    map[string]string // what each slot was last set to, by tab and slot
	sig    string            // what the folders looked like at the last look
	timer  stopper
	tick   stopper // the one pending redraw for a countdown, nil when none
	again  stopper // the one pending retry of a round InOut didn't answer
	holds  *deliver.Holds
	closed bool
	// settings is InOut's settings file, "" until a pane has said.
	settings string
	// unlisted is set while InOut hasn't answered tabs/list, so the next
	// round asks for it first.
	unlisted bool
	// listed is set once InOut has said which tabs there are: until then a
	// session with no tab may only be one not heard of yet.
	listed bool
	off    map[string]string    // the sessions left out of the last round
	gone   map[string]tabRecord // closed tabs, for naming them after they go
	// last is the last read of every decision, and the folders' signature
	// just before it, for the panes to reuse (Last).
	last struct {
		every      []store.Located
		unreadable int
		sig        string
		ok         bool
	}

	// changed is told after each refresh, so the panes look again too.
	changed func()
}

func newAround(host deliver.Host, root string, every func() ([]store.Located, int, error), lastLooked func() time.Time, c clock) *around {
	a := &around{
		host: host, root: root, every: every, lastLooked: lastLooked, clock: c,
		interval: pollEvery,
		tabs:     map[string]tabRecord{}, set: map[string]string{},
		gone: map[string]tabRecord{}, still: map[string]bool{},
	}
	a.motionOff = func() bool {
		a.mu.Lock()
		settings := a.settings
		a.mu.Unlock()
		return pane.MotionOff(settings)
	}
	return a
}

// Settings takes in where InOut's settings file is.
func (a *around) Settings(path string) {
	if path == "" {
		return
	}
	a.mu.Lock()
	a.settings = path
	a.mu.Unlock()
}

// stillFor is whether hold id counts in seconds: motionOff, read once for it.
func (a *around) stillFor(id string) bool {
	still, ok := a.still[id]
	if !ok {
		still = a.motionOff()
		a.still[id] = still
	}
	return still
}

// Start reads the tabs, shows everything once and begins watching the store.
func (a *around) Start() error {
	err := a.list()
	if errors.Is(err, deliver.ErrNoAnswer) {
		a.retry()
	} else {
		a.Refresh()
	}
	a.mu.Lock()
	if !a.closed {
		a.timer = a.clock.AfterFunc(a.interval, a.poll)
	}
	a.mu.Unlock()
	if err != nil {
		return fmt.Errorf("badges wait for tab events: %w", err)
	}
	return nil
}

// list takes in the tabs InOut has.
func (a *around) list() error {
	var tabs []tabRecord
	err := a.host.Call("tabs/list", nil, &tabs)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.unlisted = errors.Is(err, deliver.ErrNoAnswer)
	a.listed = a.listed || err == nil
	for _, t := range tabs {
		a.tabs[t.ID] = t
	}
	return err
}

// Close stops the watching.
func (a *around) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	if a.timer != nil {
		a.timer.Stop()
	}
	if a.tick != nil {
		a.tick.Stop()
	}
	if a.again != nil {
		a.again.Stop()
	}
}

// SetHolds gives around the sends waiting out their undo window, so the
// strip can count them down.
func (a *around) SetHolds(h *deliver.Holds) {
	a.mu.Lock()
	a.holds = h
	a.mu.Unlock()
}

// TabChanged takes in a tab record. It reports whether anything around uses
// is different from before.
func (a *around) TabChanged(t tabRecord) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	old, had := a.tabs[t.ID]
	a.tabs[t.ID] = t
	if !had || old.ProjectID != t.ProjectID {
		a.book.Stale()
	}
	return !had || old != t
}

// State takes in the Claude session a tab is now running, and what it's
// doing. It reports whether the session is new, which changes what counts,
// and whether only what it's doing moved, which the panes show.
func (a *around) State(tab, session, state string, since int64) (newSession, moved bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.tabs[tab]
	newSession = t.ID == "" || t.Session != session && session != ""
	moved = t.State != state
	t.ID, t.State, t.Since = tab, state, since
	if session != "" {
		t.Session = session
	}
	a.tabs[tab] = t
	return newSession, moved
}

// TabClosed forgets a tab and what was set on it.
func (a *around) TabClosed(tab string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t, ok := a.tabs[tab]; ok {
		a.gone[tab] = t
		a.book.Closed(t, time.Now())
	}
	delete(a.tabs, tab)
	for _, slot := range []string{"tab.badge", "strip"} {
		delete(a.set, tab+"|"+slot)
	}
}

// Tabs is a copy of the tabs around knows.
func (a *around) Tabs() map[string]tabRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]tabRecord, len(a.tabs))
	for id, t := range a.tabs {
		out[id] = t
	}
	return out
}

// TabLabel is how a notice names a tab ("tab 3"), open or closed, or ""
// when its number isn't known.
func (a *around) TabLabel(tab string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t, ok := a.tabs[tab]; ok {
		return tabLabel(t)
	}
	return tabLabel(a.gone[tab])
}

// Request asks for a refresh without waiting for it. Asks that come while
// one is under way become a single further refresh.
func (a *around) Request() {
	a.reqMu.Lock()
	a.dirty = true
	if a.running {
		a.reqMu.Unlock()
		return
	}
	a.running = true
	a.reqMu.Unlock()
	go func() {
		for {
			a.reqMu.Lock()
			if !a.dirty {
				a.running = false
				a.reqMu.Unlock()
				return
			}
			a.dirty = false
			a.reqMu.Unlock()
			a.Refresh()
		}
	}()
}

// signature is what the store folders look like: for each, its files with
// their sizes and the newest modification time, and when the user last looked at
// the calls.
func (a *around) signature(looked time.Time) string {
	var b strings.Builder
	entries, _ := store.ReadDir(a.root)
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "tmp-") || strings.HasPrefix(name, "replay-") {
			continue
		}
		dir := filepath.Join(a.root, name)
		files, _ := store.ReadDir(dir)
		var newest int64
		var names []string
		for _, f := range files {
			size := int64(0)
			if info, err := os.Lstat(filepath.Join(dir, f.Name())); err == nil {
				size = info.Size()
				if info.ModTime().UnixNano() > newest {
					newest = info.ModTime().UnixNano()
				}
			}
			names = append(names, fmt.Sprintf("%s=%d", f.Name(), size))
		}
		sort.Strings(names)
		fmt.Fprintf(&b, "%s:%d:%s\n", name, newest, strings.Join(names, ","))
	}
	fmt.Fprintf(&b, "looked:%d", looked.UnixNano())
	return b.String()
}

// poll looks at the folders and refreshes if they changed, then looks again
// after the interval.
func (a *around) poll() {
	a.mu.Lock()
	closed, last := a.closed, a.sig
	a.mu.Unlock()
	if closed {
		return
	}
	tabs := a.Tabs()
	a.book.See(tabs, time.Now())
	a.book.Ask(firstTab(tabs), time.Now(), a.Request)
	if a.signature(a.lastLooked()) != last || a.offChanged() {
		a.Refresh()
	}
	a.mu.Lock()
	if !a.closed {
		a.timer = a.clock.AfterFunc(a.interval, a.poll)
	}
	a.mu.Unlock()
}

// firstTab is the id of the first tab in the bar, "" with none.
func firstTab(tabs map[string]tabRecord) string {
	var first tabRecord
	for _, t := range tabs {
		if first.ID == "" || lowerTab(t, first) {
			first = t
		}
	}
	return first.ID
}

// Off is why each session with a decision in every waiting doesn't count.
func (a *around) Off(every []store.Located) map[string]string {
	a.mu.Lock()
	listed := a.listed
	a.mu.Unlock()
	if !listed {
		return nil
	}
	return a.book.Off(every, a.Tabs(), time.Now())
}

// offChanged is whether a session has begun or stopped counting since the last
// round with no file or tab changing: a day has passed since its tab closed.
func (a *around) offChanged() bool {
	a.mu.Lock()
	every, ok, off := a.last.every, a.last.ok, a.off
	a.mu.Unlock()
	return ok && !maps.Equal(a.Off(every), off)
}

// barOrder is t's place in the whole bar, 0 outside it: its order, or its
// number from an older InOut that sends no order (there the number was the
// whole-bar position).
func barOrder(t tabRecord) int {
	if t.Order > 0 {
		return t.Order
	}
	return t.Number
}

// lowerTab is whether a comes before b in the bar. Tabs outside the bar
// come last, and the id settles a tie.
func lowerTab(a, b tabRecord) bool {
	oa, ob := barOrder(a), barOrder(b)
	if (oa > 0) != (ob > 0) {
		return oa > 0
	}
	if oa != ob {
		return oa < ob
	}
	return a.ID < b.ID
}

// counts is what waits on one tab.
type counts struct {
	waiting, ready, held int
	blocking             []blocker
}

// blocker is one decision a session is blocked on, as InOut's card for it has it.
type blocker struct {
	ID    string `json:"id"` // "<store folder>/d4"
	Title string `json:"title"`

	made string
}

// Refresh works out what waits for the user and changes the slots that are out of
// date. While a send is held it asks to run again in a second, so the
// countdown ticks. It calls InOut, so not from the read loop.
func (a *around) Refresh() {
	start := time.Now()
	a.refresh(true)
	log.Printf("around: refresh took %s", time.Since(start))
}

// refresh is Refresh, and tells the panes only when notify is set or the
// store has changed: the countdown's own redraw doesn't otherwise, as it
// would make them re-read every decision each second.
func (a *around) refresh(notify bool) {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	defer a.schedule()
	looked := a.lastLooked()
	sig := a.signature(looked)
	a.mu.Lock()
	// The poll won't see a change this round has already taken in.
	notify = notify || a.sig != sig
	a.sig = sig
	unlisted := a.unlisted
	a.mu.Unlock()
	if notify && a.changed != nil {
		defer a.changed()
	}
	if unlisted {
		if err := a.list(); errors.Is(err, deliver.ErrNoAnswer) {
			a.retry()
			return
		}
	}
	every, unreadable, err := a.every()
	if err != nil {
		log.Printf("around: %v", err)
		return
	}
	a.mu.Lock()
	holds := a.holds
	a.mu.Unlock()
	// Read once, so the countdown and what it leaves out agree.
	running := runningHolds(holds)
	held := heldKeys(running)
	off := a.Off(every)
	a.mu.Lock()
	a.off = off
	a.last.every, a.last.unreadable, a.last.sig, a.last.ok = every, unreadable, sig, true
	// A session open in two tabs (a resume) belongs to the one earlier in
	// the bar.
	bySession := map[string]string{}
	for id, t := range a.tabs {
		if t.Session == "" {
			continue
		}
		if cur, ok := bySession[t.Session]; ok && !lowerTab(t, a.tabs[cur]) {
			continue
		}
		bySession[t.Session] = id
	}
	per := map[string]*counts{}
	of := func(tab string) *counts {
		if per[tab] == nil {
			per[tab] = &counts{}
		}
		return per[tab]
	}
	waiting, hard := 0, 0
	now := time.Now()
	for _, l := range every {
		d := l.Decision
		tab, hasTab := bySession[d.Session]
		hasTab = hasTab && d.Session != ""
		if countsForUser(d, hasTab, off[d.Session], now) {
			waiting++
			if d.Impact == "hard-to-undo" || d.Impact == "leaves-machine" {
				hard++
			}
			if hasTab {
				of(tab).waiting++
				if d.Waiting == "blocked" {
					c := of(tab)
					c.blocking = append(c.blocking, blocker{l.Repo + "/" + d.ID, d.Title, d.CreatedAt})
				}
			}
		}
		if d.HeldFor != nil {
			of(d.HeldFor.Tab).held++
		} else if readyToSend(d) && !held[filepath.Join(a.root, l.Repo)+"/"+d.ID] {
			// A held answer's countdown says where it is, so it isn't
			// "not sent" too.
			if tab, ok := bySession[d.Session]; ok && d.Session != "" {
				of(tab).ready++
			}
		}
	}
	var bar []tabRecord
	for _, t := range a.tabs {
		if barOrder(t) > 0 {
			bar = append(bar, t)
		}
	}
	labels := map[string]string{}
	for id, t := range a.tabs {
		labels[id] = tabLabel(t)
	}
	a.mu.Unlock()
	sort.Slice(bar, func(i, j int) bool { return lowerTab(bar[i], bar[j]) })

	for _, t := range bar {
		c := per[t.ID]
		if c == nil {
			c = &counts{}
		}
		text, style := Badge(c.waiting, c.held)
		if !a.decorate(t.ID, "tab.badge", text, style, "") {
			a.retry()
			return
		}
		// The count itself is on the top bar and the badges, so the strip
		// only says what is still to send.
		strip := Strip(stripCounts{ready: c.ready, queued: c.held})
		stripStyle := "muted"
		if c.ready > 0 {
			stripStyle = "needs-you"
		}
		for _, h := range running { // newest first
			// A hold for this session is already shown in its own strip.
			if h.Owner == t.ID && (h.Session == "" || h.Session != t.Session || h.Tab != t.ID) {
				strip, stripStyle = HoldStrip(h, labels[h.Tab], a.clock.Now(), a.stillFor(h.ID)), "needs-you"
				break
			}
		}
		if !a.decorate(t.ID, "strip", strip, stripStyle, "") || !a.attend(t.ID, c.blocking) {
			a.retry()
			return
		}
	}
	news := len(calls.Since(every, looked, ""))
	style := "muted"
	if waiting > 0 {
		style = "needs-you"
	}
	if !a.decorate("", "topbar", TopBar(waiting, news), style, topBarCommand) {
		a.retry()
	}
}

// retry asks for another round in a while, once, after InOut didn't answer
// a call. The round stops there: each further call would wait callWait too,
// so a round over many tabs would hold up the next for minutes.
func (a *around) retry() {
	log.Printf("around: InOut didn't answer, so the rest of this round waits %s", retryAfter)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.again != nil {
		return
	}
	a.again = a.clock.AfterFunc(retryAfter, func() {
		a.mu.Lock()
		a.again = nil
		a.mu.Unlock()
		a.refresh(false)
	})
}

// Last is around's last read of every decision and how many files couldn't
// be read, when the store folders haven't changed since (as of the user's last
// look at the calls, looked), so the panes needn't read them again.
func (a *around) Last(looked time.Time) ([]store.Located, int, bool) {
	sig := a.signature(looked)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.last.ok || a.last.sig != sig {
		return nil, 0, false
	}
	return a.last.every, a.last.unreadable, true
}

// unknown is what a slot is taken to show after a call InOut didn't answer:
// it may have happened or not, so whatever is wanted next is sent.
const unknown = "\x00unknown"

// decorate sets a slot, unless it already shows that. It is false when InOut
// didn't answer.
func (a *around) decorate(tab, slot, text, style, command string) bool {
	key := tab + "|" + slot
	want := text + "|" + style + "|" + command
	if text == "" {
		want = ""
	}
	a.mu.Lock()
	same := a.set[key] == want
	a.mu.Unlock()
	if same {
		return true
	}
	params := map[string]any{"slot": slot, "text": text, "style": style}
	if tab != "" {
		params["tab"] = tab
	}
	if command != "" {
		params["command"] = command
	}
	err := a.host.Call("tab/decorate", params, nil)
	if errors.Is(err, deliver.ErrNoAnswer) {
		log.Printf("around: %s on %q: %v", slot, tab, err)
		a.mu.Lock()
		a.set[key] = unknown
		a.mu.Unlock()
		return false
	}
	if err != nil {
		// InOut refused (a tab that isn't in the bar, say): asking again
		// would get the same answer.
		log.Printf("around: %s on %q: %v", slot, tab, err)
	}
	a.mu.Lock()
	a.set[key] = want
	a.mu.Unlock()
	return true
}

// attend sets the plugin's own attention on a tab while blocking decisions
// wait on the user there, saying which, oldest first, and clears it when none do. It is the plugin's own source
// in InOut: it never touches a flag the agent or another plugin set. It is
// false when InOut didn't answer.
func (a *around) attend(tab string, blocking []blocker) bool {
	params := map[string]any{"tab": tab, "text": "", "mark": "◆"}
	want := ""
	if n := len(blocking); n > 0 {
		params["text"] = "blocked on a decision"
		if n > 1 {
			params["text"] = "blocked on " + strconv.Itoa(n) + " decisions"
		}
		slices.SortStableFunc(blocking, func(a, b blocker) int { return strings.Compare(a.made, b.made) })
		params["about"] = blocking
		want = fmt.Sprintf("%q", blocking)
	}
	key := tab + "|attention"
	a.mu.Lock()
	same := a.set[key] == want
	a.mu.Unlock()
	if same {
		return true
	}
	err := a.host.Call("tab/attention", params, nil)
	if errors.Is(err, deliver.ErrNoAnswer) {
		log.Printf("around: attention on %q: %v", tab, err)
		a.mu.Lock()
		a.set[key] = unknown
		a.mu.Unlock()
		return false
	}
	if err != nil {
		log.Printf("around: attention on %q: %v", tab, err)
	}
	a.mu.Lock()
	a.set[key] = want
	a.mu.Unlock()
	return true
}

// schedule asks for another Refresh in a second while any send is held,
// with at most one such ask pending.
func (a *around) schedule() {
	a.mu.Lock()
	holds := a.holds
	a.mu.Unlock()
	if len(runningHolds(holds)) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.tick != nil {
		return
	}
	a.tick = a.clock.AfterFunc(tickEvery, func() {
		a.mu.Lock()
		a.tick = nil
		a.mu.Unlock()
		a.refresh(false)
	})
}
