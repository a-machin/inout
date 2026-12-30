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
	c.busy(10 * time.Minute)
	if c.run(10 * time.Minute); c.said != 0 {
		t.Fatal("it came up ten minutes after they came back")
	}
	c.busy(20 * time.Minute)
	if c.run(momentStill); c.said != 1 {
		t.Errorf("it came up %d times after half an hour back, want once", c.said)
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
	if broken.saved.Said != at.Unix() {
		t.Error("with a file it can't read it may come up at once")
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
	if ts.usersTurn(id) {
		t.Error("it's still the user's turn once it has ended")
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
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.working || f.answering || f.needs {
		t.Errorf("on a turn of its own: %+v", f)
	}
	srv.points(id, claude.Event{Name: "UserPromptSubmit", Prompt: "make the form wider"}, false)
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.answering {
		t.Errorf("on the user's message: %+v", f)
	}
	ts.flagLook(id, "which form?", false)
	if f := srv.momentFrom(srv.tabsMessage(ts.List())); !f.needs {
		t.Errorf("flagged: %+v", f)
	}
}

func BenchmarkGoodMomentLook(b *testing.B) {
	list := protocol.Message{}
	for i := range 40 {
		list.Tabs = append(list.Tabs, protocol.TabInfo{ID: string(rune('a' + i)), State: "done", Decorations: []protocol.Decoration{{Text: "◆0"}, {Text: "main"}}})
	}
	s := newServer(NewTabs(testSettings), "test")
	defer s.close()
	for b.Loop() {
		s.momentFrom(list)
	}
}
