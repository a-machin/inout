package server

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// atALimit has tab id's Claude stop at a usage limit that resets when says.
func atALimit(t *testing.T, srv *Server, ts *Tabs, id, when string) {
	t.Helper()
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "StopFailure", SessionID: ts.Get(id).Record.Claude.ID,
		Error: "rate_limit", LastMessage: "You've hit your 5-hour limit · resets " + when})
}

// lifted has the limit tab id stopped at lift that long ago.
func lifted(ts *Tabs, id string, ago time.Duration) {
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Lifts = time.Now().Add(-ago)
		r.Claude = &c
		return true
	})
}

// Sessions stopped at one usage limit are told of once between them, with
// when it lifts. One that lifts later is another. Each is still posted to its
// main agent, who isn't told to start one that starts itself.
func TestALimitIsToldOnce(t *testing.T) {
	waitStopsAll(t, 400*time.Millisecond)
	srv, ts, dir := forumServer(t)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	n := &notified{}
	srv.notify = n.notify
	_, out := sessionTab(t, ts, dir, "main", claude.Done)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	names := func() (of []string) {
		for _, e := range srv.history.list() {
			if e.Kind == protocol.NotifyLimit || e.Kind == protocol.NotifyStopped {
				of = append(of, e.Text)
			}
		}
		return of
	}
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("3:04pm") }
	first, later := at(2*time.Hour), at(5*time.Hour)
	atALimit(t, srv, ts, one, first+" (UTC)")
	atALimit(t, srv, ts, two, first+" (UTC)")
	var got []string
	eventually(t, busy, "the notification", func() bool { got = append(got, n.take()...); return len(got) > 0 })
	want := "InOut: Usage limit until " + first + ": 2 sessions stopped so far. They should carry on by themselves then"
	if !slices.Equal(got, []string{want}) {
		t.Fatalf("told %q, want %q", got, want)
	}
	entry := "Usage limit until " + first + ", so sessions are stopping"
	if e := names(); !slices.Equal(e, []string{entry}) {
		t.Fatalf("the history has %q", e)
	}
	eventually(t, busy, "both posts", func() bool { return len(forumPosts(t)) == 2 })
	if p := forumPosts(t)[0].Text; !strings.Contains(p, "It should carry on by itself when the limit lifts. If it's still stopped ten minutes after, start it again") || typed(out) != "" {
		t.Errorf("main has %q, and was typed %q", p, typed(out))
	}
	atALimit(t, srv, ts, two, later+" (UTC)")
	eventually(t, busy, "the second notification", func() bool { got = n.take(); return len(got) > 0 })
	// A session on another login that works meanwhile doesn't end the limit.
	hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: "go"})
	hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "PreToolUse", SessionID: "s-1B1", ToolName: "Bash"})
	atALimit(t, srv, ts, one, first+" (UTC)")
	if len(got) != 1 || !strings.Contains(got[0], "until "+later+": 1 session stopped") || len(names()) != 2 {
		t.Errorf("the later limit told %q, the history has %q", got, names())
	}
}

// Only a session still stopped well after its limit lifted is carried on:
// the others start by themselves.
func TestCarryOnAfterALimit(t *testing.T) {
	waitStopsAll(t, time.Hour)
	srv, ts, dir := forumServer(t)
	outs := map[string]string{}
	stop := func(key string, ago time.Duration) string {
		id, out := sessionTab(t, ts, dir, key, claude.Working)
		atALimit(t, srv, ts, id, "9pm (UTC)")
		lifted(ts, id, ago)
		outs[key] = out
		return id
	}
	first := stop("1B1", time.Hour)
	stop("1C1", time.Minute) // it may be about to
	stop("1D1", -time.Hour)
	unknown := stop("1E1", 0)
	ts.update(unknown, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Lifts = time.Time{}
		r.Claude = &c
		return true
	})
	if got := srv.carryOnStopped(); got != "Carrying on 1 session" {
		t.Fatalf("it says %q", got)
	}
	eventually(t, busy, "carry on", func() bool { return typed(outs["1B1"]) == "carry on\n" })
	if ts.isHis(first, "carry on") {
		t.Error("it's taken for a message of the user's")
	}
	if s := typed(outs["1C1"]) + typed(outs["1D1"]) + typed(outs["1E1"]); s != "" {
		t.Errorf("typed %q into the others", s)
	}
}

// One left out is named so that it can be found: with its project when
// another has its name, and its number when that's in the same project.
func TestCarryOnNamesTheOneLeftOut(t *testing.T) {
	waitStopsAll(t, time.Hour)
	srv, ts, dir := forumServer(t)
	half, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	signOut(t, srv, ts, half)
	srv.keyTyped(half, uv.Key{Code: 'd', Text: "d"})
	name := func(id, name, project string) {
		ts.update(id, func(r *store.TabRecord) bool { r.Name, r.ProjectID = name, project; return true })
	}
	project := ts.Get(half).Record.ProjectID
	title := cmp.Or(srv.projectName(project), project)
	why := ": it has something typed and not sent"
	for _, c := range []struct{ other, in, want string }{
		{"shell", project, "claude"},
		{"claude", "", "claude in " + title},
		{"claude", project, "claude, tab " + srv.numberOf(half) + " in " + title},
	} {
		name(half, "claude", project)
		name(other, c.other, c.in)
		if got := srv.carryOnStopped(); got != "None carried on. Not "+c.want+why {
			t.Errorf("with %q in %q it says %q, want %q", c.other, c.in, got, c.want)
		}
	}
}

// A notification that was on its way when the server stopped comes from the
// next one, and only from that one.
func TestToldAfterAServerRestart(t *testing.T) {
	waitStopsAll(t, 700*time.Millisecond)
	srv, ts, n, id, _ := notifyServer(t, true)
	stop := func(why string) {
		ts.update(id, func(r *store.TabRecord) bool {
			r.Claude = &claude.Session{ID: "s0", State: claude.Error, Stopped: why, Since: srv.signOut.began.Add(-time.Second)}
			return true
		})
	}
	for kind, c := range map[string]struct{ why, want string }{
		protocol.NotifySignedOut: {claude.SignedOut, "InOut: Signed out: 1 session stopped so far. Type /login in one, then \"Carry on stopped sessions\" in the palette"},
		protocol.NotifyLimit:     {"usage limit until 9pm", "InOut: Usage limit until 9pm: 1 session stopped so far. They should carry on by themselves when it lifts"},
	} {
		writeTelling(kind, []string{c.why})
		srv.tellNoted()
		srv.signOut.mu.Lock()
		srv.readBefore(&srv.signOut) // a hook before the tabs are back
		srv.signOut.mu.Unlock()
		stop(c.why)
		var got []string
		eventually(t, busy, "the notification", func() bool { got = append(got, n.take()...); return len(got) > 0 })
		if !slices.Equal(got, []string{c.want}) {
			t.Errorf("told %q, want %q", got, c.want)
		}
		if _, err := os.Stat(paths.Telling(kind)); !os.IsNotExist(err) {
			t.Errorf("%s is still noted: %v", kind, err)
		}
	}
	srv.tellNoted()
	time.Sleep(2 * stopsAllWait)
	if got := n.take(); len(got) != 0 {
		t.Errorf("with nothing noted it told %q", got)
	}
}

// The note is there while a notification is on its way.
func TestANotificationOnItsWayIsNoted(t *testing.T) {
	waitStopsAll(t, 600*time.Millisecond)
	srv, ts, _, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "boil the kettle"})
	mustTake(t, ts, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "authentication_failed"})
	_ = srv
	there := func() bool { _, err := os.Stat(paths.Telling(protocol.NotifySignedOut)); return err == nil }
	if !there() {
		t.Fatal("it isn't noted")
	}
	eventually(t, busy, "the note to go", func() bool { return !there() })
}

// Two limits reached within the half minute are both told of, the one that
// lifts first after the other too, and both come from the next server.
func TestTwoLimitsAtOnce(t *testing.T) {
	waitStopsAll(t, 700*time.Millisecond)
	srv, ts, dir := forumServer(t)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	n := &notified{}
	srv.notify = n.notify
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("3:04pm") }
	weekly, hours := at(6*time.Hour), at(2*time.Hour)
	want := []string{}
	for _, when := range []string{weekly, hours} {
		want = append(want, "InOut: Usage limit until "+when+": 1 session stopped so far. They should carry on by themselves then")
	}
	slices.Sort(want)
	both := func(what string) {
		t.Helper()
		var got []string
		eventually(t, busy, what, func() bool { got = append(got, n.take()...); return len(got) >= 2 })
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	atALimit(t, srv, ts, one, weekly+" (UTC)")
	atALimit(t, srv, ts, two, hours+" (UTC)")
	noted, err := os.ReadFile(paths.Telling(protocol.NotifyLimit))
	if err != nil {
		t.Fatal(err)
	}
	both("both notifications")

	if err := os.WriteFile(paths.Telling(protocol.NotifyLimit), noted, 0o600); err != nil {
		t.Fatal(err)
	}
	srv.limit.mu.Lock()
	srv.limit.causes, srv.limit.read, srv.limit.began = nil, false, time.Now()
	srv.limit.mu.Unlock()
	srv.tellNoted()
	both("both from the next server")
}
