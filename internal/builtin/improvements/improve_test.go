package improvements

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestApplyArgs(t *testing.T) {
	got := applyArgs("2026-W52", Choice{Head: "abc", Accept: []Ref{{".claude/CLAUDE.md", 2}, {"b.md", 1}}, Reject: []Ref{{".claude/CLAUDE.md", 3}}})
	want := strings.Fields("improve apply 2026-W52 --hunks .claude/CLAUDE.md:2,b.md:1 --reject .claude/CLAUDE.md:3 --head abc --json")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	got = applyArgs("2026-W52", Choice{Head: "abc", Reject: []Ref{{"b.md", 1}}})
	if want = strings.Fields("improve apply 2026-W52 --reject b.md:1 --head abc --json"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

// script is a stand-in for inout that logs each run's arguments, then does
// body.
func script(t *testing.T, body string) (c command, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	bin := filepath.Join(dir, "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\" >> '"+log+"'\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return command{bin}, log
}

func TestCommandRunsApplyOnce(t *testing.T) {
	c, log := script(t, `printf '%s' '{"commit":"f00","accepted":[{"path":"a.md","hunk":2}],"rejected":[{"path":"a.md","hunk":3}],"skipped":[{"path":"b.md","hunk":1,"reason":"the file has changed"}],"state":"ready"}'`)
	got, err := c.Apply("2026-W52", Choice{Head: "abc", Accept: []Ref{{"a.md", 2}, {"b.md", 1}}, Reject: []Ref{{"a.md", 3}}})
	if err != nil {
		t.Fatal(err)
	}
	want := Applied{Commit: "f00", Accepted: []Ref{{"a.md", 2}}, Rejected: []Ref{{"a.md", 3}}, Skipped: []Skip{{"b.md", 1, "the file has changed"}}, State: "ready"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	b, _ := os.ReadFile(log)
	if string(b) != "improve apply 2026-W52 --hunks a.md:2,b.md:1 --reject a.md:3 --head abc --json\n" {
		t.Errorf("ran %q", b)
	}
}

func TestCommandDiff(t *testing.T) {
	c, log := script(t, `printf '%s' '{"id":"2026-W52","head":"abc","files":[{"path":".claude/settings.json","status":"modified","closerLook":true,"hunks":[{"hunk":1,"id":"s1","header":"@@","text":"@@\n+x\n","verdict":"rejected"}]}]}'`)
	d, err := c.Diff("2026-W52")
	if err != nil {
		t.Fatal(err)
	}
	if d.Head != "abc" || !d.Files[0].CloserLook || d.Files[0].Hunks[0].Verdict != rejected {
		t.Errorf("diff %+v", d)
	}
	if b, _ := os.ReadFile(log); string(b) != "improve diff 2026-W52 --json\n" {
		t.Errorf("ran %q", b)
	}
}

func TestCommandSaysWhatWentWrong(t *testing.T) {
	c, _ := script(t, `echo "inout improve: no run 2026-W52" >&2; exit 1`)
	if _, err := c.Diff("2026-W52"); err == nil || err.Error() != "inout improve: no run 2026-W52" {
		t.Errorf("error %v", err)
	}
	// A failure after writing says so on a line before the last.
	c, _ = script(t, `printf 'the changes are in the files\nsaving the verdicts: disk full\n' >&2; exit 1`)
	if _, err := c.Apply("2026-W52", Choice{}); err == nil || err.Error() != "the changes are in the files; saving the verdicts: disk full" {
		t.Errorf("error %v", err)
	}
	c, _ = script(t, `printf 'bad change\n\nUsage: inout improve\n' >&2; exit 2`)
	if _, err := c.Apply("2026-W52", Choice{}); err == nil || err.Error() != "bad change" {
		t.Errorf("error %v", err)
	}
	c, _ = script(t, `echo "the session has committed since" >&2; exit 3`)
	if _, err := c.Apply("2026-W52", Choice{}); !errors.Is(err, errMoved) {
		t.Errorf("error %v", err)
	}
}

// A diff that hangs is given up on, and an apply never is: it may have
// written files already.
func TestOnlyADiffIsCutOff(t *testing.T) {
	was := diffWait
	diffWait = 300 * time.Millisecond
	t.Cleanup(func() { diffWait = was })
	c, _ := script(t, "exec sleep 5")
	if _, err := c.Diff("2026-W52"); err == nil || err.Error() != "inout improve took too long" {
		t.Errorf("diff: %v", err)
	}
	c, _ = script(t, `sleep 1; printf '{"commit":"f00"}'`)
	if a, err := c.Apply("2026-W52", Choice{}); err != nil || a.Commit != "f00" {
		t.Errorf("apply: %+v, %v", a, err)
	}
}

// Closing the tab hangs up its process group, which an apply part way through
// writing files mustn't be in.
func TestApplyHasItsOwnProcessGroup(t *testing.T) {
	c, _ := script(t, `printf '{"commit":"%s"}' "$(ps -o pgid= -p $$ | tr -d ' ')"`)
	a, err := c.Apply("2026-W52", Choice{})
	if err != nil || a.Commit == "" || a.Commit == strconv.Itoa(syscall.Getpgrp()) {
		t.Errorf("group %q, the tab's is %d, %v", a.Commit, syscall.Getpgrp(), err)
	}
}
