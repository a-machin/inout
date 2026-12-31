package check

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// A check's result says which repository's it is when the session has that number
// in two, and not otherwise.
func TestANoteSaysWhichRepositoryWhenTheSessionHasTwo(t *testing.T) {
	for session, want := range map[string]string{
		"s1":   "t1 s1: Checked d1: it looks leaves-machine rather than easy-to-undo, so it waits for the person. That's d1 in pantry-0123abcd.",
		"else": "t1 s1: Checked d1: it looks leaves-machine rather than easy-to-undo, so it waits for the person.",
	} {
		r := newRig(t)
		r.add("easy-to-undo")
		if err := store.Open(filepath.Join(r.root, "garden-89abcdef")).Add(&store.Decision{Session: session, Title: "Another", Scenario: "s", Kind: "choice"}); err != nil {
			t.Fatal(err)
		}
		r.runner.out = "leaves-machine"
		r.c.Check(r.st.Dir(), "d1")
		r.c.Wait()
		if got := r.noted(); len(got) != 1 || got[0] != want {
			t.Errorf("%s: notes %q", session, got)
		}
	}
}

// So does a refusal that sends Claude to an earlier one.
func TestARepeatSaysWhereToReadIt(t *testing.T) {
	r := newRig(t)
	r.addClarity("Which config layout", "s")
	r.addClarity("Config layout again", "s")
	r.runner.clarityOut = "REPEAT d1"
	if err := store.Open(filepath.Join(r.root, "garden-89abcdef")).Add(&store.Decision{Session: r.read("d2").Session, Title: "Another", Scenario: "s", Kind: "choice"}); err != nil {
		t.Fatal(err)
	}
	if reply := r.clarity("d2"); !strings.Contains(reply.Text, "this repeats d1") || !strings.HasSuffix(reply.Text, " Read it with repo: pantry-0123abcd.") {
		t.Errorf("reply %+v", reply)
	}
}
