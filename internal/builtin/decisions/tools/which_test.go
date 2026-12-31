package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// twoD1s is a session in pantry with a d1 there and a d1 in garden, both
// answered, and a d2 in garden only, where pantry's d2 is another session's.
func twoD1s(t *testing.T) (h *harness, garden *store.Store) {
	t.Helper()
	h = newHarness(t)
	garden = store.Open(filepath.Join(filepath.Dir(h.st.Dir()), "garden-89abcdef"))
	put := func(st *store.Store, session, title string) {
		t.Helper()
		d := &store.Decision{Session: session, Title: title, Scenario: "s", Kind: "choice", State: "ready", Section: "needs-you",
			Options: []store.Option{{ID: 1, Label: "One"}, {ID: 2, Label: "Two"}},
			Answer:  &store.Answer{Option: intp(1), AnsweredAt: "2026-12-04T09:00:00.000Z"}}
		if err := st.Add(d); err != nil {
			t.Fatal(err)
		}
	}
	put(h.st, h.session, "Which port the shop uses")
	put(h.st, "someone", "Another session's")
	put(garden, h.session, "Which port the till uses")
	put(garden, h.session, "Which printer the till uses")
	return h, garden
}

const bothD1s = `d1 is in more than one repository: garden-89abcdef ("Which port the till uses"), pantry-0123abcd ("Which port the shop uses"). Call again with repo.`

func writes(t *testing.T) map[string]map[string]any {
	t.Helper()
	return map[string]map[string]any{
		"decisions_outcome": {"did": "Did it"},
		"decisions_answer":  {"option": 2, "quote": "two"},
		"decisions_update":  {"summary": "More", "problem": "Which port"},
	}
}

func plus(args map[string]any, more ...any) map[string]any {
	out := map[string]any{}
	for k, v := range args {
		out[k] = v
	}
	for i := 0; i < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

func touched(t *testing.T, st *store.Store, id string) bool {
	t.Helper()
	d, err := st.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	return len(d.Outcomes) > 0 || len(d.Revisions) > 0 || d.State == "sent"
}

// A tool that writes never guesses between two of the session's own.
func TestAWriteAsksWhichRepositoryWhenTheSessionHasTwo(t *testing.T) {
	for tool, args := range writes(t) {
		h, garden := twoD1s(t)
		eq(t, tool, h.denied(tool, plus(args, "id", "d1")), tool+" refused: "+bothD1s)
		if touched(t, h.st, "d1") || touched(t, garden, "d1") {
			t.Errorf("%s wrote to one", tool)
		}
		for repo, want := range map[string]*store.Store{"garden-89abcdef": garden, "garden": garden, "pantry": h.st, "this": h.st} {
			h, garden := twoD1s(t)
			h.ok(tool, plus(args, "id", "d1", "repo", repo))
			inGarden := filepath.Base(want.Dir()) == "garden-89abcdef"
			if touched(t, garden, "d1") != inGarden || touched(t, h.st, "d1") == inGarden {
				t.Errorf("%s with repo %s wrote to the wrong one", tool, repo)
			}
		}
	}
}

// One it has in another repository only is found without naming it.
func TestAWriteFindsTheSessionsOwnInAnotherRepository(t *testing.T) {
	for tool, args := range writes(t) {
		h, garden := twoD1s(t)
		h.ok(tool, plus(args, "id", "d2"))
		if !touched(t, garden, "d2") || touched(t, h.st, "d2") {
			t.Errorf("%s wrote to the wrong one", tool)
		}
	}
}

func TestAWriteToAnUnknownRepositoryIsRefused(t *testing.T) {
	h, _ := twoD1s(t)
	text := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x", "repo": "attic"})
	eq(t, "unknown repo", text, "decisions_outcome refused: No repository called attic. Known: garden, pantry.")
	if text := h.denied("decisions_outcome", map[string]any{"id": "d2", "did": "x", "repo": "pantry"}); !strings.Contains(text, "no such decision in this session") {
		t.Errorf("another session's: %q", text)
	}
}

func TestGetAsksWhichRepositoryWhenTheSessionHasTwo(t *testing.T) {
	h, _ := twoD1s(t)
	eq(t, "two", h.ok("decisions_get", map[string]any{"id": "d1"}), bothD1s)
	if len(h.read) != 0 {
		t.Errorf("counted as read: %v", h.read)
	}
	if text := h.ok("decisions_get", map[string]any{"id": "d1", "repo": "garden-89abcdef"}); !strings.HasPrefix(text, "garden d1, this session:") {
		t.Errorf("named: %q", text)
	}
	if text := h.ok("decisions_get", map[string]any{"id": "d1", "repo": "this"}); !strings.HasPrefix(text, "d1, this session:") {
		t.Errorf("this: %q", text)
	}
}

func TestGetPrefersTheSessionsOwn(t *testing.T) {
	h, _ := twoD1s(t)
	if text := h.ok("decisions_get", map[string]any{"id": "d2"}); !strings.HasPrefix(text, "garden d2, this session:") {
		t.Errorf("got %q", text)
	}
	if text := h.ok("decisions_get", map[string]any{"id": "d2", "repo": "this"}); !strings.HasPrefix(text, "d2, another session") {
		t.Errorf("this: %q", text)
	}
}

// Two repositories can share a name, so the refusal gives their folders.
func TestGetTellsSameNamedRepositoriesApart(t *testing.T) {
	h, _ := twoD1s(t)
	other := store.Open(filepath.Join(filepath.Dir(h.st.Dir()), "garden-11111111"))
	if err := other.Add(&store.Decision{Session: h.session, Title: "Another garden's", Scenario: "s", Kind: "choice"}); err != nil {
		t.Fatal(err)
	}
	text := h.ok("decisions_get", map[string]any{"id": "d1", "repo": "garden"})
	eq(t, "same name", text, `d1 is in more than one repository: garden-11111111 ("Another garden's"), garden-89abcdef ("Which port the till uses"). Call again with repo.`)
}

// A file with that number that can't be read may be the session's, so it isn't
// passed over for the other repository's.
func TestAnUnreadableOneIsNotPassedOverForTheOther(t *testing.T) {
	const both = `d1 is in more than one repository: garden-89abcdef ("Which port the till uses"), pantry-0123abcd (can't be read). Call again with repo.`
	for tool, args := range writes(t) {
		h, garden := twoD1s(t)
		if err := os.WriteFile(filepath.Join(h.st.Dir(), "d1.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
		eq(t, tool, h.denied(tool, plus(args, "id", "d1")), tool+" refused: "+both)
		if touched(t, garden, "d1") {
			t.Errorf("%s wrote to the other", tool)
		}
		eq(t, "get", h.ok("decisions_get", map[string]any{"id": "d1"}), both)
		h.ok(tool, plus(args, "id", "d1", "repo", "garden"))
	}
}

// The mod's scratch folders are named so, and so can a repository be: the one the
// session is in always counts.
func TestARepositoryNamedLikeAScratchFolderStillWorks(t *testing.T) {
	for tool, args := range writes(t) {
		h, _ := twoD1s(t)
		h.st = store.Open(filepath.Join(filepath.Dir(h.st.Dir()), "replay-service-0a1b2c3d"))
		for range 3 {
			if err := h.st.Add(&store.Decision{Session: h.session, Title: "Which queue", Scenario: "s", Kind: "choice", State: "ready", Section: "needs-you",
				Options: []store.Option{{ID: 1, Label: "One"}, {ID: 2, Label: "Two"}}, Answer: &store.Answer{Option: intp(1), AnsweredAt: "2026-12-04T09:00:00.000Z"}}); err != nil {
				t.Fatal(err)
			}
		}
		h.ok(tool, plus(args, "id", "d3"))
		h.ok(tool, plus(args, "id", "d1", "repo", "replay-service-0a1b2c3d"))
	}
}

// A refusal that sends Claude to read a decision says where, when its number alone
// would get another.
func TestADuplicateSaysWhereToReadIt(t *testing.T) {
	h, _ := twoD1s(t)
	d := h.one("d2")
	d.Title, d.Answer.AnsweredAt = "Where the config file lives", now()
	h.write(d)
	in := obj(t, goodJSON)
	in["title"] = "Where the config file lives"
	if text := h.denied("decisions_add", in); !strings.Contains(text, "this looks like d2") || !strings.HasSuffix(text, " Read it with repo: pantry-0123abcd.") {
		t.Errorf("got %q", text)
	}
}

func TestCallsSayWhichRepository(t *testing.T) {
	h := newHarness(t)
	at := time.Now()
	env := h.env()
	env.Every = func() ([]store.Located, error) {
		a, b, c := callAt(1, at.Add(-time.Minute)), callAt(1, at.Add(-2*time.Minute)), callAt(2, at.Add(-3*time.Minute))
		a.Title, b.Title, c.Title = "Which port the shop uses", "Which port the till uses", "Which printer the shop uses"
		return []store.Located{{Repo: "pantry-0123abcd", Decision: a}, {Repo: "garden-89abcdef", Decision: b}, {Repo: "pantry-0123abcd", Decision: c}}, nil
	}
	text, _ := Call(env, Request{Tool: "decisions_calls", Session: h.session})
	got := strings.Split(text, "\n")
	for i, want := range []string{`d1 in pantry-0123abcd "Which port the shop uses" option 1`, `d1 in garden-89abcdef "Which port the till uses" option 1`, `d2 "Which printer the shop uses" option 1`} {
		if len(got) != 3 || !strings.HasPrefix(got[i], want) {
			t.Errorf("%d: got %q, want %q", i, text, want)
		}
	}
}

// Nor is one listed bare when the session has its own of that number elsewhere, as
// that is the one decisions_get would give.
func TestCallsSayWhichRepositoryWhenGetWouldGiveAnother(t *testing.T) {
	h, _ := twoD1s(t)
	env := h.env()
	env.Every = func() ([]store.Located, error) {
		d := callAt(2, time.Now().Add(-time.Minute))
		return []store.Located{{Repo: "pantry-0123abcd", Decision: d}}, nil
	}
	text, _ := Call(env, Request{Tool: "decisions_calls", Session: h.session})
	if !strings.HasPrefix(text, `d2 in pantry-0123abcd "Which thing"`) {
		t.Errorf("got %q", text)
	}
}
