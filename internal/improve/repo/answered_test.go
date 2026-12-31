package repo

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/improve"
)

// answered is a run whose one change, to line 10, was answered with c. The
// session has since changed the file to hold later too.
func answered(t *testing.T, c Choice, later map[int]string) run {
	t.Helper()
	f := newFixture(t)
	f.write(claudeMD, numbered(40, nil))
	r := f.start()
	r.propose(claudeMD, numbered(40, map[int]string{10: "ten\n"}))
	r.save()
	r.apply(c)
	r.propose(claudeMD, numbered(40, later))
	r.save()
	return r
}

var (
	accept = Choice{Accept: []Pick{{claudeMD, 1}}}
	reject = Choice{Reject: []Pick{{claudeMD, 1}}}
)

// Git makes edits this close together one change, which has no answer yet.
func TestAChangeBesideAnAcceptedOneCanBeAccepted(t *testing.T) {
	for _, line := range []int{11, 13, 20} {
		t.Run(fmt.Sprint(line), func(t *testing.T) {
			all := map[int]string{10: "ten\n", line: "later\n"}
			r := answered(t, accept, all)
			// An edit by hand elsewhere stays, and moves the lines.
			r.write(claudeMD, "by hand\n"+r.read(claudeMD))
			a := r.apply(Choice{All: true})
			if want := "by hand\n" + numbered(40, all); len(a.Accepted) != 1 || len(a.Skipped) != 0 || a.State != improve.Applied || r.read(claudeMD) != want {
				t.Fatalf("%+v\n%s", a, r.read(claudeMD))
			}
			// And once more, on top of both.
			all[line+1] = "last\n"
			r.propose(claudeMD, numbered(40, all))
			r.save()
			a = r.apply(Choice{All: true})
			if want := "by hand\n" + numbered(40, all); len(a.Accepted) != 1 || a.State != improve.Applied || r.read(claudeMD) != want {
				t.Fatalf("again: %+v\n%s", a, r.read(claudeMD))
			}
		})
	}
}

func TestAddingBelowAnAcceptedAddition(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, numbered(20, nil))
	ten := "line " + strings.Repeat("i", 10) + "\n"
	r := f.start()
	r.propose(claudeMD, numbered(20, map[int]string{10: ten + "added\n"}))
	r.save()
	r.apply(Choice{All: true})
	want := numbered(20, map[int]string{10: ten + "added\nmore\n"})
	r.propose(claudeMD, want)
	r.save()
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 1 || r.read(claudeMD) != want {
		t.Fatalf("%+v\n%s", a, r.read(claudeMD))
	}
}

func TestAddingToAnAcceptedNewFile(t *testing.T) {
	const skill = ".claude/skills/a/SKILL.md"
	f := newFixture(t)
	f.write(claudeMD, "x\n")
	r := f.start()
	r.propose(skill, "one\n")
	r.save()
	r.apply(Choice{All: true})
	r.propose(skill, "one\ntwo\n")
	r.save()
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 1 || a.State != improve.Applied || r.read(skill) != "one\ntwo\n" {
		t.Fatalf("%+v\n%s", a, r.read(skill))
	}
}

// What the user did to those lines since is never written over, and nor is
// an accepted change the session has taken back, as the diff doesn't show it.
func TestAChangeBesideAnAcceptedOneThatDoesNotFit(t *testing.T) {
	both := map[int]string{10: "ten\n", 13: "later\n"}
	for name, c := range map[string]struct {
		later map[int]string
		hand  map[int]string
	}{
		"the accepted line edited by hand": {both, map[int]string{10: "mine\n"}},
		"a line between edited by hand":    {both, map[int]string{10: "ten\n", 12: "mine\n"}},
		"a line added between by hand":     {both, map[int]string{10: "ten\nmine\n"}},
		"the accepted change taken back":   {map[int]string{13: "later\n"}, map[int]string{10: "ten\n"}},
		"the accepted change rewritten":    {map[int]string{10: "other\n"}, map[int]string{10: "ten\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := answered(t, accept, c.later)
			r.write(claudeMD, numbered(40, c.hand))
			a := r.apply(Choice{All: true})
			if len(a.Accepted) != 0 || len(a.Skipped) != 1 || r.read(claudeMD) != numbered(40, c.hand) {
				t.Errorf("%+v\n%s", a, r.read(claudeMD))
			}
		})
	}
}

// Two accepted changes that the session made one, then parted again: what is
// left of them is in the file already.
func TestPartOfAnAcceptedChangeIsAccepted(t *testing.T) {
	r := answered(t, accept, map[int]string{10: "ten\n", 13: "later\n"})
	r.apply(Choice{All: true})
	r.propose(claudeMD, numbered(40, map[int]string{13: "later\n"}))
	r.save()
	if h := r.diff().Files[0].Hunks; len(h) != 1 || h[0].Verdict != improve.Accepted {
		t.Errorf("%+v", h)
	}
}

func TestAChangeBesideARejectedOneIsMarked(t *testing.T) {
	for _, line := range []int{11, 13, 20} {
		t.Run(fmt.Sprint(line), func(t *testing.T) {
			r := answered(t, reject, map[int]string{10: "ten\n", line: "later\n"})
			joined := line != 20
			h := r.diff().Files[0].Hunks
			if h[0].RejectedBefore != joined || len(h) == 2 && h[1].RejectedBefore {
				t.Fatalf("%+v", h)
			}
			for _, c := range []Choice{{All: true}, {Files: []string{claudeMD}}} {
				a := r.apply(c)
				if strings.Contains(r.read(claudeMD), "ten\n") {
					t.Fatalf("%+v wrote the rejected line", c)
				}
				if joined && (!slices.Equal(a.Skipped, []SkippedPick{{Pick{claudeMD, 1}, rejectedHere}}) || a.State != improve.Ready) {
					t.Errorf("%+v: %+v", c, a)
				}
			}
			if !joined {
				return
			}
			// By its number, the user has seen what it is.
			if a := r.apply(accept); len(a.Accepted) != 1 || a.State != improve.Applied {
				t.Errorf("%+v", a)
			}
			run, err := improve.ReadRun(r.ID)
			if err != nil || len(run.Verdicts) != 1 || run.Verdicts[0].Verdict != improve.Accepted {
				t.Errorf("the rejection is still there: %+v, %v", run.Verdicts, err)
			}
		})
	}
}

func TestARejectedChangeRewrittenIsMarked(t *testing.T) {
	r := answered(t, reject, map[int]string{10: "reworded\n"})
	if h := r.diff().Files[0].Hunks; len(h) != 1 || !h[0].RejectedBefore {
		t.Errorf("%+v", h)
	}
}

// Once the rejected change is out of the branch, a change next to it is only
// that.
func TestARejectedChangePutBackMarksNothing(t *testing.T) {
	r := answered(t, reject, map[int]string{11: "later\n"})
	if h := r.diff().Files[0].Hunks; len(h) != 1 || h[0].RejectedBefore {
		t.Errorf("%+v", h)
	}
}

// A run.json from before verdicts said which lines they were on.
func TestVerdictsWithoutParts(t *testing.T) {
	r := answered(t, reject, map[int]string{10: "ten\n", 37: "last\n"})
	err := improve.UpdateRun(context.Background(), r.ID, func(run *improve.Run) error {
		if len(run.Verdicts) != 1 || !slices.Equal(run.Verdicts[0].Parts, []improve.Part{{From: 10, Count: 1, Text: "ten\n"}}) {
			t.Errorf("%+v", run.Verdicts)
		}
		run.Verdicts[0].Parts = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if h := r.diff().Files[0].Hunks; h[0].Verdict != improve.Rejected || h[0].RejectedBefore {
		t.Errorf("%+v", h)
	}
}

// A rejection with no lines to know it by covers the whole file, so what the
// session makes of the file next isn't taken unasked.
func TestARejectedWholeFileIsntTakenWhenItChanges(t *testing.T) {
	const p = ".claude/skills/s/x.md"
	for name, c := range map[string]struct{ base, one, two string }{
		"binary, then another":       {"\x00a", "\x00b", "\x00c"},
		"text, then binary":          {"a\nb\n", "a\nREJ\n", "a\nREJ\n\x00"},
		"binary, then text":          {"a\nb\n", "a\nREJ\x00\n", "a\nREJ\n"},
		"a new empty file, then not": {"", "", "REJ\n"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write(claudeMD, "x\n")
			if c.base != "" {
				f.write(p, c.base)
			}
			r := f.start()
			r.propose(p, c.one)
			r.save()
			r.apply(Choice{Reject: []Pick{{p, 1}}})
			r.propose(p, c.two)
			r.save()
			if h := r.diff().Files[0].Hunks[0]; !h.RejectedBefore {
				t.Errorf("not marked: %+v", h)
			}
			a := r.apply(Choice{All: true})
			if len(a.Accepted) != 0 || len(a.Skipped) != 1 || a.Skipped[0].Reason != rejectedHere {
				t.Errorf("accepted %v, skipped %v", a.Accepted, a.Skipped)
			}
			data, err := os.ReadFile(f.path(p))
			if c.base == "" && !os.IsNotExist(err) || string(data) != c.base {
				t.Errorf("file %q %v", data, err)
			}
			// By its number it's still the user's to take.
			if a = r.apply(Choice{Accept: []Pick{{p, 1}}}); len(a.Accepted) != 1 {
				t.Errorf("by number: %+v", a)
			}
		})
	}
}

func TestARewordedAcceptedChangeSaysSo(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "a\nb\nc\n")
	r := f.start()
	r.propose(claudeMD, "a\nACC\nc\n")
	r.save()
	r.apply(Choice{All: true})
	r.propose(claudeMD, "a\nACC2\nc\n")
	r.save()
	a := r.apply(Choice{All: true})
	if len(a.Skipped) != 1 || !strings.Contains(a.Skipped[0].Reason, "accepted an earlier version") {
		t.Fatalf("%+v", a)
	}
}
