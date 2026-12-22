package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// memoryNow is the morning of 22 December in New Zealand, when it is still
// the 21st in UTC, so a test fails if the day is worked out in UTC.
var memoryNow = time.Date(2026, 12, 22, 9, 30, 0, 0, time.FixedZone("NZDT", 13*60*60))

// memoryArchived is the projects the tests know: "old" is archived, "open"
// isn't, and any other id isn't a project at all.
func memoryArchived(id string) bool { return id != "open" }

func TestTidyMemory(t *testing.T) {
	const top = "# Harness memory\n\n## For good\n- Writers stop at the draft. (until 2020-01-01)\n- No end here\n\n## For now\n"
	for _, tt := range []struct{ name, in, want, ended string }{
		{"the last day itself stays",
			top + "- a (until 2026-12-22)\n", top + "- a (until 2026-12-22)\n", ""},
		{"the day after goes",
			top + "- a (until 2026-12-21)\n- b (until 2026-12-23)\n", top + "- b (until 2026-12-23)\n", "- a (until 2026-12-21)\n"},
		{"an archived project goes, an open one stays",
			top + "- a (until project old is archived)\n- b (until project open is archived)\n",
			top + "- b (until project open is archived)\n", "- a (until project old is archived)\n"},
		{"an id in backticks and a full stop are read the same",
			top + "- a (until project `open` is archived)\n- b (until 2026-12-31).\n",
			top + "- a (until project `open` is archived)\n- b (until 2026-12-31).\n", ""},
		{"no end gets two weeks",
			top + "- a\n- b  \n", top + "- a (until 2027-01-05)\n- b (until 2027-01-05)\n", ""},
		{"an end that can't be read gets two weeks",
			top + "- a (until 2026-02-30)\n- b (until Friday)\n",
			top + "- a (until 2026-02-30) (until 2027-01-05)\n- b (until Friday) (until 2027-01-05)\n", ""},
		{"indented lines go with their entry",
			top + "- a (until 2026-12-01)\n  more\n\n\tand more\n- b (until 2026-12-31)\n  kept\n",
			top + "- b (until 2026-12-31)\n  kept\n", "- a (until 2026-12-01)\n  more\n\n\tand more\n"},
		{"the end can be on the last indented line",
			top + "- a\n  more (until 2026-12-01)\n- b\n  more (until 2026-12-31)\n",
			top + "- b\n  more (until 2026-12-31)\n", "- a\n  more (until 2026-12-01)\n"},
		{"the entry's own line comes before a line under it",
			top + "- a (until 2026-12-31)\n  - b (until 2026-12-01)\n",
			top + "- a (until 2026-12-31)\n  - b (until 2026-12-01)\n", ""},
		{"no end, with lines under it",
			top + "- a\n  more\n", top + "- a (until 2027-01-05)\n  more\n", ""},
		{"text outside entries and later headings stay",
			top + "Some words\n\n- a (until 2026-12-01)\n\n### Sub\n- b (until 2026-12-01)\n## Later\n- c (until 2026-12-01)\n- d\n",
			top + "Some words\n\n\n### Sub\n## Later\n- c (until 2026-12-01)\n- d\n",
			"- a (until 2026-12-01)\n- b (until 2026-12-01)\n"},
		{"no newline at the end",
			top + "- b (until 2026-12-31)\n- a (until 2026-12-01)", top + "- b (until 2026-12-31)\n", "- a (until 2026-12-01)\n"},
		{"no newline at the end, no end date",
			top + "- a", top + "- a (until 2027-01-05)", ""},
		{"Windows line ends are kept",
			"## For now\r\n- a\r\n- b (until 2026-12-31)\r\n", "## For now\r\n- a (until 2027-01-05)\r\n- b (until 2026-12-31)\r\n", ""},
		{"no For now heading",
			"# Harness memory\n\n## 2026-12-05\n- a (until 2026-12-01)\n- b  \n\n", "# Harness memory\n\n## 2026-12-05\n- a (until 2026-12-01)\n- b  \n\n", ""},
		{"empty", "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ended := tidyMemory(tt.in, memoryNow, memoryArchived)
			if got != tt.want {
				t.Errorf("memory.md is\n%q\nwant\n%q", got, tt.want)
			}
			if ended != tt.ended {
				t.Errorf("ended\n%q\nwant\n%q", ended, tt.ended)
			}
		})
	}
}

// memoryFolder is a folder with memory as its memory.md.
func memoryFolder(t *testing.T, memory string) string {
	t.Helper()
	dir := t.TempDir()
	writeMemory(t, filepath.Join(dir, "memory.md"), memory)
	return dir
}

func writeMemory(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantMemoryFile(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Fatalf("%s is\n%q\nwant\n%q", filepath.Base(path), b, want)
	}
}

// A second tidy on the same day adds under that day's heading; the next
// day's gets its own.
func TestTidyHarnessMemoryMovesEntriesToTheEndedFile(t *testing.T) {
	dir := memoryFolder(t, "## For now\n- a (until 2026-12-01)\n- b (until 2026-12-31)\n")
	memory, ended := filepath.Join(dir, "memory.md"), filepath.Join(dir, "memory-ended.md")
	tidy := func(now time.Time) {
		t.Helper()
		if err := tidyHarnessMemory(dir, now, memoryArchived); err != nil {
			t.Fatal(err)
		}
	}
	tidy(memoryNow)
	wantMemoryFile(t, memory, "## For now\n- b (until 2026-12-31)\n")
	wantMemoryFile(t, ended, "## Ended 2026-12-22\n- a (until 2026-12-01)\n")

	writeMemory(t, memory, "## For now\n- c (until 2026-12-02)\n")
	tidy(memoryNow)
	wantMemoryFile(t, ended, "## Ended 2026-12-22\n- a (until 2026-12-01)\n- c (until 2026-12-02)\n")

	writeMemory(t, memory, "## For now\n- d (until 2026-12-02)\n")
	tidy(memoryNow.AddDate(0, 0, 1))
	wantMemoryFile(t, ended, "## Ended 2026-12-22\n- a (until 2026-12-01)\n- c (until 2026-12-02)\n\n## Ended 2026-12-23\n- d (until 2026-12-02)\n")
}

// A memory with nothing to change isn't written, so its time stays.
func TestTidyHarnessMemoryLeavesAnUnchangedFileAlone(t *testing.T) {
	for _, text := range []string{
		"# Harness memory\n\n## 2026-12-05\n- a (until 2026-12-01)\n- b",
		"## For now\n- a (until 2026-12-31)\n",
	} {
		dir := memoryFolder(t, text)
		path := filepath.Join(dir, "memory.md")
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := tidyHarnessMemory(dir, memoryNow, memoryArchived); err != nil {
			t.Fatal(err)
		}
		wantMemoryFile(t, path, text)
		after, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
			t.Fatalf("memory.md was written though nothing in %q ends", text)
		}
		if _, err := os.Stat(filepath.Join(dir, "memory-ended.md")); !os.IsNotExist(err) {
			t.Fatalf("memory-ended.md: %v, want it not made", err)
		}
	}
}

// blockWrite makes writing path fail: a folder that isn't empty is where
// its temporary file goes.
func blockWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path+".tmp", "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestTidyHarnessMemoryFailingLosesNothing(t *testing.T) {
	const text = "## For now\n- a (until 2026-12-01)\n"
	t.Run("writing the ended file", func(t *testing.T) {
		dir := memoryFolder(t, text)
		blockWrite(t, filepath.Join(dir, "memory-ended.md"))
		if err := tidyHarnessMemory(dir, memoryNow, memoryArchived); err == nil {
			t.Fatal("no error")
		}
		wantMemoryFile(t, filepath.Join(dir, "memory.md"), text)
	})
	t.Run("reading the ended file", func(t *testing.T) {
		dir := memoryFolder(t, text)
		if err := os.Mkdir(filepath.Join(dir, "memory-ended.md"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := tidyHarnessMemory(dir, memoryNow, memoryArchived); err == nil {
			t.Fatal("no error")
		}
		wantMemoryFile(t, filepath.Join(dir, "memory.md"), text)
	})
	t.Run("between the two writes", func(t *testing.T) {
		dir := memoryFolder(t, text)
		blockWrite(t, filepath.Join(dir, "memory.md"))
		if err := tidyHarnessMemory(dir, memoryNow, memoryArchived); err == nil {
			t.Fatal("no error")
		}
		wantMemoryFile(t, filepath.Join(dir, "memory.md"), text)
		wantMemoryFile(t, filepath.Join(dir, "memory-ended.md"), "## Ended 2026-12-22\n- a (until 2026-12-01)\n")
	})
}

// Both ways a harness starts tidy its memory first, going by the server's
// own projects.
func TestHarnessStartsTidyTheMemory(t *testing.T) {
	srv, ts, argvFile := standingServer(t)
	now := time.Now()
	srv.clock = func() time.Time { return now }
	open, err := srv.work.Create("Still going", "", now)
	if err != nil {
		t.Fatal(err)
	}
	done, err := srv.work.Create("All done", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive(done.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.Harness(), 0o700); err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(paths.Harness(), "memory.md")
	kept := "## For now\n- a (until project " + open.ID + " is archived)\n"
	writeMemory(t, memory, kept+"- b (until project "+done.ID+" is archived)\n- c (until project never-was is archived)\n")
	id, _ := startedHarness(t, srv, ts, argvFile, now)
	wantMemoryFile(t, memory, kept)

	writeMemory(t, memory, kept+"- d (until 2020-01-01)\n")
	srv.openHarness("w", now.Add(time.Hour))
	fakeClaudeArgv(t, argvFile)
	if srv.tabs.harnessID() != id {
		t.Fatal("the harness changed tab")
	}
	wantMemoryFile(t, memory, kept)
	b, err := os.ReadFile(filepath.Join(paths.Harness(), "memory-ended.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\n- b (", "\n- c (", "\n- d ("} {
		if strings.Count(string(b), want) != 1 {
			t.Errorf("memory-ended.md is %q, want one %q", b, want)
		}
	}
}

func TestHarnessStartsWhenItsMemoryCantBeTidied(t *testing.T) {
	srv, _, _ := harnessTabServer(t)
	if err := os.MkdirAll(paths.Harness(), 0o700); err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(paths.Harness(), "memory.md")
	writeMemory(t, memory, "## For now\n- a (until 2020-01-01)\n")
	blockWrite(t, filepath.Join(paths.Harness(), "memory-ended.md"))
	if srv.ensureHarness() == "" {
		t.Fatal("the harness didn't start")
	}
	wantMemoryFile(t, memory, "## For now\n- a (until 2020-01-01)\n")
}

// When the project list couldn't be read, InOut starts with an empty one. A
// project that still has its folder isn't taken for one that never was.
func TestProjectOverWithTheProjectListLost(t *testing.T) {
	srv, _, _ := standingServer(t)
	if err := os.MkdirAll(paths.ProjectDir("still-going"), 0o700); err != nil {
		t.Fatal(err)
	}
	if srv.projectOver("still-going") {
		t.Error("a project with a folder counts as over")
	}
	if !srv.projectOver("never-was") {
		t.Error("a project with no folder doesn't count as over")
	}
	srv.work = nil
	if srv.projectOver("never-was") {
		t.Error("a project counts as over with no project list open")
	}
}
