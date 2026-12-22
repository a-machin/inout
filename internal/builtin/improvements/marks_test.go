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
	x.shows(t, "This includes 1 to hooks and permissions.")
}

func TestEverythingLeftLeavesSettingsOut(t *testing.T) {
	x := open(t, 137, 40)
	x.press("r", "E")
	got := x.marked()
	if len(got) != 4 || got[settingsJSON+" s1"] != "" || got[claudeMD+" c1"] != rejected {
		t.Errorf("marks %v", got)
	}
	x.shows(t, "1 change to hooks and permissions is left for you to look at.")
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
	x.shows(t, "Wrote 1 change to your files. 1 couldn't be applied, marked below.")
	if len(x.marks) != 0 {
		t.Errorf("marks %v", x.marks)
	}
}

func TestFailedApplyKeepsTheMarks(t *testing.T) {
	x := open(t, 137, 40)
	x.im.err = errors.New("the disk is full")
	x.press("a", "enter", "y")
	x.shows(t, "Couldn't apply: the disk is full")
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
	x.shows(t, "1 change you'd marked has been rewritten or dropped, so its mark is off.")
	if got := x.marked(); !reflect.DeepEqual(got, map[string]string{claudeMD + " c2": rejected}) {
		t.Errorf("marks %v", got)
	}
	x = open(t, 137, 40)
	x.press("a", "enter")
	rewrite(x)
	x.hides(t, "y/n")
	x.shows(t, "1 change you'd marked has been rewritten or dropped, so its mark is off.")
}
