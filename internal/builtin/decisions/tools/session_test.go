package tools

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

const sessionDone = "Session record updated."

// sessionJSON is the session's record file as a generic value, with the time
// it was written taken out.
func (h *harness) sessionJSON() map[string]any {
	h.t.Helper()
	b, err := os.ReadFile(store.SessionFile(h.st.Dir(), h.session))
	if err != nil {
		h.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		h.t.Fatal(err)
	}
	if s, _ := m["updatedAt"].(string); s == "" {
		h.t.Errorf("no updatedAt")
	}
	delete(m, "updatedAt")
	return m
}

func (h *harness) noSessionFile() {
	h.t.Helper()
	if _, err := os.Stat(store.SessionFile(h.st.Dir(), h.session)); !os.IsNotExist(err) {
		h.t.Errorf("a record was written: %v", err)
	}
}

func TestSessionWritesTheModFormat(t *testing.T) {
	h := newHarness(t)
	eq(t, "answer", h.ok("decisions_session", map[string]any{
		"title":   "Expired sign-in",
		"summary": "Two sentences.",
		"now":     map[string]any{"text": "Writing the redirect", "waitsOn": []string{"d4"}},
		"plan": []any{
			map[string]any{"text": "Spec", "status": "done"},
			map[string]any{"text": "Build", "status": "active", "waitsOn": []string{"d4"}, "steps": []any{
				map[string]any{"text": "Store fields", "status": "active"},
			}},
		},
		"links": []any{map[string]any{"url": "https://github.com/o/r/pull/3", "label": "PR", "state": "open"}},
	}), sessionDone)
	var want map[string]any
	if err := json.Unmarshal([]byte(`{
  "version": 1,
  "session": "session-1",
  "title": "Expired sign-in",
  "summary": "Two sentences.",
  "now": {"text": "Writing the redirect", "waitsOn": ["d4"]},
  "plan": [{"text": "Spec", "status": "done"}, {"text": "Build", "status": "active", "waitsOn": ["d4"], "steps": [{"text": "Store fields", "status": "active"}]}],
  "links": [{"url": "https://github.com/o/r/pull/3", "label": "PR", "kind": "pr", "state": "open", "addedBy": "claude"}],
  "updatedBy": "claude"
}`), &want); err != nil {
		t.Fatal(err)
	}
	if got := h.sessionJSON(); !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", " ")
		t.Errorf("record:\n%s", g)
	}
}

func TestSessionReplacesOnlyWhatItGets(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_session", map[string]any{
		"title": "T",
		"plan":  []any{map[string]any{"text": "Spec", "status": "done"}},
		"links": []any{map[string]any{"url": "https://example.com/a"}},
	})
	h.ok("decisions_session", map[string]any{"now": map[string]any{"text": "Going"}})
	r, err := store.ReadSession(h.st.Dir(), h.session)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	eq(t, "title", r.Title, "T")
	eq(t, "now", r.Now.Text, "Going")
	eq(t, "plan", len(r.Plan), 1)
	eq(t, "links", len(r.Links), 1)
	h.ok("decisions_session", map[string]any{"plan": []any{}})
	r, _ = store.ReadSession(h.st.Dir(), h.session)
	eq(t, "plan replaced", len(r.Plan), 0)
	eq(t, "links kept", len(r.Links), 1)
}

func TestSessionMergesLinksByURL(t *testing.T) {
	h := newHarness(t)
	old := `{"version":1,"session":"session-1","continuedFrom":"older","plan":[],"links":[` +
		`{"url":"https://github.com/o/r/pull/3","label":"Old","kind":"pr","state":"open","checkedAt":"2026-12-01T00:00:00Z","addedBy":"mod"},` +
		`{"url":"https://example.com/keep","label":"Keep","kind":"link","addedBy":"mod"}],` +
		`"updatedAt":"2026-12-01T00:00:00Z","updatedBy":"mod"}`
	if err := os.MkdirAll(h.st.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.SessionFile(h.st.Dir(), h.session), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h.ok("decisions_session", map[string]any{"links": []any{
		map[string]any{"url": "https://github.com/o/r/pull/3", "label": "New", "state": "merged"},
		map[string]any{"url": "https://claude.ai/artifact/abc-1"},
	}})
	r, _ := store.ReadSession(h.st.Dir(), h.session)
	eq(t, "continuedFrom kept", r.ContinuedFrom, "older")
	eq(t, "updatedBy", r.UpdatedBy, "claude")
	want := []store.SessionLink{
		{URL: "https://github.com/o/r/pull/3", Label: "New", Kind: "pr", State: "merged", CheckedAt: "2026-12-01T00:00:00Z", AddedBy: "mod"},
		{URL: "https://example.com/keep", Label: "Keep", Kind: "link", AddedBy: "mod"},
		{URL: "https://claude.ai/artifact/abc-1", Label: "https://claude.ai/artifact/abc-1", Kind: "artifact", AddedBy: "claude"},
	}
	if !reflect.DeepEqual(r.Links, want) {
		t.Errorf("links %+v", r.Links)
	}
}

func TestSessionCleansLikeTheMod(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_session", map[string]any{
		"title": "  Spec  ",
		"now":   map[string]any{"text": " Going ", "waitsOn": []string{}},
		"plan":  []any{map[string]any{"text": "  Spec  ", "status": "todo", "note": "  ", "waitsOn": []string{}, "steps": []any{}}},
		"links": []any{map[string]any{"url": " https://example.com/x ", "label": " "}},
	})
	got := h.sessionJSON()
	eq(t, "title", got["title"], "Spec")
	if !reflect.DeepEqual(got["now"], map[string]any{"text": "Going"}) {
		t.Errorf("now %v", got["now"])
	}
	if !reflect.DeepEqual(got["plan"], []any{map[string]any{"text": "Spec", "status": "todo"}}) {
		t.Errorf("plan %v", got["plan"])
	}
	l := got["links"].([]any)[0].(map[string]any)
	eq(t, "link label", l["label"], "https://example.com/x")
	eq(t, "link url", l["url"], "https://example.com/x")
}

func TestSessionKindOf(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/acme/repo.x/pull/41":        "pr",
		"https://github.com/o/r/pull/3/files":           "pr",
		"https://github.com/o/r/issues/3":               "link",
		"https://claude.ai/artifact/abc-123":            "artifact",
		"https://claude.ai/code/artifact/abc-123":       "artifact",
		"https://claude.ai/chat/abc":                    "link",
		"https://example.com/":                          "link",
		"see https://github.com/o/r/pull/9 for details": "pr",
	} {
		eq(t, url, kindOf(url), want)
	}
}

func TestSessionRefusals(t *testing.T) {
	step := func(m map[string]any) map[string]any { return map[string]any{"plan": []any{m}} }
	for name, c := range map[string]struct {
		args any
		want string
	}{
		"nothing":     {map[string]any{}, "decisions_session refused: nothing to change. Give title, summary, now, plan or links."},
		"nested":      {step(map[string]any{"text": "A", "status": "done", "steps": []any{map[string]any{"text": "B", "status": "done", "steps": []any{}}}}), "decisions_session refused: plan item 1.1 has steps; steps nest one level only."},
		"bad status":  {step(map[string]any{"text": "A", "status": "finished"}), "decisions_session refused: plan item 1 status must be done, active or todo."},
		"no text":     {step(map[string]any{"status": "done"}), "decisions_session refused: plan item 1 has no text."},
		"now no text": {map[string]any{"now": map[string]any{"text": " "}}, "decisions_session refused: now needs text."},
		"title":       {map[string]any{"title": 3}, "decisions_session refused: title must be text."},
		"link no url": {map[string]any{"links": []any{map[string]any{"label": "x"}}}, "decisions_session refused: each link needs a url."},
		"link state":  {map[string]any{"links": []any{map[string]any{"url": "u", "state": "done"}}}, "decisions_session refused: a link state must be open, merged or closed."},
		"waits":       {step(map[string]any{"text": "A", "status": "done", "waitsOn": []any{4}}), `decisions_session refused: plan item 1 waitsOn must be decision ids such as "d4".`},
	} {
		h := newHarness(t)
		eq(t, name, h.denied("decisions_session", c.args), c.want)
		h.noSessionFile()
	}
	h := newHarness(t)
	h.session = ""
	eq(t, "no session", h.denied("decisions_session", map[string]any{"title": "T"}), "decisions_session refused: this call came with no session")
	if entries, _ := os.ReadDir(h.st.Dir()); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
}

func TestSessionReplacesABrokenRecord(t *testing.T) {
	h := newHarness(t)
	if err := os.MkdirAll(h.st.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.SessionFile(h.st.Dir(), h.session), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	eq(t, "answer", h.ok("decisions_session", map[string]any{"title": "T"}), sessionDone)
	want := map[string]any{"version": float64(1), "session": "session-1", "title": "T", "plan": []any{}, "links": []any{}, "updatedBy": "claude"}
	if got := h.sessionJSON(); !reflect.DeepEqual(got, want) {
		t.Errorf("record %v", got)
	}
}

func TestSessionRefusesARecordItCannotRead(t *testing.T) {
	h := newHarness(t)
	// A folder where the file should be: a read error, not a parse error.
	if err := os.MkdirAll(store.SessionFile(h.st.Dir(), h.session), 0o755); err != nil {
		t.Fatal(err)
	}
	text := h.denied("decisions_session", map[string]any{"title": "T"})
	if !strings.HasPrefix(text, "decisions_session refused: this session's record can't be read") {
		t.Errorf("text %q", text)
	}
}
