package decisions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/check"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/spend"
)

func TestTokenUseIsKeptForTheHooks(t *testing.T) {
	data := t.TempDir()
	if lowTokenUse(data) {
		t.Error("low before InOut said so")
	}
	for _, x := range []struct {
		said string
		want bool
	}{{"low", true}, {"high", false}, {"low", true}, {"", false}, {"", false}} {
		keepTokenUse(data, tokenUse{x.said})
		if got := lowTokenUse(data); got != x.want {
			t.Errorf("%q: low is %v", x.said, got)
		}
	}
	if err := os.WriteFile(tokenUsePath(data), []byte("not JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	if lowTokenUse(data) {
		t.Error("a broken file is low")
	}
}

// InOut turns it low while serve runs: a question asked in chat that InOut
// doesn't flag is a notice to the person, once, and v has the model read one that opened unchecked, though low.
func TestServeOnLowTokenUse(t *testing.T) {
	was, wasSettle := checkRunner, settle
	checkRunner = func() check.Runner { return fakeCheck{clarity: "REFUSE title: a file's name"} }
	settle = 100 * time.Millisecond
	t.Cleanup(func() { checkRunner, settle = was, wasSettle })
	r := startServe(t, twoTabs)
	asked := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this?"})
	stop := func() {
		r.notify("claude/stop", map[string]any{"tab": "t1", "session": "s1", "cwd": r.home, "transcriptPath": asked})
	}
	told := func() int { return strings.Count(r.out.String(), "Claude asked you something in chat") }
	r.notify("tokenUse/changed", map[string]any{"tokenUse": "low"})
	waitFor(t, "low", func() bool { return lowTokenUse(r.dir) })
	stop()
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 0 {
		t.Errorf("the person was told %d times of one InOut flags", n)
	}
	asked = transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m2", "Should I push this? I've left the branch as it is."})
	r.notify("tokenUse/changed", map[string]any{"tokenUse": "high"})
	waitFor(t, "high", func() bool { return !lowTokenUse(r.dir) })
	stop()
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 0 {
		t.Errorf("on high the person was told %d times", n)
	}
	r.notify("tokenUse/changed", map[string]any{"tokenUse": "low"})
	waitFor(t, "low", func() bool { return lowTokenUse(r.dir) })
	stop()
	waitFor(t, "the notice", func() bool { return told() == 1 })
	stop() // the same message
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 1 {
		t.Errorf("told %d times of one message", n)
	}
	// Stop can come before the reply is in the transcript.
	late := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m3", "Should I merge it? The tests pass."})
	asked = transcript(t, [3]string{"user", "", "go"})
	stop()
	time.Sleep(20 * time.Millisecond)
	b, err := os.ReadFile(late)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(asked, b, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the late one's notice", func() bool { return told() == 2 })

	r.add(repo, choice("cfg.go", "s1", func(d *store.Decision) { d.Clarity = store.ClarityNoModel }))
	p, s := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "check", Folder: s.Decisions[0].Folder, ID: "d1"})
	p.until("what it found", func(s pane.Snapshot) bool {
		return len(s.Decisions) == 1 && s.Decisions[0].Clarity == "flagged" && s.Decisions[0].ClarityReason == "title: a file's name"
	})
	r.notify("tokenUse/changed", map[string]any{"tokenUse": "high"})
	waitFor(t, "high", func() bool { return !lowTokenUse(r.dir) })
}

type countedCheck struct {
	fakeCheck
	asked *atomic.Int32
}

func (c countedCheck) Run(ctx context.Context, p *spend.Permit, prompt string) (string, error) {
	c.asked.Add(1)
	return c.fakeCheck.Run(ctx, p, prompt)
}

// Started on low, the checks under way when serve last stopped aren't run again:
// both decisions wait for the person, and the hooks know it's low. On high the
// same start asks the model, so the count means something.
func TestServeStartedOnLowAsksNoModel(t *testing.T) {
	was, wasParams := checkRunner, initParams
	t.Cleanup(func() { checkRunner, initParams = was, wasParams })
	for _, use := range []string{"low", "high"} {
		var asked atomic.Int32
		checkRunner = func() check.Runner {
			return countedCheck{fakeCheck{clarity: "OK", impact: "easy-to-undo"}, &asked}
		}
		initParams = `{"tokenUse":"` + use + `"}`
		home, dir := t.TempDir(), shortDir(t)
		st := store.Open(filepath.Join(home, ".claude", "decisions", repo))
		for _, over := range []func(d *store.Decision){
			func(d *store.Decision) { d.State = store.StateClarityCheck },
			func(d *store.Decision) { d.Checking = true },
		} {
			d := choice("Which port", "s1", func(d *store.Decision) {
				d.Impact, d.Recommendation = "easy-to-undo", &store.Recommendation{Option: 1, Reason: "r"}
				over(d)
			})
			if err := st.Add(&d); err != nil {
				t.Fatal(err)
			}
		}
		startServeIn(t, home, dir, twoTabs, nil)
		settled := func(id string) *store.Decision {
			var d *store.Decision
			waitFor(t, use+": "+id+" settled", func() bool {
				var err error
				d, err = st.Read(id)
				return err == nil && d.State != store.StateClarityCheck && !d.Checking
			})
			return d
		}
		for _, id := range []string{"d1", "d2"} {
			d := settled(id)
			if low := use == "low"; low != (d.State == "open" && d.DecidedBy == "") {
				t.Errorf("%s: %s is %s, decided by %q", use, id, d.State, d.DecidedBy)
			}
		}
		if n := asked.Load(); (n == 0) != (use == "low") {
			t.Errorf("%s: %d models asked", use, n)
		}
		if lowTokenUse(dir) != (use == "low") {
			t.Errorf("%s: the hooks think low is %v", use, lowTokenUse(dir))
		}
	}
}

// On low InOut flags a reply whose last line ends in a question mark, as long as
// session records are on. The plugin can't see that setting, so with them off
// it tells the person of the same ones, and a last line that asks is missed.
func TestUnflaggedQuestion(t *testing.T) {
	for _, x := range []struct {
		says, reply string
		told        bool
	}{
		{"the question is last", "Should I push this to main?", false},
		{"the question is last, in bold", "It's built.\n\n**Should I push this to main?**", false},
		{"a sentence after it", "Should I push this to main? I've left the branch as it is.", true},
		{"a list, then a sentence", "1. Which shelf is it on?\n2. Who may open it?\n\nTell me which you'd like.", true},
		{"a list that ends in one", "1. Which shelf is it on?\n2. Who may open it?", false},
		{"in brackets, which InOut doesn't flag", "It's built. (Should I push this to main?)", true},
		{"shall I, then a sentence", "Shall I push this to main? I've left the branch as it is.", true},
		{"which, then a sentence", "Which port should it use? I'll wait for your answer.", true},
		{"a question, then code", "Shall I run this?\n\n```\nmake install\n```", true},
		{"an offer, then a sentence", "Want me to carry on? The tests pass.", true},
		{"a question mark only in code", "The `name?` field is optional.\n\n```\nis it set? yes\n```\n\nDone.", false},
		{"a question mark in a link", "It's at https://example.com/a?b=1 now.", false},
		{"nothing asked", "It's built and the tests pass.", false},
	} {
		path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", x.reply})
		key := unflaggedQuestion(hookInput{Session: "s1", Cwd: "/work/pantry", TranscriptPath: path})
		if (key == "m1") != x.told {
			t.Errorf("%s: key %q, want told %v", x.says, key, x.told)
		}
	}
}
