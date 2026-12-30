package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/paths"
)

func TestImproveRunAsksTheServer(t *testing.T) {
	improveHome(t)
	var got string
	var answer error
	old := call
	call = func(_ context.Context, op, _ string, args, out any) error {
		b, _ := json.Marshal(args)
		got = op + " " + string(b)
		if answer == nil {
			*out.(*string) = "2026-W52"
		}
		return answer
	}
	t.Cleanup(func() { call = old })
	code, out, errOut := runImprove("run", "--force")
	if code != 0 || out != "2026-W52\n" || errOut != "" || got != `improve-run {"force":true}` {
		t.Errorf("exit %d, %q, %q, asked %s", code, out, errOut, got)
	}
	if runImprove("run"); got != `improve-run {"force":false}` {
		t.Errorf("asked %s", got)
	}
	answer = errors.New("run 2026-W52 is still going")
	if code, _, errOut = runImprove("run"); code != 1 || !strings.Contains(errOut, "still going") {
		t.Errorf("exit %d, %q", code, errOut)
	}
	if code, _, _ = runImprove("run", "now"); code != 2 {
		t.Errorf("exit %d for an argument it doesn't take", code)
	}
}

func TestImproveReadyAndStatus(t *testing.T) {
	improveHome(t)
	code, out, _ := runImprove("status")
	if code != 0 || !strings.HasPrefix(out, "No runs yet.\nThe next is due ") {
		t.Errorf("exit %d, %q", code, out)
	}
	ctx := context.Background()
	s, err := repo.Open().StartRun(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := improve.UpdateRun(ctx, s.ID, func(r *improve.Run) error { r.State, r.Started = improve.Analysing, &now; return nil }); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runImprove("ready", s.ID); code != 1 || !strings.Contains(errOut, "summary.md") {
		t.Errorf("exit %d, %q", code, errOut)
	}
	putFile(t, filepath.Join(s.Tree, ".claude/CLAUDE.md"), "new\n"+strings.Repeat("line\n", 30))
	if out, err := exec.Command("git", "-C", s.Tree, "commit", "-qam", "x").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	putFile(t, filepath.Join(paths.ImprovementRun(s.ID), "summary.md"), "## Highlights\n- x\n\n## Changes\n- `.claude/CLAUDE.md` hunk 1: y\n")
	if code, out, errOut := runImprove("ready", s.ID); code != 0 || out != "Run "+s.ID+" is ready: 1 change to review.\n" {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	if code, out, _ := runImprove("status"); code != 0 || !strings.HasPrefix(out, s.ID+": ready, 1 change in 1 file (0 accepted, 0 rejected)\n") {
		t.Errorf("exit %d, %q", code, out)
	}
	code, out, _ = runImprove("status", "--json")
	var st map[string]any
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st["state"] != "ready" || st["changes"] != 1.0 || st["next"] == nil {
		t.Errorf("exit %d, %q, %v", code, out, err)
	}
	if code, _, _ := runImprove("ready"); code != 2 {
		t.Errorf("exit %d with no run named", code)
	}
	for why, want := range map[string]string{improve.StoppedByLow: "stopped", "no digest": "failed"} {
		if err := improve.UpdateRun(ctx, s.ID, func(r *improve.Run) error { r.State, r.Error = improve.Failed, why; return nil }); err != nil {
			t.Fatal(err)
		}
		if _, out, _ := runImprove("status"); !strings.HasPrefix(out, s.ID+": "+want+": "+why+"\n") {
			t.Errorf("ended by %q: %q", why, out)
		}
	}
	os.WriteFile(paths.Settings(), []byte(`{"improvements":{"enabled":false}}`), 0o600)
	if _, out, _ := runImprove("status"); !strings.HasSuffix(out, "The weekly run is off (improvements.enabled).\n") {
		t.Errorf("%q", out)
	}
}

func TestImproveStatusWithAMistakeInTheDay(t *testing.T) {
	improveHome(t)
	putFile(t, paths.Settings(), `{"improvements": {"day": "fridya"}}`)
	code, out, errOut := runImprove("status")
	if code != 0 || strings.Contains(out, "due") || strings.Contains(out, "is off") || !strings.Contains(errOut, "improvements.day") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	putFile(t, paths.Settings(), `{"improvements": {"day": "friday"}, "scrollback": "x"}`)
	if _, out, errOut := runImprove("status"); !strings.Contains(out, "The next is due Friday") || errOut != "" {
		t.Errorf("another setting's mistake: %q, %q", out, errOut)
	}
}
