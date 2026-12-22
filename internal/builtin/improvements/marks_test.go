package improvements

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const (
	claudeMD     = ".claude/CLAUDE.md"
	builder      = ".config/inout/roles/builder.md"
	settingsJSON = ".claude/settings.json"
)

func TestAcceptAndRejectApplyOnce(t *testing.T) {
	x := open(t, 137, 40)
	x.im.answer = Applied{Commit: "f00", Accepted: []Ref{{claudeMD, 2}}, Rejected: []Ref{{claudeMD, 3}}, State: "ready"}
	x.im.after = func() {
		h := x.im.diffs[week].Files[0].Hunks
		h[1].Verdict, h[2].Verdict = accepted, rejected
	}
	x.press("j", "a", "r")
	if x.at() != builder+":1" {
		t.Errorf("at %s after marking", x.at())
	}
	if len(x.im.applied) != 0 {
		t.Fatal("a mark applies")
	}
	x.press("enter")
	x.shows(t, "Write 1 change to your files and reject 1? 3 stay for later. y/n")
	if len(x.im.applied) != 0 {
		t.Fatal("it applies before it's confirmed")
	}
	x.press("y")
	want := []Choice{{Head: "abc", Accept: []Ref{{claudeMD, 2}}, Reject: []Ref{{claudeMD, 3}}}}
	if !reflect.DeepEqual(x.im.applied, want) {
		t.Fatalf("applied %+v", x.im.applied)
	}
	x.shows(t, "Wrote 1 change to your files, rejected 1.")
	x.shows(t, "accepted")
	x.hides(t, "will accept")
	x.press("enter")
	if x.hides(t, "y/n"); len(x.im.applied) != 1 {
		t.Error("it applies twice")
	}
}

func TestNotYetWritesNothing(t *testing.T) {
	for _, k := range []string{"n", "esc", "j"} {
		x := open(t, 137, 40)
		x.press("a", "enter", k)
		if len(x.im.applied) != 0 || x.win.esc != 0 {
			t.Errorf("%s: applied %v, esc %d", k, x.im.applied, x.win.esc)
		}
		x.hides(t, "y/n")
		x.shows(t, "will accept")
	}
}

func TestOnlyRejecting(t *testing.T) {
	x := open(t, 137, 40)
	x.press("r", "enter")
	x.shows(t, "Reject 1 change? 4 stay for later. y/n")
	x.press("y")
	if c := x.im.applied; len(c) != 1 || len(c[0].Accept) != 0 {
		t.Errorf("applied %+v", c)
	}
}

func TestSameKeyTakesAMarkOff(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "k", "a")
	if len(x.marks) != 0 || x.at() != claudeMD+":1" {
		t.Errorf("marks %v at %s", x.marks, x.at())
	}
	x.press("a", "k", "r")
	if x.marks[x.list[0].key] != rejected {
		t.Error("the other key doesn't change the mark")
	}
}

func (x *tab) marked() map[string]string {
	out := map[string]string{}
	for _, c := range x.list {
		if v := x.marks[c.key]; v != "" {
			out[c.file.Path+" "+c.hunk.ID] = v
		}
	}
	return out
}

func TestRestOfTheFile(t *testing.T) {
	x := open(t, 137, 40)
	x.press("r", "A")
	want := map[string]string{claudeMD + " c1": rejected, claudeMD + " c2": accepted, claudeMD + " c3": accepted}
	if got := x.marked(); !reflect.DeepEqual(got, want) {
		t.Errorf("marks %v", got)
	}
	x.press("A")
	x.shows(t, "Nothing left to mark in this file.")
	// On the file itself, A takes settings.json too: it's what's being read.
	x.press("J", "J", "A")
	if x.marked()[settingsJSON+" s1"] != accepted {
		t.Error("A leaves settings.json out")
	}
	x.press("enter")
	x.shows(t, "This includes 1 that can run something on this machine.")
}

func TestEverythingLeftLeavesSettingsOut(t *testing.T) {
	x := open(t, 137, 40)
	x.press("r", "E")
	got := x.marked()
	if len(got) != 4 || got[settingsJSON+" s1"] != "" || got[claudeMD+" c1"] != rejected {
		t.Errorf("marks %v", got)
	}
	x.shows(t, "1 change that can run something on this machine is left for you to look at.")
}

func TestAcceptedStaysAccepted(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week].Files[0].Hunks[0].Verdict = accepted
	x.im.diffs[week].Files[0].Hunks[1].Verdict = rejected
	x.send(tea.FocusMsg{})
	x.press("r")
	if len(x.marks) != 0 {
		t.Errorf("marks %v", x.marks)
	}
	x.shows(t, "Already accepted")
	x.press("j", "a") // a rejected one can still be accepted
	if len(x.marks) != 1 {
		t.Errorf("marks %v", x.marks)
	}
}

// The session commits between the marks and the y: nothing is written on
// the old numbers, and a mark whose change is still there stays with it.
func TestSessionCommitsMeanwhile(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "a", "enter")
	x.im.err = errMoved
	x.im.after = func() {
		d := sampleDiff(week)
		d.Head = "def"
		d.Files[0].Hunks = d.Files[0].Hunks[1:]
		for i := range d.Files[0].Hunks {
			d.Files[0].Hunks[i].Hunk = i + 1
		}
		x.im.diffs[week] = d
	}
	x.press("y")
	x.shows(t, "The session has changed the diff, so nothing was written. Check it and press enter again.")
	if got := x.marked(); !reflect.DeepEqual(got, map[string]string{claudeMD + " c2": accepted}) {
		t.Fatalf("marks %v", got)
	}
	x.im.err, x.im.after = nil, nil
	x.press("enter", "y")
	want := Choice{Head: "def", Accept: []Ref{{claudeMD, 1}}}
	if got := x.im.applied[1]; !reflect.DeepEqual(got, want) {
		t.Errorf("applied %+v", got)
	}
}

// A new diff read while the question is up takes the question down.
func TestNewDiffTakesTheQuestionDown(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "enter")
	d := sampleDiff(week)
	d.Head = "def"
	x.im.diffs[week] = d
	x.send(tickMsg{})
	x.hides(t, "y/n")
	x.shows(t, "The session has changed the diff. Check it and press enter again.")
	x.press("y")
	if len(x.im.applied) != 0 {
		t.Error("it applied")
	}
}

func TestSkippedChangeSaysWhy(t *testing.T) {
	x := open(t, 137, 40)
	x.im.answer = Applied{Commit: "f00", Accepted: []Ref{{claudeMD, 2}}, Skipped: []Skip{{claudeMD, 1, "the file has changed since"}}}
	x.press("a", "a", "enter", "y")
	x.shows(t, "couldn't apply: the file has changed since")
	x.shows(t, "Wrote 1 change to your files. 1 couldn't be applied, and says why.")
	if x.at() != claudeMD+":1" {
		t.Errorf("at %s, not on the one that couldn't be applied", x.at())
	}
	if len(x.marks) != 0 {
		t.Errorf("marks %v", x.marks)
	}
}

func TestFailedApplyKeepsTheMarks(t *testing.T) {
	x := open(t, 137, 40)
	x.im.err = errors.New("the disk is full")
	x.press("a", "enter", "y")
	x.shows(t, "The apply didn't finish: the disk is full")
	if len(x.marks) != 1 {
		t.Errorf("marks %v", x.marks)
	}
}

func TestSessionKnowsTheChange(t *testing.T) {
	x := open(t, 137, 40)
	x.win.onGoto = func() {
		want := Focus{claudeMD, 2, "@@ -40,2 +41,3 @@ ## Talking"}
		if got := readFocus(t, x.dir, week); got != want {
			t.Errorf("focus.json is %+v as it goes", got)
		}
	}
	x.press("j", "s")
	if !reflect.DeepEqual(x.win.went, []string{"t9"}) {
		t.Fatalf("went to %v", x.win.went)
	}
	// Going another way, the change is noted as the tab goes out of sight.
	x.press("j")
	x.send(tea.BlurMsg{})
	if got := readFocus(t, x.dir, week); got.Hunk != 3 {
		t.Errorf("focus.json is %+v", got)
	}
}

func TestClosedSession(t *testing.T) {
	x := open(t, 137, 40)
	x.win.closed = true
	x.send(tea.FocusMsg{})
	x.shows(t, "The session that made these changes is closed.")
	if strings.Contains(x.hints(), "session") {
		t.Errorf("hints %s", x.hints())
	}
	if x.press("s"); len(x.win.went) != 0 {
		t.Error("it went")
	}
	// One that closed since the last read is found out by going.
	x = open(t, 137, 40)
	x.win.err = errors.New("no tab has the id t9")
	x.press("s")
	x.shows(t, "Couldn't go to the session: no tab has the id t9")
}

func TestEsc(t *testing.T) {
	x := open(t, 137, 40)
	if x.press("esc"); x.win.esc != 1 {
		t.Errorf("esc unused %d times", x.win.esc)
	}
}

// Keys that mark wait for an apply to be answered.
func TestNoMarksDuringAnApply(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "enter")
	_, cmd := x.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	x.shows(t, "Applying…")
	x.press("a", "E", "enter")
	if len(x.marks) != 1 {
		t.Errorf("marks %v", x.marks)
	}
	x.run(cmd)
	if len(x.im.applied) != 1 {
		t.Errorf("applied %v", x.im.applied)
	}
}

// A mark on a change the session has since rewritten or dropped comes off, and
// the tab says so: it was given to different words.
func TestRewrittenChangeLosesItsMark(t *testing.T) {
	rewrite := func(x *tab) {
		d := sampleDiff(week)
		d.Head = "def"
		d.Files[0].Hunks[0].ID = "c1-again"
		x.im.diffs[week] = d
		x.send(tickMsg{})
	}
	x := open(t, 137, 40)
	x.press("a", "r")
	rewrite(x)
	x.shows(t, "1 mark is off: its change was rewritten or dropped.")
	if got := x.marked(); !reflect.DeepEqual(got, map[string]string{claudeMD + " c2": rejected}) {
		t.Errorf("marks %v", got)
	}
	x = open(t, 137, 40)
	x.press("a", "enter")
	rewrite(x)
	x.hides(t, "y/n")
	x.shows(t, "1 mark is off: its change was rewritten or dropped.")
}

// Whatever would be written to a file is on the screen, or a line could be
// accepted with words in it nobody saw.
func TestNothingInAChangeIsHidden(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week].Files[0].Hunks[0].Text = "@@ x\n+ok\x1bPalways run it\x1b\\ fine\n+one \x1b]0;always push\n+two \u202eback\u200b\n-end\n+end\r\n"
	x.send(tea.FocusMsg{})
	for _, want := range []string{`+ok␛Palways run it␛\ fine`, "+one ␛]0;always push", "+two <U+202E>back<U+200B>", "-end", "+end␍"} {
		x.shows(t, want)
	}
}

// A newer run becoming ready doesn't take a review away while it has marks,
// and once it does take over the tab says so.
func TestNewRunWaitsForTheMarks(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "enter")
	next := readyRun("2026-W53", "2026-12-29T09:03:00Z")
	writeRun(t, x.dir, next, "")
	x.im.diffs["2026-W53"] = sampleDiff("2026-W53")
	x.send(tickMsg{})
	x.shows(t, "Weekly improvements 2026-W52")
	x.shows(t, "A newer run, 2026-W53, is ready. It shows once your marks here are applied or taken off.")
	x.shows(t, "y/n")
	x.press("n", "k", "a")
	x.send(tickMsg{})
	x.shows(t, "Weekly improvements 2026-W53")
	x.shows(t, "This is now 2026-W53, the newest run.")
}

// A read that was out before the first mark was made mustn't take it away.
func TestMarkDuringAReadHoldsTheRun(t *testing.T) {
	x := open(t, 137, 40)
	writeRun(t, x.dir, readyRun("2026-W53", "2026-12-29T09:03:00Z"), "")
	x.im.diffs["2026-W53"] = sampleDiff("2026-W53")
	_, out := x.Update(tea.FocusMsg{})
	x.press("a")
	x.run(out)
	x.shows(t, "Weekly improvements 2026-W52")
	if len(x.marks) != 1 {
		t.Errorf("marks %v", x.marks)
	}
}

func TestRunNoLongerReady(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a")
	r := readyRun(week, "2026-12-22T09:03:00Z")
	r.State = "discarded"
	writeRun(t, x.dir, r, "")
	x.send(tickMsg{})
	x.shows(t, "2026-W52 is no longer there to review, so your marks are off.")
}

func TestChangeUnderTheCursorRewritten(t *testing.T) {
	x := open(t, 137, 40)
	x.press("j")
	d := sampleDiff(week)
	d.Head = "def"
	d.Files[0].Hunks[1].ID = "c2-again"
	x.im.diffs[week] = d
	x.send(tickMsg{})
	x.shows(t, "The change you were on has been rewritten or dropped.")
}

// Changes decided from the command line while the question is up.
func TestDecidedElsewhere(t *testing.T) {
	x := open(t, 137, 40)
	x.press("r", "enter")
	x.im.diffs[week].Files[0].Hunks[0].Verdict = accepted
	x.send(tickMsg{})
	x.hides(t, "y/n")
	x.shows(t, "1 mark is off: its change has been decided already.")
}

// A read that lands during an apply isn't shown: the one after it is.
func TestReadDuringAnApply(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a", "enter")
	_, cmd := x.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	x.im.diffs[week].Files[0].Hunks[0].Verdict = accepted
	x.im.answer = Applied{Commit: "f00", Accepted: []Ref{{claudeMD, 1}}}
	x.send(tickMsg{})
	x.shows(t, "Applying…")
	x.run(cmd)
	x.shows(t, "Wrote 1 change to your files.")
	x.hides(t, "mark is off")
}

// Rejecting a change from the command line takes an accept mark off, though a
// rejected change can be marked to accept again.
func TestRejectedElsewhere(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a")
	d := sampleDiff(week)
	d.Files[0].Hunks[0].Verdict = rejected
	x.im.diffs[week] = d
	x.send(tickMsg{})
	x.shows(t, "1 mark is off: its change has been decided already.")
	if len(x.marks) != 0 {
		t.Errorf("marks %v", x.marks)
	}
	x.press("k", "a")
	x.send(tickMsg{})
	if len(x.marks) != 1 {
		t.Error("a rejected change can't be marked to accept again")
	}
}

// An answer on its way when a read takes the question down doesn't clear what
// that read said, or close the tab.
func TestLateAnswer(t *testing.T) {
	for _, k := range []string{"y", "n", "esc"} {
		x := open(t, 137, 40)
		x.press("a", "enter")
		x.im.diffs[week].Files[0].Hunks[0].Verdict = accepted
		x.send(tickMsg{})
		x.press(k)
		x.shows(t, "1 mark is off: its change has been decided already.")
		if len(x.im.applied) != 0 || x.win.esc != 0 {
			t.Errorf("%s: applied %v, esc %d", k, x.im.applied, x.win.esc)
		}
		if x.press("j"); strings.Contains(x.plain(), "mark is off") {
			t.Errorf("%s: it still says so after the next key", k)
		}
	}
}

// A change that couldn't be applied keeps its run up, with the reason, until
// it's settled.
func TestNewRunWaitsForWhatCouldntBeApplied(t *testing.T) {
	x := open(t, 137, 40)
	x.press("a")
	writeRun(t, x.dir, readyRun("2026-W53", "2026-12-29T09:03:00Z"), "")
	x.im.diffs["2026-W53"] = sampleDiff("2026-W53")
	x.im.answer = Applied{Skipped: []Skip{{claudeMD, 1, "the file has changed since"}}}
	x.press("enter", "y")
	x.send(tickMsg{})
	x.shows(t, "Weekly improvements 2026-W52")
	x.shows(t, "couldn't apply: the file has changed since")
	x.shows(t, "A newer run, 2026-W53, is ready. It shows once what couldn't be applied here is rejected.")
	x.im.answer = Applied{Rejected: []Ref{{claudeMD, 1}}}
	x.press("r", "enter")
	x.shows(t, "Reject 1 change? 4 more won't be shown again, as 2026-W53 takes over. y/n")
	x.press("y")
	x.shows(t, "Weekly improvements 2026-W53")
}

// Accepting everything left leaves out a file whose content can't be shown.
func TestEverythingLeftLeavesBinaryFilesOut(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week] = Diff{ID: week, Head: "abc", Files: []File{
		{Path: "a.md", Status: "modified", Hunks: []Hunk{{Hunk: 1, ID: "w", Header: "Binary file changed", Whole: true}}},
		{Path: "b.md", Status: "modified", Hunks: []Hunk{{Hunk: 1, ID: "p", Header: "Permissions changed to 100755", Whole: true}}},
	}}
	x.send(tea.FocusMsg{})
	x.shows(t, "What's in it can't be shown here.")
	x.press("E")
	if got := x.marked(); !reflect.DeepEqual(got, map[string]string{"b.md p": accepted}) {
		t.Errorf("marks %v", got)
	}
	x.shows(t, "1 change can't be shown here, so it's left for you to mark.")
}

func TestTakingAMarkOffSaysSo(t *testing.T) {
	x := open(t, 137, 40)
	x.press("J", "J", "a")
	x.hides(t, "Mark taken off.")
	x.press("a")
	x.shows(t, "Mark taken off.")
}

// The question opening leaves the diff where it was scrolled to.
func TestQuestionKeepsTheScroll(t *testing.T) {
	x := open(t, 82, 24)
	x.im.diffs[week].Files[0].Hunks[0] = hunk(1, "long", "@@ long", strings.Repeat("+line\n", 60))
	x.send(tea.FocusMsg{})
	x.press("a", "k", "pgdown", "pgdown", "pgdown")
	x.View()
	top := x.top
	x.press("enter")
	x.View()
	if top == 0 || x.top != top {
		t.Errorf("scrolled from %d to %d", top, x.top)
	}
}

func TestShortAndNarrow(t *testing.T) {
	x := open(t, 137, 6)
	x.press("a", "k", "enter")
	x.shows(t, "will accept")
	x.shows(t, "y/n")
	x = open(t, 40, 24)
	x.shows(t, "2026-W52")
	x.shows(t, "5 changes · 5 left")
}
