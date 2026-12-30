package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

func giveUsage(srv *Server, week float64, resets time.Time) string {
	raw, _ := json.Marshal(weekUsage{Week: week, Resets: resets.Unix()})
	return srv.call(protocol.Message{Type: protocol.TypeCall, Op: "usage", Args: raw}).Error
}

func TestTheWeeksUsage(t *testing.T) {
	srv, _, _ := forumServer(t)
	if _, why := srv.usageNow(); why == "" {
		t.Error("with none given it knows")
	}
	resets := time.Now().Add(48 * time.Hour)
	want := func(week float64) {
		t.Helper()
		if u, why := srv.usageNow(); u.Week != week || why != "" {
			t.Errorf("it's %v, %q, want %v", u.Week, why, week)
		}
	}
	if fail := giveUsage(srv, 83, resets); fail != "" {
		t.Fatal(fail)
	}
	want(83)
	giveUsage(srv, 60, resets) // a session that has sat idle
	want(83)
	giveUsage(srv, 85.5, resets)
	want(85.5)
	for _, bad := range []struct {
		week   float64
		resets time.Time
	}{{-1, resets}, {101, resets}, {50, time.Now().Add(-time.Hour)}, {50, time.Now().Add(30 * 24 * time.Hour)}} {
		if giveUsage(srv, bad.week, bad.resets) == "" {
			t.Errorf("it took %+v", bad)
		}
	}
	want(85.5)
	eventually(t, busy, "it to be saved", func() bool {
		var next Server
		next.loadUsage()
		return next.usage.last.Week == 85.5
	})
	// A new week starts again from less.
	then := resets.Add(time.Hour)
	srv.setClock(func() time.Time { return then })
	if _, why := srv.usageNow(); why == "" {
		t.Error("last week's figure counts in the new one")
	}
	giveUsage(srv, 2, then.Add(6*24*time.Hour))
	want(2)
}

// Signed in to another account, whose week ends sooner, the figure is the new
// account's from the first reply on. One still sat idle on the old account, or
// two accounts in use at once, don't take it back.
func TestAnotherAccountsWeek(t *testing.T) {
	srv, _, _ := forumServer(t)
	give := func(tab string, week float64, resets time.Time) {
		t.Helper()
		raw, _ := json.Marshal(weekUsage{Week: week, Resets: resets.Unix()})
		if fail := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "usage", Caller: tab, Args: raw}).Error; fail != "" {
			t.Fatal(fail)
		}
	}
	want := func(week float64, when string) {
		t.Helper()
		if u, _ := srv.usageNow(); u.Week != week {
			t.Errorf("%s: it's %v, want %v", when, u.Week, week)
		}
	}
	first, second := time.Now().Add(72*time.Hour), time.Now().Add(24*time.Hour)
	give("login", 90, first)
	give("import", 90, first)
	give("photo", 10, second)
	want(90, "a new tab's first figure, which may be an old one")
	give("login", 11, second)
	want(11, "a session that went over to the other account")
	give("import", 90, first)
	want(11, "an idle one on the first account")
	give("import", 91, first)
	want(11, "one still at work on the first account")
	give("photo", 12, second)
	want(12, "the second account's next")
	give("login", 92, first)
	want(92, "back on the first account")
}
