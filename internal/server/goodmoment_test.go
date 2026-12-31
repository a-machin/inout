package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// momentClock runs a moments through made-up time, a look every momentEvery.
type momentClock struct {
	m   moments
	at  time.Time
	now momentFacts
	// said is how often the line came up.
	said int
}

func newMomentClock() *momentClock {
	at := time.Date(2026, 12, 30, 9, 40, 0, 0, time.Local)
	return &momentClock{at: at, now: momentFacts{on: true, window: true, working: true, used: at}}
}

func (c *momentClock) run(d time.Duration) {
	for end := c.at.Add(d); c.at.Before(end); {
		c.at = c.at.Add(momentEvery)
		was := c.m.up
		c.m.look(c.at, c.now)
		if c.m.up && !was {
			c.said++
		}
	}
}

// busy is d with a key pressed every so often, which ends as the last one is.
func (c *momentClock) busy(d time.Duration) {
	for end := c.at.Add(d); c.at.Before(end); {
		c.now.used = c.at
		c.run(time.Minute)
	}
}

func TestAGoodMomentToGetUp(t *testing.T) {
	c := newMomentClock()
	c.busy(momentQuiet + 5*time.Minute)
	if c.said != 0 {
		t.Fatal("it came up while the user was typing")
	}
	c.run(momentStill)
	if c.said != 1 || !c.m.up {
		t.Fatalf("it came up %d times once they stopped, want once", c.said)
	}
	if got := c.at.Sub(c.m.busy); got < momentQuiet {
		t.Errorf("it says nothing has needed them for %v", got)
	}
}

func TestAGoodMomentIsHeldBack(t *testing.T) {
	for name, change := range map[string]func(*momentClock){
		"it's turned off":              func(c *momentClock) { c.now.on = false },
		"no window is open":            func(c *momentClock) { c.now.window = false },
		"nothing is working":           func(c *momentClock) { c.now.working = false },
		"a session needs them":         func(c *momentClock) { c.now.needs = true },
		"a session answers them":       func(c *momentClock) { c.now.answering = true },
		"it's stopped for today":       func(c *momentClock) { c.m.stop(c.at) },
		"it said so 50 minutes ago":    func(c *momentClock) { c.m.saved.Said = c.at.Add(-50 * time.Minute).Unix() },
		"they left half an hour ago":   func(c *momentClock) { c.now.used = c.at.Add(-momentGone) },
		"one asked a few minutes back": func(c *momentClock) { c.m.busy = c.at.Add(-5 * time.Minute) },
	} {
		c := newMomentClock()
		c.busy(time.Hour)
		change(c)
		c.run(momentStill + time.Minute)
		if c.said != 0 {
			t.Errorf("%s, and it came up", name)
		}
	}
}

func TestAGoodMomentComesOnceAnHourAtMost(t *testing.T) {
	c := newMomentClock()
	for range 8 * 6 { // eight hours of five minutes typing and five not
		c.busy(5 * time.Minute)
		c.run(5 * time.Minute)
	}
	if c.said < 6 || c.said > 8 {
		t.Errorf("it came up %d times in eight hours", c.said)
	}
}

func TestAGoodMomentGoes(t *testing.T) {
	up := func() *momentClock {
		c := newMomentClock()
		c.busy(time.Hour)
		c.run(momentStill)
		if !c.m.up {
			t.Fatal("it isn't up")
		}
		return c
	}
	for name, change := range map[string]func(*momentClock){
		"a key":                  func(c *momentClock) { c.now.used = c.at },
		"a session needing them": func(c *momentClock) { c.now.needs = true },
		"nothing working":        func(c *momentClock) { c.now.working = false },
		"stopping it":            func(c *momentClock) { c.m.stop(c.at) },
		"turning it off":         func(c *momentClock) { c.now.on = false },
	} {
		c := up()
		change(c)
		if c.run(momentEvery); c.m.up {
			t.Errorf("it's still up after %s", name)
		}
	}
	c := up()
	if c.run(momentStays + momentEvery); c.m.up {
		t.Error("it's still up long after")
	}
}

// Somebody just back from a break doesn't need to be told to take one.
func TestNoGoodMomentJustAfterABreak(t *testing.T) {
	c := newMomentClock()
	c.busy(time.Hour)
	c.m.saved.Said = c.at.Unix()
	c.run(2 * time.Hour)
	c.busy(20 * time.Minute)
	if c.run(momentLate); c.said != 0 {
		t.Fatal("it came up twenty minutes after they came back")
	}
	c.busy(10 * time.Minute)
	if c.run(momentStill); c.said != 1 {
		t.Errorf("it came up %d times after half an hour back, want once", c.said)
	}
}

// Somebody who has got up isn't told to, and doesn't come back to the line.
func TestNoGoodMomentForSomebodyWhoHasGone(t *testing.T) {
	c := newMomentClock()
	c.busy(momentQuiet - 15*time.Minute)
	c.run(25 * time.Minute) // the quiet is long enough while they're out
	if c.said != 0 {
		t.Fatal("it came up with nobody there")
	}
	c.busy(5 * time.Minute)
	if c.run(momentLate); c.said != 0 {
		t.Error("it came up just after they were back")
	}
	c = newMomentClock()
	c.busy(time.Hour)
	c.at = c.at.Add(20 * time.Minute) // the lid was shut
	if c.run(time.Minute); c.said != 0 {
		t.Error("it came up as the computer woke")
	}
}

func TestStoppedForTodayLastsTheNight(t *testing.T) {
	day := time.Date(2026, 12, 30, 23, 50, 0, 0, time.Local)
	var m moments
	m.stop(day)
	if !m.stopped(day.Add(3*time.Hour)) || m.stopped(day.Add(9*time.Hour)) {
		t.Error("stopped at 23:50, it should stay so at 2:50 and not at 8:50")
	}
}

// What it goes by over a restart is read back, and a file that can't be read is
// as if it had just been said.
func TestGoodMomentsAreKept(t *testing.T) {
	setup(t)
	at := time.Now()
	var m moments
	m.saved.Said = at.Unix()
	m.stop(at)
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	var again moments
	again.load(at)
	if again.saved != m.saved {
		t.Errorf("%+v came back as %+v", m.saved, again.saved)
	}
	must(t, os.WriteFile(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "good-moment.json"), []byte("{"), 0o600))
	var broken moments
	broken.load(at)
	if broken.saved.Said != at.Unix() || !broken.stopped(at) {
		t.Error("with a file it can't read it may come up today")
	}
}

func TestWhatNeedsTheUserForAGoodMoment(t *testing.T) {
	for name, c := range map[string]struct {
		tab  protocol.TabInfo
		need bool
	}{
		"at work":                 {protocol.TabInfo{State: "working"}, false},
		"finished":                {protocol.TabInfo{State: "done"}, false},
		"asking":                  {protocol.TabInfo{State: "needs_you"}, true},
		"stopped":                 {protocol.TabInfo{State: "error"}, true},
		"flagged":                 {protocol.TabInfo{State: "working", Look: "which form?"}, true},
		"asked in chat":           {protocol.TabInfo{State: "done", AskedAt: 1}, true},
		"called by a plugin":      {protocol.TabInfo{Attention: []protocol.Attention{{Source: "decisions"}}}, true},
		"an open decision":        {protocol.TabInfo{Decorations: []protocol.Decoration{{Plugin: "decisions", Text: "◆2"}}}, true},
		"stuck, with its card up": {protocol.TabInfo{State: "working", Stuck: &protocol.Stuck{}}, true},
		"no open decisions":       {protocol.TabInfo{Decorations: []protocol.Decoration{{Plugin: "decisions", Text: "◆0"}}}, false},
		"held until they say":     {protocol.TabInfo{Waits: []protocol.Wait{{Ended: true, Held: true}}}, true},
		"waiting for something":   {protocol.TabInfo{Waits: []protocol.Wait{{What: "main"}}}, false},
		"another plugin's number": {protocol.TabInfo{Decorations: []protocol.Decoration{{Plugin: "tally", Text: "2"}}}, false},
	} {
		if got := tabNeedsUser(c.tab); got != c.need {
			t.Errorf("%s: needs the user %v", name, got)
		}
	}
}

// A turn is the user's from their message to its end, whatever else is said in
// it, and one InOut or an agent started isn't.
func TestWhoseTurnItIs(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "form")
	id := ids["form"]
	withSession(ts, id, "s1")
	says := func(prompt string) { srv.points(id, claude.Event{Name: "UserPromptSubmit", Prompt: prompt}, false) }
	ts.typedFor(id, "New post in the Recipe app forum, please read it")
	says("New post in the Recipe app forum, please read it")
	if ts.usersTurn(id) {
		t.Error("a post InOut typed counts as the user's")
	}
	srv.points(id, claude.Event{Name: "Stop"}, false)
	says("make the form wider")
	ts.typedFor(id, "New post in the Recipe app forum, please read it")
	says("New post in the Recipe app forum, please read it")
	if !ts.usersTurn(id) {
		t.Error("the user's own message doesn't count once a post has come")
	}
	srv.points(id, claude.Event{Name: "Stop"}, false)
	says("<task-notification>a test run ended</task-notification>")
	if ts.usersTurn(id) {
		t.Error("the turn after the user's still counts as theirs")
	}
	says("/tidy the form")
	if !ts.usersTurn(id) {
		t.Error("a command of the user's doesn't count")
	}
	srv.points(id, claude.Event{Name: "Interrupt"}, false)
	if !ts.usersTurn(id) {
		t.Error("one sent before esc doesn't count")
	}
	says("carry on")
	srv.points(id, claude.Event{Name: "Stop", Running: 2}, false)
	if ts.usersTurn(id) {
		t.Error("it has replied, and still counts for what it left running")
	}
	says("<task-notification>the two agents ended</task-notification>")
	if !ts.usersTurn(id) {
		t.Error("what it said it would come back to doesn't count once it does")
	}
	srv.points(id, claude.Event{Name: "Stop"}, false)
	says("<p>why is this bold?</p>")
	if !ts.usersTurn(id) {
		t.Error("something pasted that starts with a tag doesn't count")
	}
	srv.points(id, claude.Event{Name: "Stop"}, false)
	says("Another Claude session sent a message: the review is done")
	if ts.usersTurn(id) {
		t.Error("another session's message counts as the user's")
	}
	ts.typedFor(id, "/compact")
	says("/compact")
	if ts.usersTurn(id) {
		t.Error("a command InOut typed counts as the user's")
	}
	if says("/compact"); !ts.usersTurn(id) {
		t.Error("the same command from the user doesn't count")
	}
}

// A session at work is no reason to say anything while the user's own message is
// what it's on, or while nobody knows whose it is.
func TestWhatALookGoesBy(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "form")
	id := ids["form"]
	withSession(ts, id, "s1")
	srv.moments.started = time.Now().Add(-time.Hour)
	at := func(since time.Time) {
		ts.update(id, func(r *store.TabRecord) bool {
			r.Claude = &claude.Session{ID: "s1", State: claude.Working, Since: since}
			return true
		})
	}
	at(time.Now().Add(-2 * time.Hour))
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.working || !f.answering || f.needs {
		t.Errorf("on a turn from before the server started: %+v", f)
	}
	at(time.Now().Add(-time.Minute))
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.answering {
		t.Errorf("on a turn no prompt started: %+v", f)
	}
	srv.points(id, claude.Event{Name: "UserPromptSubmit", Prompt: "<task-notification>done</task-notification>"}, false)
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.working || f.answering || f.needs {
		t.Errorf("on a turn of its own: %+v", f)
	}
	srv.points(id, claude.Event{Name: "UserPromptSubmit", Prompt: "make the form wider"}, false)
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.answering {
		t.Errorf("on the user's message: %+v", f)
	}
	list := srv.tabsMessage(ts.List())
	list.Tabs[0].Background = 1
	if f := srv.momentFrom(list); f.working {
		t.Errorf("with its turn over and a server left running: %+v", f)
	}
	list.Topbar = []protocol.Decoration{{Plugin: "decisions", Text: "◆3"}}
	if f := srv.momentFrom(list); !f.needs {
		t.Errorf("with a decision open from a session that has closed: %+v", f)
	}
	ts.flagLook(id, "which form?", false)
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.needs {
		t.Errorf("flagged: %+v", f)
	}
}

// One look from end to end: a window is told, a restart remembers, and stopping
// it reaches the file and takes the line away.
func TestAGoodMomentReachesTheWindow(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "form")
	id := ids["form"]
	withSession(ts, id, "s1")
	w := splitsWindow(t, srv)
	on := ts.cfg()
	on.GoodMoments = true
	ts.setSettings(on)
	at := time.Now()
	clock := func(now time.Time) { srv.mu.Lock(); srv.clock = func() time.Time { return now }; srv.mu.Unlock() }
	srv.moments.started = at.Add(-2 * time.Hour)
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s1", State: claude.Working, Since: at.Add(-time.Hour)}
		return true
	})
	srv.points(id, claude.Event{Name: "UserPromptSubmit", Prompt: "<task-notification>done</task-notification>"}, false)
	told := func() (out []*protocol.Moment) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, m := range w.queue {
			if m.Type == protocol.TypeGoodMoment {
				out = append(out, m.Moment)
			}
		}
		w.queue = nil
		return out
	}
	quiet := func() {
		srv.moments.moments = moments{busy: at.Add(-momentQuiet), used: at.Add(-momentStill)}
		srv.away.used(at.Add(-momentStill).Unix())
		clock(at)
	}
	quiet()
	srv.lookForMoment()
	if got := told(); len(got) != 1 || got[0] == nil || got[0].Since != at.Add(-momentQuiet).Unix() {
		t.Fatalf("the window was told %+v", got)
	}
	var kept moments
	if kept.load(at); kept.saved.Said != at.Unix() {
		t.Error("when it was said isn't kept")
	}
	w.handle(protocol.Message{Type: protocol.TypeGoodMoment})
	eventually(t, 5*time.Second, "the stop to be kept", func() bool {
		var kept moments
		kept.load(at)
		return kept.stopped(at)
	})
	eventually(t, 5*time.Second, "the window to be told it's over", func() bool {
		got := told()
		return len(got) == 1 && got[0] == nil
	})

	for name, change := range map[string]func() (back func()){
		"the setting off": func() func() {
			set := ts.cfg()
			set.GoodMoments = false
			ts.setSettings(set)
			return func() { set.GoodMoments = true; ts.setSettings(set) }
		},
		"no window": func() func() {
			srv.mu.Lock()
			delete(srv.clients, w)
			srv.mu.Unlock()
			return func() { srv.mu.Lock(); srv.clients[w] = true; srv.mu.Unlock() }
		},
		"a question on screen": func() func() {
			srv.askMu.Lock()
			srv.asks = map[string]*asked{"q": {stays: true}}
			srv.askMu.Unlock()
			return func() { srv.askMu.Lock(); srv.asks = nil; srv.askMu.Unlock() }
		},
	} {
		quiet()
		back := change()
		srv.lookForMoment()
		up := srv.moments.up
		back()
		if up {
			t.Errorf("it came up with %s", name)
		}
	}

	// What it costs, whole, with 40 more tabs.
	for range 40 {
		_, err := ts.New("command", os.TempDir(), "till", []string{"sleep", "60"})
		must(t, err)
	}
	from := time.Now()
	const looks = 200
	for range looks {
		srv.momentNow()
	}
	took := time.Since(from) / looks
	t.Logf("a look with 41 tabs takes %v", took)
	if took > 10*time.Millisecond { // it's to be under 1ms, on a computer with nothing else to do
		t.Errorf("a look with 41 tabs takes %v", took)
	}
}
