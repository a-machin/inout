package deliver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func (r *rig) titled(st *store.Store, session, title string) *store.Decision {
	r.t.Helper()
	d := r.answered(st, session)
	d.Title = title
	r.write(st, d)
	return r.get(st, d.ID)
}

func (r *rig) firstLines() (out []string) {
	for _, d := range r.host.delivers() {
		line, _, _ := strings.Cut(d["text"].(string), " in the decisions pane.")
		out = append(out, line)
	}
	return out
}

// A session with d1 in two repositories, answered one after the other, is told
// which each is about.
func TestAnAnswerSaysWhichRepositoryWhenTheSessionHasTwo(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", "Which port the shop uses")
	b := r.titled(r.there, "s1", "Which port the till uses")
	r.s.Send("t1", "s1", []*store.Decision{a}, nil, nil)
	r.s.Send("t1", "s1", []*store.Decision{b}, nil, nil)
	got := r.firstLines()
	want := []string{
		`The person answered d1 in pantry-0123abcd ("Which port the shop uses")`,
		`The person answered d1 in garden-89abcdef ("Which port the till uses")`,
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %q", got)
	}
	for _, d := range r.host.delivers() {
		if !strings.HasSuffix(d["text"].(string), "Pass that repo to each decisions tool.") {
			t.Errorf("no repo asked for: %q", d["text"])
		}
	}
}

// It says so of a question, an overrule and one marked not needed too.
func TestEveryMessageSaysWhichRepositoryWhenTheSessionHasTwo(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", "Which port the shop uses")
	r.titled(r.there, "s1", "Which port the till uses")
	r.s.Send("t1", "s1", nil, []*store.Decision{a}, nil)
	r.s.Send("t1", "s1", nil, nil, []*store.Decision{a})
	r.s.Withdrawn("t1", "s1", a)
	for i, d := range r.host.delivers() {
		if text := d["text"].(string); !strings.Contains(text, `d1 in pantry-0123abcd ("Which port the shop uses")`) {
			t.Errorf("%d: %q", i, text)
		}
	}
}

// The repository isn't named when the number is the session's only one, whoever
// else has it, or when one message carries two numbers from two repositories.
func TestTheRepositoryIsLeftOutWhenTheNumberIsEnough(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", "Which port the shop uses")
	r.titled(r.there, "s2", "Another session's")
	b := r.titled(r.there, "s1", "Which port the till uses") // d2
	r.s.Send("t1", "s1", []*store.Decision{a, b}, nil, nil)
	text := r.host.delivers()[0]["text"].(string)
	if !strings.HasPrefix(text, `The person answered d1 ("Which port the shop uses") and d2 ("Which port the till uses") in the decisions pane.`) || strings.Contains(text, "repo") {
		t.Errorf("got %q", text)
	}
}

// What the plugin reads back from the conversation is the ids it gave, not ones a
// title mentions: d2's own answer still has to go.
func TestATitleThatNamesAnotherDecisionIsNotThatOneGiven(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	a, b := r.asked(r.here, k, "t1", "s1", "ready"), r.asked(r.here, k, "t1", "s1", "ready")
	a.Title = "Whether \"d2 in\npantry-0123abcd\" (\"d2\") still stands"
	r.write(r.here, a)
	r.s.Send("t1", "s1", []*store.Decision{a}, nil, nil)
	text := r.host.delivers()[0]["text"].(string)
	if strings.Contains(strings.Split(text, "\n\n")[0], "\n") {
		t.Fatalf("the title breaks the line: %q", text)
	}
	r.held(r.here, r.get(r.here, a.ID), "t1", "s1", asAnswer, "held1")
	r.held(r.here, r.get(r.here, b.ID), "t1", "s1", asAnswer, "held2")
	k.line("user", text, soon(1))
	r.host.calls = nil
	if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
		t.Fatal(err)
	}
	ds := r.host.delivers()
	if len(ds) != 1 || ds[0]["id"] != "held2" {
		t.Errorf("sent %v", ds)
	}
}

func TestALongTitleIsCut(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", strings.Repeat("é", 200))
	r.s.Send("t1", "s1", []*store.Decision{a}, nil, nil)
	if text := r.host.delivers()[0]["text"].(string); strings.Count(text, "é") != 80 || !strings.Contains(text, `é…")`) {
		t.Errorf("got %q", text)
	}
}

// One that can't be read may be the session's, so the repository is named.
func TestTheRepositoryIsNamedWhenTheOtherCannotBeRead(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", "Which port the shop uses")
	r.titled(r.there, "s1", "Which port the till uses")
	if err := os.WriteFile(filepath.Join(r.there.Dir(), "d1.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.s.Send("t1", "s1", []*store.Decision{a}, nil, nil)
	if got := r.firstLines(); len(got) != 1 || !strings.Contains(got[0], "d1 in pantry-0123abcd (") {
		t.Errorf("got %q", got)
	}
}

// InOut knows a message it has given by its id and its words. One the build before
// titles queued goes again in that build's words, however often it does, and one
// with its title keeps it.
func TestAMessageGoesAgainInTheWordsItHad(t *testing.T) {
	r := newRig(t)
	a := r.titled(r.here, "s1", "Which port the shop uses")
	r.held(r.here, a, "t1", "s1", asAnswer, "old")
	b := r.titled(r.here, "s1", "Which port the till uses")
	r.s.Send("t1", "s1", []*store.Decision{b}, nil, nil)
	sent := r.host.delivers()[0]
	for range 2 {
		r.host.calls = nil
		if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
			t.Fatal(err)
		}
		got := map[any]any{}
		for _, d := range r.host.delivers() {
			got[d["id"]] = d["text"]
		}
		if len(got) != 2 || got["old"] != Pointer([]string{"d1"}, nil, nil) || got[sent["id"]] != sent["text"] {
			t.Errorf("sent again as %q", got)
		}
	}
	// Answered afresh, it's a new message, with its title.
	r.host.calls = nil
	r.s.Send("t1", "s1", []*store.Decision{r.get(r.here, "d1")}, nil, nil)
	if got := r.firstLines(); len(got) != 1 || !strings.Contains(got[0], `d1 ("Which port the shop uses")`) {
		t.Errorf("afresh: %q", got)
	}
}

// But not when those words could be about either of two.
func TestAnOldMessageStillSaysWhichRepository(t *testing.T) {
	r := newRig(t)
	r.held(r.here, r.titled(r.here, "s1", "Which port the shop uses"), "t1", "s1", asAnswer, "old")
	r.titled(r.there, "s1", "Which port the till uses")
	if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
		t.Fatal(err)
	}
	if got := r.firstLines(); len(got) != 1 || !strings.Contains(got[0], "d1 in pantry-0123abcd (") {
		t.Errorf("got %q", got)
	}
}
