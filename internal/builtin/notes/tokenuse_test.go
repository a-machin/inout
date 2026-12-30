package notes

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (h *fakeHost) tokenUse(level string) {
	h.notify("tokenUse/changed", map[string]any{"tokenUse": level})
}

// ran is whether the fake claude in logs has been run.
func ran(logs string) bool {
	_, err := os.Stat(filepath.Join(logs, "argv"))
	return err == nil
}

// On low a turn writes no record and an Ask no card, one asked for by hand
// is written, and back on high the next turn writes one.
func TestLowWritesNoRecordButOneAskedFor(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Fix the deploy"}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "deploy", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.tokenUse("low")
	h.stop("t1", project, "")
	time.Sleep(200 * time.Millisecond)
	if ran(logs) {
		t.Fatal("a turn ran a model on low")
	}

	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})
	eventually(t, "the record asked for", func() bool { return recordTitle(project, noteOf(h, 0)) == "Fix the deploy" })

	if err := os.Remove(filepath.Join(logs, "argv")); err != nil {
		t.Fatal(err)
	}
	h.tokenUse("high")
	time.Sleep(200 * time.Millisecond)
	if ran(logs) {
		t.Fatal("going back to high made up for the turn")
	}
	h.stop("t1", project, "")
	eventually(t, "the next turn's record", func() bool { return ran(logs) })
}

// Going to low while a record is being written ends it, and nothing is
// written or tried again.
func TestLowEndsARecordBeingWritten(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Fix the deploy"}))
	t.Setenv("FAKE_SLEEP", "3")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "deploy", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)
	h.stop("t1", project, "")
	eventually(t, "the run to start", func() bool { return ran(logs) })
	h.tokenUse("low")
	time.Sleep(4 * time.Second)
	if got := recordTitle(project, noteOf(h, 0)); got != "" {
		t.Fatalf("wrote %q after going to low", got)
	}
}

// Low leaves a record the user asked for going, so asking again meanwhile runs
// nothing more.
func TestLowDoesntPayTwiceForARecordAskedFor(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Fix the deploy"}))
	t.Setenv("FAKE_SLEEP", "2")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "deploy", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)
	h.stop("t1", project, "")
	eventually(t, "the turn's run", func() bool { return ran(logs) })
	eventually(t, "the turn's record", func() bool { return recordTitle(project, noteOf(h, 0)) == "Fix the deploy" })

	again := func() {
		h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})
	}
	os.Remove(filepath.Join(logs, "argv"))
	again()
	eventually(t, "the run asked for", func() bool { return ran(logs) })
	os.Remove(filepath.Join(logs, "argv"))
	h.tokenUse("low")
	time.Sleep(100 * time.Millisecond)
	again()
	time.Sleep(3 * time.Second)
	if ran(logs) {
		t.Fatal("asking again while it was going ran another")
	}
}

// A question at the end of a reply still flags the tab, with no model.
func TestLowStillFlagsAQuestion(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, "")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "deploy", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)
	h.tokenUse("low")
	path := filepath.Join(t.TempDir(), "asks.jsonl")
	text := `{"type":"user","message":{"role":"user","content":"tidy it"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Tidied.\n\nShall I push it?"}]}}
`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	h.notify("claude/stop", map[string]any{"tab": "t1", "session": "s1", "cwd": project, "transcriptPath": path})
	h.wait("the flag", "tab/flag", func(p map[string]any) bool { return p["tab"] == "t1" && p["text"] == "Shall I push it?" })
	stop := func() {
		h.notify("claude/stop", map[string]any{"tab": "t1", "session": "s1", "cwd": project, "transcriptPath": path})
	}
	stop()
	time.Sleep(200 * time.Millisecond)
	if n := h.count("tab/flag", nil); n != 1 {
		t.Fatalf("%d flags for one turn", n)
	}
	h.prompt("t1", "<b>not yet</b>, tidy it more", "")
	stop()
	eventually(t, "a flag once it's asked again", func() bool { return h.count("tab/flag", nil) == 2 })
	if ran(logs) {
		t.Fatal("it ran a model")
	}

	// A record of this turn asked for by hand, and slow: by the time it's
	// written the user has replied and been asked again.
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Slow", "for_you": "Shall I push it?"}))
	t.Setenv("FAKE_SLEEP", "2")
	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})
	eventually(t, "the record to start", func() bool { return ran(logs) })
	h.prompt("t1", "not yet", "")
	stop()
	eventually(t, "the third turn's flag", func() bool { return h.count("tab/flag", nil) == 3 })
	h.rowDetail("the slow record", "Slow")
	if n := h.count("tab/flag", nil); n != 3 {
		t.Fatalf("%d flags once the slow record is written, want 3", n)
	}
}
