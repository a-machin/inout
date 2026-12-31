package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// tillIn puts a file in dir, and tourStops is a stop at its line 3.
func tillIn(t *testing.T, dir string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, "till.go"), []byte("package till\n\nfunc Total() int { return 0 }\n"), 0o600))
}

func tourStops(code string) []map[string]any {
	return []map[string]any{{"title": "Adds up", "why": "It didn't.", "file": "till.go", "line": 1, "code": code}}
}

func TestTourIsKeptWhenItsTrue(t *testing.T) {
	srv, ts, id, dir, _ := sessionNotesServer(t)
	tillIn(t, dir)
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Sum() int")}); !strings.Contains(fail, "hasn't that line") || !strings.Contains(fail, "Nothing was kept") {
		t.Fatalf("a line that isn't there: %q", fail)
	}
	if tourOf(ts.Get(id).Record) != nil {
		t.Fatal("kept one it refused")
	}
	if got, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Total() int { return 0 }")}); fail != "" || !strings.HasPrefix(got, "The user can open the tour now: 1 stop, checked in ") {
		t.Fatalf("%q, %q", got, fail)
	}
	secret := tourStops("func Total() int { return 0 }")
	secret[0]["why"] = "The password is hunter2horse"
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": secret}); !strings.Contains(fail, "stop 1's why") {
		t.Errorf("a secret in its words: %q", fail)
	}
	must(t, os.WriteFile(filepath.Join(dir, "sign.go"), []byte("password := \"hunter2horse\"\n"), 0o600))
	secret = tourStops("password := \"hunter2horse\"")
	secret[0]["file"] = "sign.go"
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": secret}); !strings.Contains(fail, "pick another line") {
		t.Errorf("a secret in its line: %q", fail)
	}
	secret[0]["file"] = filepath.Join(t.TempDir(), "till.go")
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": secret}); !strings.Contains(fail, "outside the checkout") {
		t.Errorf("another checkout's file: %q", fail)
	}
	r := ts.Get(id).Record
	if got := tourOf(r); got == nil || got.Stops != 1 || got.Writing || r.Tour.Stops[0].Line != 3 {
		t.Fatalf("%+v, kept %+v", got, r.Tour)
	}
	home := realPath(t, t.TempDir())
	if got, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": home, "stops": tourStops("func Total() int { return 0 }")}); fail != "" || strings.Contains(got, home) {
		t.Errorf("run from another folder: %q, %q", got, fail)
	}
	if closedRecord(r).Tour == nil {
		t.Error("lost when the tab closes")
	}
	r.Tour.Session = "another"
	if tourOf(r) != nil {
		t.Error("another conversation has it")
	}
}

func TestTourIsAskedForOnLowToo(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	srv.spend.Set(spend.Low)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if err := srv.askTour(id); err == nil || srv.tourWouldFail(id) == nil {
		t.Fatal("typed into one that's working")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Error })
	if err := srv.askTour(id); err == nil || !strings.Contains(err.Error(), "part way") {
		t.Fatalf("its work isn't finished: %v", err)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	must(t, srv.tourWouldFail(id))
	ts.update(id, func(r *store.TabRecord) bool { r.Draft = true; return true })
	if err := srv.tourWouldFail(id); err != errHeldDraft {
		t.Errorf("with something typed there: %v", err)
	}
	w := splitsWindow(t, srv)
	w.tour(protocol.Message{Type: protocol.TypeTour, ID: "can", Tab: id, Name: protocol.TourCan})
	w.mu.Lock()
	if !slices.ContainsFunc(w.queue, func(m protocol.Message) bool {
		return m.ID == "can" && strings.HasPrefix(m.Text, "It can't be asked for a tour now: it ")
	}) {
		t.Errorf("the window isn't told why: %+v", w.queue)
	}
	w.mu.Unlock()
	ts.update(id, func(r *store.TabRecord) bool { r.Draft = false; return true })
	must(t, srv.askTour(id))
	eventually(t, 5*time.Second, "it to be typed", func() bool { return strings.Contains(screenOf(ts, id), "The user would like a tour") })
	if ts.Get(id).Record.Claude.TourFrom.IsZero() {
		t.Error("with its prompt's hook lost, nothing says it's a tour's turn")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if got := tourOf(ts.Get(id).Record); got == nil || !got.Writing {
		t.Errorf("not being written: %+v", got)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	if got := tourOf(ts.Get(id).Record); got == nil || !got.Writing {
		t.Errorf("asking to run the command counts as done: %+v", got)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	if got := tourOf(ts.Get(id).Record); got != nil {
		t.Errorf("it finished with none, and says %+v", got)
	}
}

func TestTourOfAnOlderAskIsntBeingWritten(t *testing.T) {
	now := time.Now()
	r := store.TabRecord{Kind: "claude", Claude: &claude.Session{ID: "s1", State: claude.Working, PromptAt: now},
		Tour: &store.Tour{Session: "s1", Asked: now.Add(-time.Minute).Unix()}}
	if got := tourOf(r); got != nil {
		t.Errorf("the user has asked for something else since: %+v", got)
	}
}

func TestWindowReadsATour(t *testing.T) {
	srv, _, id, dir, _ := sessionNotesServer(t)
	tillIn(t, dir)
	opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Total() int { return 0 }")})
	must(t, os.WriteFile(filepath.Join(dir, "till.go"), []byte("package till\n\n// Total.\n\nfunc Total() int { return 0 }\n"), 0o600))
	w := pipeClient(t, srv)
	w.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	w.next("welcome", isType(protocol.TypeWelcome))
	w.send(protocol.Message{Type: protocol.TypeTour, ID: "t1", Tab: id})
	got := w.next("the tour", isType(protocol.TypeTour))
	if got.ID != "t1" || len(got.Tour) != 1 || got.Tour[0].State != "moved" || got.Tour[0].Line != 5 || got.Tour[0].Was != 3 {
		t.Fatalf("%+v", got)
	}
}

// What waits for a session isn't given to it while it writes a tour, as it's
// told to change nothing in that turn.
func TestNothingInterruptsATour(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	if srv.tabs.isHis(id, claude.TourAsk("inout")) {
		t.Error("the ask counts as the user's words")
	}
	must(t, srv.deliveries.add(id, delivery{Plugin: "pane", ID: "x", Text: "read this", At: time.Now()}))
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Heads up", Affects: []string{"all"}}); err != nil {
		t.Fatal(err)
	}
	posts := func() int {
		var got forumPending
		opAnswer(t, srv, "forum-pending", id, nil, &got)
		return len(got.Posts)
	}
	given := func(e claude.Event) bool { return strings.Contains(srv.handOver(id, e).Context, "read this") }
	changeClaude(ts, id, func(c *claude.Session) { c.TourFrom = time.Now() })
	if given(claude.Event{Name: "UserPromptSubmit", Prompt: claude.TourAsk("inout")}) || given(claude.Event{Name: "PostToolUse"}) || given(claude.Event{Name: "SessionStart", Source: "compact"}) || posts() != 0 {
		t.Error("given something else to do while it writes")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.TourFrom = time.Time{} })
	if posts() != 1 || !given(claude.Event{Name: "PostToolUse"}) {
		t.Error("never given what waited")
	}
}

// The command says where it ran, and a session that went to the home folder
// doesn't get to show what's in it.
func TestTourIsOfTheSessionsCheckout(t *testing.T) {
	base := realPath(t, t.TempDir())
	t.Setenv("HOME", base)
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	for _, d := range []string{at("till", ".git", "worktrees", "tax"), at("till", "sub"), at("tax"), at("other", ".git"), at("plain")} {
		must(t, os.MkdirAll(d, 0o700))
	}
	must(t, os.WriteFile(at("tax", ".git"), []byte("gitdir: "+at("till", ".git", "worktrees", "tax")+"\n"), 0o600))
	must(t, os.WriteFile(at("till", ".git", "worktrees", "tax", "commondir"), []byte("../..\n"), 0o600))
	for _, c := range []struct{ session, ran, want string }{
		{at("till"), at("till", "sub"), at("till")},
		{at("till"), at("tax"), at("tax")}, // a worktree of its own repo
		{at("till"), base, at("till")},
		{at("till"), at("other"), at("till")},
		{at("till"), "", at("till")},
		{at("plain"), at("other"), at("other")},
		{at("plain"), base, at("plain")},
		{base, at("other"), at("other")},
		{base, base, ""},
		{"/", "/", ""},
	} {
		got, err := tourRoot(store.TabRecord{Cwd: c.session}, c.ran)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("a session in %s, run in %q: %q, %v", c.session, c.ran, got, err)
		}
	}
}
