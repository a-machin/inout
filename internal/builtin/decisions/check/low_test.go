package check

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

const (
	lowText  = " (InOut's token use is low, so no model checked it.)"
	lowWaitT = " It waits for the person rather than being your call."
)

// On low a decision opens at once, marked, and no model is asked.
func TestOnLowNoModelIsAsked(t *testing.T) {
	r := newRig(t)
	r.c.SetLow(true)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	if reply := r.clarity("d1"); reply != (tools.Reply{Text: "Added d1 to the pane. 1 open." + lowText}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "open" || d.Clarity != "no-model" {
		t.Errorf("%+v", d)
	}
	if n := len(r.prompts()); n != 0 {
		t.Errorf("%d prompts", n)
	}
}

// What Claude would have decided itself waits for the person on low, as nothing
// checked how easy to undo it is.
func TestOnLowNothingIsTakenAsClaudesCall(t *testing.T) {
	r := newRig(t)
	r.c.SetLow(true)
	r.addClarity("Where the config file lives", "s") // easy to undo
	r.add("easy-to-undo")                            // left checking when serve stopped
	if reply := r.clarity("d1"); reply != (tools.Reply{Text: "Added d1 to the pane. 2 open." + lowText + lowWaitT}) {
		t.Errorf("reply %+v", reply)
	}
	r.c.Check(r.st.Dir(), "d2")
	r.c.Wait()
	for _, id := range []string{"d1", "d2"} {
		if d := r.read(id); d.State != "open" || d.Section != "needs-you" || d.Checking || d.DecidedBy != "" {
			t.Errorf("%s: %+v", id, d)
		}
	}
	if got := r.noted(); len(got) != 1 || got[0] != "t1 s1: InOut's token use is low, so no model checked d2, and it waits for the person." {
		t.Errorf("notes %q", got)
	}
	if n := len(r.prompts()); n != 0 {
		t.Errorf("%d prompts", n)
	}
}

// Turned to low, the checks under way are ended and settled. Back on high,
// the next is checked, and nothing from before is caught up on.
func TestTurningToLowEndsTheChecksUnderWay(t *testing.T) {
	r := newRig(t)
	r.runner.clarityRelease, r.runner.release = make(chan struct{}), make(chan struct{})
	r.runner.clarityOut, r.runner.out = "OK", "easy-to-undo"
	r.addClarity("Where the config file lives", "s")
	r.add("easy-to-undo")
	clarity := r.c.Clarity(r.st.Dir(), "d1")
	r.c.Check(r.st.Dir(), "d2")
	r.started(2)
	r.c.SetLow(true)
	r.c.Wait()
	if _, ok := clarity.Await(0, nil); !ok {
		t.Error("the add still waits")
	}
	if d := r.read("d1"); d.State != "open" || d.Clarity != "no-model" || d.Checking {
		t.Errorf("%+v", d)
	}
	if d := r.read("d2"); d.State != "open" || d.Checking || d.DecidedBy != "" || !d.ImpactNoModel {
		t.Errorf("%+v", d)
	}
	close(r.runner.clarityRelease)
	close(r.runner.release)
	r.c.SetLow(false)
	r.addClarity("Which colour the banner is", "s")
	r.clarity("d3")
	if d := r.read("d3"); d.DecidedBy != "claude" || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
	if n := len(r.prompts()); n != 4 {
		t.Errorf("%d prompts, want the two ended and the new one's two", n)
	}
}

// The person can have one checked on low. What it finds is marked on it, and
// it stays theirs.
func TestOneIsCheckedWhenAskedFor(t *testing.T) {
	for out, want := range map[string]struct{ clarity, reason, told string }{
		"OK":                          {"", "", "d2 is clear, and doesn't repeat another."},
		"REFUSE title: a file's name": {"flagged", "title: a file's name", "Checked d2: title: a file's name"},
		"REPEAT d1":                   {"flagged", "repeats d1, Which config layout", "Checked d2: repeats d1, Which config layout"},
		"REPEAT d7":                   {"no-model", "", "d2 wasn't checked. Try again in a moment."},
		"Looks fine":                  {"no-model", "", "d2 wasn't checked. Try again in a moment."},
	} {
		r := newRig(t)
		r.c.SetLow(true)
		first := r.addClarity("Which config layout", "s")
		first.State = "open"
		r.write(first)
		r.addClarity("Where the config file lives", "s")
		r.clarity("d2")
		r.runner.clarityOut = out
		told := make(chan string, 1)
		r.c.Once(r.st.Dir(), "d2", func(s string) { told <- s })
		r.c.Wait()
		if got := <-told; got != want.told {
			t.Errorf("%s: told %q", out, got)
		}
		if d := r.read("d2"); d.State != "open" || d.Clarity != want.clarity || d.ClarityReason != want.reason {
			t.Errorf("%s: %+v", out, d)
		}
		// One answered or withdrawn while it was checked keeps what it has.
		r.runner.clarityRelease = make(chan struct{})
		d := r.read("d2")
		d.Clarity, d.ClarityReason = "no-model", ""
		r.write(d)
		r.c.Once(r.st.Dir(), "d2", func(s string) { told <- s })
		r.started(2)
		d.State = "withdrawn"
		r.write(d)
		close(r.runner.clarityRelease)
		r.c.Wait()
		if got := <-told; !strings.HasPrefix(want.told, "d2 wasn't") && got != "d2 changed while it was checked." {
			t.Errorf("%s: withdrawn meanwhile, told %q", out, got)
		}
		if d := r.read("d2"); d.State != "withdrawn" || d.Clarity != "no-model" {
			t.Errorf("%s: withdrawn meanwhile: %+v", out, d)
		}
		if p := r.prompts(); len(p) != 2 || !strings.HasPrefix(p[0], ClarityHead) {
			t.Errorf("%s: %d prompts", out, len(p))
		}
	}
}

// Low and straight back to high, before the checks it ended were settled: they
// still settle as on low, and nothing is taken.
func TestBackOnHighAtOnceStillSettlesWhatLowEnded(t *testing.T) {
	r := newRig(t)
	r.runner.clarityRelease, r.runner.release = make(chan struct{}), make(chan struct{})
	r.runner.clarityOut, r.runner.out = "OK", "easy-to-undo"
	r.addClarity("Where the config file lives", "s")
	r.add("easy-to-undo")
	clarity := r.c.Clarity(r.st.Dir(), "d1")
	r.c.Check(r.st.Dir(), "d2")
	r.started(2)
	r.c.Lock.Lock() // so neither can settle in between
	r.c.SetLow(true)
	r.c.SetLow(false)
	r.c.Lock.Unlock()
	r.c.Wait()
	reply, ok := clarity.Await(0, nil)
	if !ok || !strings.HasSuffix(reply.Text, lowText+lowWaitT) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "open" || d.Clarity != "no-model" || d.Checking || d.DecidedBy != "" {
		t.Errorf("%+v", d)
	}
	if d := r.read("d2"); d.State != "open" || d.Checking || d.DecidedBy != "" || !d.ImpactNoModel {
		t.Errorf("%+v", d)
	}
	if got := r.noted(); len(got) != 1 || !strings.Contains(got[0], "token use is low, so no model checked d2") {
		t.Errorf("notes %q", got)
	}
	if n := len(r.prompts()); n != 2 {
		t.Errorf("%d prompts, want the two ended", n)
	}
}

// Having its clarity checked doesn't take the mark off a call of Claude's whose
// impact nothing has checked.
func TestACheckAskedForLeavesTheImpactMarked(t *testing.T) {
	r := newRig(t)
	r.c.SetLow(true)
	r.addClarity("Where the config file lives", "s") // easy to undo
	r.clarity("d1")
	r.runner.clarityOut = "OK"
	r.c.Once(r.st.Dir(), "d1", func(string) {})
	r.c.Wait()
	if d := r.read("d1"); d.State != "open" || d.Clarity != "" || !d.ImpactNoModel {
		t.Errorf("%+v", d)
	}
}

// Low as the clarity check has answered: that one stands, and the impact, which
// nothing has checked, is marked.
func TestLowOnceTheClarityCheckHasPassedMarksTheImpact(t *testing.T) {
	r := newRig(t)
	r.c.SetLow(true)
	r.addClarity("Where the config file lives", "s") // easy to undo
	r.c.settleClarity(r.st.Dir(), "d1", nil, Verdict{}, true, Answered{}, false)
	if d := r.read("d1"); d.State != "open" || d.Clarity != "" || !d.ImpactNoModel || d.Checking {
		t.Errorf("%+v", d)
	}
	// On high neither a check that passes nor one that fails is marked so.
	for _, out := range []string{"easy-to-undo", "I'm not sure"} {
		r := newRig(t)
		r.add("easy-to-undo")
		r.runner.out = out
		r.c.Check(r.st.Dir(), "d1")
		r.c.Wait()
		if d := r.read("d1"); d.ImpactNoModel {
			t.Errorf("%s: %+v", out, d)
		}
	}
}
