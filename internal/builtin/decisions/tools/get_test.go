package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// world is three stores beside this repository's: another repository's and
// one a test run left behind.
func world(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.session = "me"
	root := filepath.Dir(h.st.Dir())
	put := func(st *store.Store, d *store.Decision) {
		t.Helper()
		if d.Section == "" {
			d.Section = "needs-you"
		}
		if d.Kind == "" {
			d.Kind = "choice"
		}
		if d.State == "" {
			d.State = "open"
		}
		d.Version = 1
		d.Number = int(d.ID[1] - '0')
		if err := st.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	here := h.st
	there := store.Open(filepath.Join(root, "garden-89abcdef"))
	left := store.Open(filepath.Join(root, "tmp-abc12345"))
	put(here, &store.Decision{
		ID: "d1", Session: "me", Group: "Sharing links", Title: "How long a shared link lasts",
		Scenario: "A link sent on Monday still opens in a month.",
		Options:  []store.Option{{ID: 1, Label: "Seven days"}, {ID: 2, Label: "Until revoked"}},
		State:    "sent", Answer: &store.Answer{Option: intp(1), AnsweredAt: "2026-11-02T09:00:00.000Z"},
		Sources: []store.Source{{Label: "links", Path: "src/links.ts"}},
	})
	put(here, &store.Decision{ID: "d2", Session: "earlier", Group: "Sharing links", Title: "Who can revoke a shared link", DependsOn: []string{"d1"}})
	put(there, &store.Decision{ID: "d1", Session: "gardener", Group: "Beds", Title: "When a shared link to the planting plan expires"})
	put(left, &store.Decision{ID: "d1", Session: "test", Title: "A shared link from a test run"})
	if err := os.WriteFile(filepath.Join(here.Dir(), "session-earlier.json"), []byte(`{"version":1,"session":"earlier","title":"Link sharing build"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return h
}

// jsonAfter parses the decision JSON that starts at the first line beginning with "{".
func jsonAfter(t *testing.T, text string) map[string]any {
	t.Helper()
	i := strings.Index(text, "\n{")
	if i < 0 {
		t.Fatalf("no JSON in %q", text)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text[i+1:]), &m); err != nil {
		t.Fatalf("bad JSON in %q: %v", text, err)
	}
	return m
}

func TestGetGivesTheWholeDecisionMarkedReadOnlyWhenAnotherSessions(t *testing.T) {
	h := world(t)
	mine := h.ok("decisions_get", obj(t, `{"id":"d1"}`))
	head, _, _ := strings.Cut(mine, "\n{")
	eq(t, "mine", head, lines(
		"d1, this session:",
		"Decision d1 · How long a shared link lasts (Sharing links)",
		"Chosen: 1. Seven days",
		"Condition: none",
		"Discussion: none",
		"",
	))
	eq(t, "title", jsonAfter(t, mine)["title"].(string), "How long a shared link lasts")
	other := h.ok("decisions_get", obj(t, `{"id":"d2"}`))
	eq(t, "other head", strings.Split(other, "\n")[0], `d2, another session ("Link sharing build"), read-only:`)
	eq(t, "other has no answer block", strings.Split(other, "\n")[1], "{")
	garden := h.ok("decisions_get", obj(t, `{"id":"d1","repo":"garden"}`))
	eq(t, "garden head", strings.Split(garden, "\n")[0], "garden d1, another session, read-only:")
	if !strings.Contains(garden, "planting plan") {
		t.Errorf("garden's d1 not shown: %s", garden)
	}
	eq(t, "by folder", h.ok("decisions_get", obj(t, `{"id":"d1","repo":"garden-89abcdef"}`)), garden)
	eq(t, "missing", h.ok("decisions_get", obj(t, `{"id":"d9"}`)), "No decision d9 in pantry.")
	eq(t, "bad id", h.ok("decisions_get", obj(t, `{"id":"twelve"}`)), `Give id as a decision id, such as "d12".`)
	eq(t, "no id", h.ok("decisions_get", obj(t, `{}`)), `Give id as a decision id, such as "d12".`)
	eq(t, "no such repo", h.ok("decisions_get", obj(t, `{"id":"d1","repo":"nowhere"}`)), "No repository called nowhere. Known: garden, pantry.")
	eq(t, "test run", h.ok("decisions_get", obj(t, `{"id":"d1","repo":"tmp-abc12345"}`)), "No repository called tmp-abc12345. Known: garden, pantry.")
}

func TestGetCallsRead(t *testing.T) {
	h := world(t)
	h.ok("decisions_get", obj(t, `{"id":"d1"}`))
	h.ok("decisions_get", obj(t, `{"id":"d2"}`))
	h.ok("decisions_get", obj(t, `{"id":"d1","repo":"garden"}`))
	h.ok("decisions_get", obj(t, `{"id":"d9"}`))
	// Read is told of each decision get returns, with the store folder it
	// came from and the reading session. Whether that makes it sent is
	// delivery's to decide.
	if !reflect.DeepEqual(h.read, []string{"pantry-0123abcd d1 me", "pantry-0123abcd d2 me", "garden-89abcdef d1 me"}) {
		t.Errorf("read %q", h.read)
	}
}

func TestGetShowsTheAnswerAsTheAnswersPromptWordsIt(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.ok("decisions_add", obj(t, `{"group":"G","kind":"question","impact":"easy-to-undo","title":"Which account","scenario":"s","checked":"Read the config and the earlier answers.","ifNothing":"The deploy keeps using the wrong account."}`))
	d1 := h.one("d1")
	d1.State = "ready"
	d1.Answer = &store.Answer{Text: "yes, after CI is green", AnsweredAt: "t"}
	seen := true
	d1.Thread = []store.ThreadEntry{
		{Who: "person", Text: "what does root mean?", At: "t", SeenByMain: seen},
		{Who: "claude", Text: "The top folder.", At: "t", SeenByMain: seen},
		{Who: "quick", Text: "It is the folder with .git.", At: "t"},
	}
	h.write(d1)
	d2 := h.one("d2")
	d2.State = "ready"
	d2.Answer = &store.Answer{Text: "the staging one", Condition: "until Friday", AnsweredAt: "t"}
	h.write(d2)
	head, _, _ := strings.Cut(h.ok("decisions_get", obj(t, `{"id":"d1"}`)), "\n{")
	eq(t, "typed", head, lines(
		"d1, this session:",
		"Decision d1 · Where the config file lives (Config file plan)",
		"Checked: Read how every other tool finds its config and ran the api package.",
		"If nothing is done: The api package keeps failing to find its settings.",
		"Chosen: Something else: yes, after CI is green",
		"Condition: none",
		"Discussion: you discussed this with the person earlier (2 messages), not repeated here.",
		"Not seen by you:",
		"  quick: It is the folder with .git.",
		"",
	))
	head, _, _ = strings.Cut(h.ok("decisions_get", obj(t, `{"id":"d2"}`)), "\n{")
	eq(t, "question", head, lines(
		"d2, this session:",
		"Decision d2 · Which account (G)",
		"Checked: Read the config and the earlier answers.",
		"If nothing is done: The deploy keeps using the wrong account.",
		"Chosen: the staging one",
		"Condition: until Friday",
		"Discussion: none",
		"",
	))
}

func TestDiscussionLines(t *testing.T) {
	check := func(what string, thread []store.ThreadEntry, want ...string) {
		t.Helper()
		if got := discussionLines(thread); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	check("none", nil, "Discussion: none")
	check("unseen", []store.ThreadEntry{{Who: "person", Text: "what does walking up mean?"}, {Who: "quick", Text: "It checks each parent folder."}},
		"Discussion:", "  person: what does walking up mean?", "  quick: It checks each parent folder.")
	check("one seen", []store.ThreadEntry{{Who: "claude", Text: "↻ x", SeenByMain: true}},
		"Discussion: you discussed this with the person earlier (1 message), not repeated here.")
}

func TestGetAllSkipsAFolderItCannotRead(t *testing.T) {
	h := world(t)
	locked := filepath.Join(filepath.Dir(h.st.Dir()), "attic-0badf00d")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user can read a folder with no permissions")
	}
	got := h.ok("decisions_get", obj(t, `{"id":"d2","repo":"all"}`))
	if !strings.Contains(got, "Who can revoke a shared link") && !strings.Contains(got, "planting plan") {
		t.Errorf("all: %s", got)
	}
	if _, isError := h.call("decisions_get", obj(t, `{"id":"d1","repo":"attic"}`)); isError {
		t.Errorf("an unreadable folder made get fail")
	}
}

func TestGetShowsTheNewShape(t *testing.T) {
	h := world(t)
	put := func(d *store.Decision) {
		t.Helper()
		d.Section, d.Kind, d.State, d.Version, d.Session = "needs-you", "choice", "sent", 1, "me"
		d.Number = int(d.ID[1] - '0')
		if err := h.st.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	opts := []store.Option{{ID: 1, Label: "Seven days"}, {ID: 2, Label: "Until revoked"}}
	put(&store.Decision{
		ID: "d3", Title: "Link lifetime", Options: opts, Scenario: "A link sent on Monday.",
		Checked: "Read links.ts and the expiry job.", IfNothing: "Links never expire.",
		ForWhom: "Anyone sharing links", FollowsUp: "d1",
		Answer: &store.Answer{Option: intp(2), OverruleReason: "Customers asked for it"},
	})
	put(&store.Decision{ID: "d4", Title: "Old one", Options: opts, Answer: &store.Answer{Option: intp(1)}})
	text := h.ok("decisions_get", obj(t, `{"id":"d3"}`))
	head, _, _ := strings.Cut(text, "\n{")
	eq(t, "new", head, lines(
		"d3, this session:",
		"Decision d3 · Link lifetime (Other)",
		"Checked: Read links.ts and the expiry job.",
		"If nothing is done: Links never expire.",
		"For: Anyone sharing links",
		"Follows up: d1",
		"Chosen: 2. Until revoked",
		"Went against your pick: Customers asked for it",
		"Condition: none",
		"Discussion: none",
		"",
	))
	old, _, _ := strings.Cut(h.ok("decisions_get", obj(t, `{"id":"d4"}`)), "\n{")
	for _, s := range []string{"Checked: ", "If nothing is done: ", "For: ", "Follows up: ", "Went against"} {
		if strings.Contains(old, s) {
			t.Errorf("old decision shows %q: %s", s, old)
		}
	}
}

// The earlier versions are left out unless asked for: what changed and when
// stays, and the stored decision keeps them.
func TestGetLeavesOutEarlierVersions(t *testing.T) {
	h := world(t)
	d := h.one("d1")
	d.Revisions = []store.Revision{{At: "2026-11-03T09:00:00.000Z", Summary: "Shorter", Before: json.RawMessage(`{"scenario":"THE OLD WORDING"}`)}}
	if err := h.st.Write(d); err != nil {
		t.Fatal(err)
	}
	got := h.ok("decisions_get", map[string]any{"id": "d1"})
	if strings.Contains(got, "THE OLD WORDING") {
		t.Errorf("the earlier version is in the answer:\n%s", got)
	}
	for _, want := range []string{"Shorter", "2026-11-03T09:00:00.000Z", "pass history true"} {
		if !strings.Contains(got, want) {
			t.Errorf("the answer lacks %q:\n%s", want, got)
		}
	}
	if got := h.ok("decisions_get", map[string]any{"id": "d1", "history": true}); !strings.Contains(got, "THE OLD WORDING") || strings.Contains(got, "pass history true") {
		t.Errorf("with history:\n%s", got)
	}
	if got := h.ok("decisions_get", map[string]any{"id": "d2"}); strings.Contains(got, "history") {
		t.Errorf("a decision never revised mentions history:\n%s", got)
	}
}
