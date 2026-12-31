package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// harness is one repository's store, a data folder for the steps, and the
// calls the tools made to Read and Changed. Calls come from session-1 in a
// tab with no project (so step 2) unless a test says otherwise.
type harness struct {
	t       *testing.T
	st      *store.Store
	steps   *threshold.Steps
	session string
	project string
	read    []string // "folder id session", the folder by its name
	changed []string
	checks  []string // "folder id" of each check asked for, the folder by its name
	noCheck bool     // the env has no Check, as when nothing can check
	// noRecord leaves the session without a record. Otherwise decisions_add
	// writes a bare one first when the session has none, as decisions_add
	// refuses a session with no record.
	noRecord    bool
	withClarity bool     // the env has a Clarity, which records what it was asked
	clarity     []string // "folder id" of each clarity check asked for
	wait        *Wait    // the last call's wait, or nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	return &harness{
		t:       t,
		st:      store.Open(filepath.Join(dir, "decisions", "pantry-0123abcd")),
		steps:   threshold.NewSteps(filepath.Join(dir, "data")),
		session: "session-1",
	}
}

func (h *harness) env() Env {
	var check func(dir, id string)
	if !h.noCheck {
		check = func(dir, id string) { h.checks = append(h.checks, filepath.Base(dir)+" "+id) }
	}
	var clarity func(dir, id string) *Wait
	if h.withClarity {
		clarity = func(dir, id string) *Wait {
			h.clarity = append(h.clarity, filepath.Base(dir)+" "+id)
			return NewWait()
		}
	}
	return Env{
		Check:   check,
		Clarity: clarity,
		Store:   func(string) (*store.Store, error) { return h.st, nil },
		Steps:   h.steps,
		Read: func(dir, id, session string) {
			h.read = append(h.read, filepath.Base(dir)+" "+id+" "+session)
		},
		Changed: func(d *store.Decision) { h.changed = append(h.changed, d.ID) },
		Every: func() ([]store.Located, error) {
			ds, _, err := h.st.All()
			var out []store.Located
			for _, d := range ds {
				out = append(out, store.Located{Repo: filepath.Base(h.st.Dir()), Decision: d})
			}
			return out, err
		},
	}
}

// call runs a tool with args (a map, or a JSON string).
func (h *harness) call(tool string, args any) (string, bool) {
	h.t.Helper()
	var raw json.RawMessage
	switch a := args.(type) {
	case string:
		raw = json.RawMessage(a)
	default:
		b, err := json.Marshal(a)
		if err != nil {
			h.t.Fatal(err)
		}
		raw = b
	}
	if tool == "decisions_add" && !h.noRecord {
		if _, err := os.Stat(store.SessionFile(h.st.Dir(), h.session)); os.IsNotExist(err) {
			if err := store.WriteSession(h.st.Dir(), &store.SessionRecord{Version: 1, Session: h.session}); err != nil {
				h.t.Fatal(err)
			}
		}
	}
	text, isError, wait := CallWait(h.env(), Request{Tool: tool, Args: raw, Tab: "t1", Session: h.session, Project: h.project, ProjectID: h.project, Cwd: "/work/pantry"})
	h.wait = wait
	return text, isError
}

// ok runs a tool and fails the test if it was refused, returning its text.
func (h *harness) ok(tool string, args any) string {
	h.t.Helper()
	text, isError := h.call(tool, args)
	if isError {
		h.t.Fatalf("%s refused: %s", tool, text)
	}
	return text
}

// denied runs a tool and fails the test unless it was refused, returning the refusal.
func (h *harness) denied(tool string, args any) string {
	h.t.Helper()
	text, isError := h.call(tool, args)
	if !isError {
		h.t.Fatalf("%s was not refused: %s", tool, text)
	}
	return text
}

// mine is this session's decisions, oldest first.
func (h *harness) mine() []*store.Decision {
	h.t.Helper()
	ds, _, err := h.st.ForSession(h.session)
	if err != nil {
		h.t.Fatal(err)
	}
	return ds
}

func (h *harness) one(id string) *store.Decision {
	h.t.Helper()
	d, err := h.st.Read(id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

func (h *harness) write(d *store.Decision) {
	h.t.Helper()
	if err := h.st.Write(d); err != nil {
		h.t.Fatal(err)
	}
}

// obj parses a JSON object for a tool's input.
func obj(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad test input %s: %v", s, err)
	}
	return m
}

// with is a copy of m with each key set (pairs of key, value), passed through
// JSON so its numbers are float64 as a real call's are; a nil value stays as
// JSON null. without drops keys.
func with(m map[string]any, kv ...any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		panic(err)
	}
	return back
}

func without(m map[string]any, keys ...string) map[string]any {
	out := with(m)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

func intp(n int) *int { return &n }

// eq fails unless got is want.
func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

const goodJSON = `{
	"group": "Config file plan",
	"kind": "choice",
	"impact": "changes-outcome",
	"title": "Where the config file lives",
	"scenario": "You run the tool from packages/api and it needs its settings.",
	"checked": "Read how every other tool finds its config and ran the api package.",
	"ifNothing": "The api package keeps failing to find its settings.",
	"options": [
		{ "label": "Project root", "changes": "one file, shared by every package" },
		{ "label": "Per package", "changes": "one file in each package" }
	],
	"recommendation": { "option": 1, "reason": "Every other tool reads from the root." }
}`

const findingJSON = `{ "group": "Search review", "kind": "finding", "impact": "changes-outcome", "title": "Search ranking: exact matches sort low", "scenario": "Searching \"lemon\" lists \"lemonade\" first.", "checked": "Read the ranking code and ran a search for lemon.", "ifNothing": "Exact matches keep sorting below partial ones.", "options": [ { "label": "Fix it", "changes": "Claude fixes the ranking now" }, { "label": "Leave it", "changes": "Claude drops it" } ], "recommendation": { "option": 1, "reason": "It is a real bug." } }`
