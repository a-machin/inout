package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// editLog is a transcript of edits of file, one a minute from hour.
func editLog(session, file string, hour, n int) string {
	var b strings.Builder
	for i := range n {
		at := fmt.Sprintf("2026-12-17T%02d:%02d:00Z", hour, i)
		fmt.Fprintf(&b, `{"type":"assistant","sessionId":%[1]q,"timestamp":%[2]q,"message":{"content":[{"type":"tool_use","id":"op%[4]d","name":"Edit","input":{"file_path":%[3]q,"old_string":"keep\nold%[4]d\ntail","new_string":"keep\nnew%[4]d\nextra%[4]d\ntail"}}]}}
{"type":"user","sessionId":%[1]q,"timestamp":%[2]q,"message":{"content":[{"type":"tool_result","tool_use_id":"op%[4]d"}]}}
`, session, at, file, i)
	}
	return b.String()
}

func changesWindow(t *testing.T) *harness {
	t.Helper()
	h := activityWindow(t)
	dir := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout")
	for name, data := range map[string]string{
		"session-a.jsonl": editLog("session-a", "/home/me/inout/alpha.go", 9, 1),
		"session-f.jsonl": editLog("session-f", "/home/me/inout/beta.go", 8, 2),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range h.m.allTabs {
		switch h.m.allTabs[i].ID {
		case "a":
			h.m.allTabs[i].Branch = "feat/palette"
		case "f":
			h.m.allTabs[i].Branch = "feat/drag"
		}
	}
	loadActivity(h, h.press("ctrl+b", "V"))
	return h
}

func changesPageOf(h *harness) *changesFloat {
	h.t.Helper()
	f, ok := h.m.shell.float.(*changesFloat)
	if !ok {
		h.t.Fatalf("the Changes page isn't up:\n%s", h.plain())
	}
	return f
}

func inTurn(t *testing.T, got string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := strings.Index(got[at:], w)
		if i < 0 {
			t.Fatalf("no %q after the ones before it:\n%s", w, got)
		}
		at += i + len(w)
	}
}

func TestChangesGroupsBySessionAndExpandsInPlace(t *testing.T) {
	h := changesWindow(t)
	inTurn(t, h.plain(), "feat/palette", "▸", "alpha.go", "+2 −1", "feat/drag", "beta.go", "beta.go")
	if strings.Contains(h.plain(), "old0") {
		t.Fatalf("a patch is expanded before it's asked for:\n%s", h.plain())
	}
	h.press("enter")
	inTurn(t, h.plain(), "▾", "alpha.go", "keep", "− old0", "+ new0", "+ extra0", "tail", "beta.go")
	h.press("enter")
	if strings.Contains(h.plain(), "old0") {
		t.Fatalf("enter again should fold it:\n%s", h.plain())
	}
	h.press("j", "enter")
	inTurn(t, h.plain(), "alpha.go", "feat/drag", "▾", "beta.go", "old1")
}

func TestChangesFiltersByBranchAndKeepsItsState(t *testing.T) {
	h := changesWindow(t)
	h.press("/")
	typeInto(h, "drag")
	h.press("enter", "enter")
	if got := h.plain(); strings.Contains(got, "alpha.go") || !strings.Contains(got, "old1") {
		t.Fatalf("filtered by branch:\n%s", got)
	}
	h.press("esc")
	loadActivity(h, h.press("ctrl+b", "V"))
	if got := h.plain(); strings.Contains(got, "alpha.go") || !strings.Contains(got, "old1") {
		t.Fatalf("the filter and the expanded edit are kept:\n%s", got)
	}
	// Another project has its own, and leaves this one's alone.
	loadActivity(h, h.m.openChanges("q"))
	if got := h.plain(); !strings.Contains(got, "outside.go") || strings.Contains(got, "/ drag") {
		t.Fatalf("the other project:\n%s", got)
	}
	loadActivity(h, h.m.openChanges("p"))
	if got := h.plain(); !strings.Contains(got, "/ drag") || strings.Contains(got, "alpha.go") {
		t.Fatalf("back again:\n%s", got)
	}
}

func TestChangesSplitNeedsWidth(t *testing.T) {
	h := changesWindow(t)
	h.press("enter", "s")
	if !containsLine(h, "old0", "new0") {
		t.Fatalf("split puts old and new side by side:\n%s", h.plain())
	}
	h.press("s")
	if containsLine(h, "old0", "new0") {
		t.Fatal("s again goes back to one column")
	}
	h.press("s")
	h.update(windowSize(80, 30))
	if containsLine(h, "old0", "new0") {
		t.Fatalf("a narrow page isn't split:\n%s", h.plain())
	}
}

func TestChangesGoesToTheSessionAndItsTimeline(t *testing.T) {
	h := changesWindow(t)
	loadActivity(h, h.press("t"))
	f, ok := h.m.shell.float.(*activityFloat)
	if !ok || !strings.HasPrefix(f.title, "Timeline") {
		t.Fatalf("t: %T", h.m.shell.float)
	}
	h.press("esc", "j", "o")
	if h.m.shell.float != nil || h.m.focused != "f" {
		t.Fatalf("o went to %q", h.m.focused)
	}
}

func TestTimelineStepsAndOpensAnEditInChanges(t *testing.T) {
	h := changesWindow(t)
	h.press("esc")
	h.m.SelectTab("f")
	loadActivity(h, h.press("ctrl+b", "Y"))
	h.press("enter")
	inTurn(t, h.plain(), "1 / 2", "new1")
	h.press("left") // the one before it
	inTurn(t, h.plain(), "2 / 2", "new0")
	h.press("l")
	inTurn(t, h.plain(), "1 / 2", "new1")
	h.press("h")
	loadActivity(h, h.press("c"))
	changesPageOf(h)
	got := h.plain()
	if !strings.Contains(got, "old0") || strings.Contains(got, "old1") {
		t.Fatalf("c opens Changes with that edit expanded:\n%s", got)
	}
}

// slowGit makes git a program that never answers, and puts the open
// sessions in a checkout.
func slowGit(t *testing.T, h *harness) (repo string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec /bin/sleep 600\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	repo = filepath.Join(t.TempDir(), "notes")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range h.m.allTabs {
		h.m.allTabs[i].Cwd, h.m.allTabs[i].Repo = repo, repo
	}
	return repo
}

// loadEdits runs the first of the page's two reads, the transcripts, to its end, and
// gives the one that asks git.
func loadEdits(t *testing.T, h *harness) (git tea.Cmd) {
	t.Helper()
	h.press("esc")
	f := &changesFloat{project: h.m.viewed()}
	h.m.OpenFloat(f)
	edits, git := f.reads(h.m)
	loadActivity(h, edits)
	return git
}

// The recorded edits show while git is still being asked, and the page says
// so when git doesn't answer.
func TestChangesDoesNotWaitForGit(t *testing.T) {
	h := changesWindow(t)
	was := gitWait
	gitWait = 200 * time.Millisecond
	t.Cleanup(func() { gitWait = was })
	slowGit(t, h)
	git := loadEdits(t, h)
	inTurn(t, h.plain(), "alpha.go", "ALSO CHANGED, BY A COMMAND OR ANOTHER EDITOR", "Asking git…")

	h.update(git())
	got := h.plain()
	inTurn(t, got, "git didn't answer · Claude sessions in open tabs", "alpha.go", "ALSO CHANGED, BY A COMMAND OR ANOTHER EDITOR", "git didn't answer for notes · r tries again")
	if strings.Contains(got, "Asking git…") {
		t.Fatalf("still asking:\n%s", got)
	}
}

// Closing the page, or reading it again, stops the git it had running.
func TestChangesStopsGitWithThePage(t *testing.T) {
	for _, key := range []string{"esc", "r"} {
		h := changesWindow(t)
		slowGit(t, h)
		git := loadEdits(t, h)
		done := make(chan tea.Msg, 1)
		go func() { done <- git() }()
		h.press(key)
		select {
		case msg := <-done:
			h.update(msg)
		case <-time.After(10 * time.Second):
			t.Fatalf("git still runs after %s", key)
		}
		if strings.Contains(h.plain(), "didn't answer") {
			t.Fatalf("%s: the stopped git's answer shows:\n%s", key, h.plain())
		}
	}
}

// At 80 columns the line at the top still says git didn't answer, and the end
// key goes past the last edit to git's part.
func TestChangesOnASmallWindow(t *testing.T) {
	h := changesWindow(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	f := changesPageOf(h)
	for i := range 30 {
		f.git.files = append(f.git.files, gitFile{"??", fmt.Sprint("/r/", i), fmt.Sprintf("new%d.md", i), "/r"})
	}
	f.settle()
	f.git.failed = []string{"notes"}
	inTurn(t, h.plain(), "git didn't answer", " 3 edits")
	if strings.Contains(h.plain(), "new29.md") {
		t.Fatal("the end shows already")
	}
	h.press("G")
	inTurn(t, h.plain(), "new29.md", "git didn't answer for notes")
}

// With files from more than one checkout, each says which it's in.
func TestChangesNamesTheCheckoutOfAFile(t *testing.T) {
	file := func(root string) gitFile { return gitFile{"??", root + "/new.md", "new.md", root} }
	for _, c := range []struct{ files, want []string }{
		{[]string{"/r/one"}, []string{"?? new.md"}},
		{[]string{"/r/one", "/r/two"}, []string{"?? new.md · one", "?? new.md · two"}},
		{[]string{"/a/app", "/b/app"}, []string{"?? new.md · a/app", "?? new.md · b/app"}},
		{[]string{"/r/one", "/r/recorded"}, []string{"?? new.md"}},
	} {
		f := &changesFloat{recorded: map[string]bool{"/r/recorded/new.md": true}}
		for _, root := range c.files {
			f.git.files = append(f.git.files, file(root))
		}
		f.settle()
		if !slices.Equal(f.unrecorded, c.want) {
			t.Errorf("%v: %q, want %q", c.files, f.unrecorded, c.want)
		}
	}
}

// A folder that's gone, a bare repo and a .git that isn't one don't lead up
// to the repo above, which may be the home folder.
func TestCheckouts(t *testing.T) {
	top := realPath(t.TempDir())
	mk := func(names ...string) {
		for _, n := range names {
			if err := os.MkdirAll(filepath.Join(top, n), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	touch := func(name string) {
		if err := os.WriteFile(filepath.Join(top, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk(".git", "app/.git", "app/sub", "wt", "bare.git/objects", "broken/.git")
	for _, n := range []string{".git/HEAD", "app/.git/HEAD", "wt/.git", "bare.git/HEAD"} {
		touch(n)
	}
	for dir, want := range map[string][]string{
		"app/sub": {top + "/app"}, "wt": {top + "/wt"}, "gone": nil, "bare.git": nil,
		"broken": {top}, // as git has it
	} {
		if got := checkouts([]string{filepath.Join(top, dir)}); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
}

// A checkout git is slow over doesn't take the others with it.
func TestChangesOneSlowCheckout(t *testing.T) {
	h := changesWindow(t)
	was := gitWait
	gitWait = 2 * time.Second
	t.Cleanup(func() { gitWait = was })
	repo := slowGit(t, h)
	quick := filepath.Join(filepath.Dir(repo), "quick")
	if err := os.MkdirAll(filepath.Join(quick, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(quick, ".git", "HEAD"), nil, 0o600)
	script := "#!/bin/sh\ncase \"$*\" in *notes*) exec /bin/sleep 600;; esac\nprintf '?? new.md\\0'\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h.m.allTabs[len(h.m.allTabs)-1].ProjectID = h.m.viewed()
	h.m.allTabs[len(h.m.allTabs)-1].Cwd = quick
	loadActivity(h, loadEdits(t, h))
	inTurn(t, h.plain(), "?? new.md", "git didn't answer for notes · r tries again")
}

// Leaving InOut stops it too, before the program ends.
func TestLeavingStopsChangesGit(t *testing.T) {
	h := changesWindow(t)
	slowGit(t, h)
	git := loadEdits(t, h)
	done := make(chan tea.Msg, 1)
	go func() { done <- git() }()
	for i := 0; h.m.gits.Load() == 0; i++ {
		if i > 1000 {
			t.Fatal("git never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.m.Left()
	if n := h.m.gits.Load(); n != 0 {
		t.Fatalf("%d still running", n)
	}
	<-done
}

// In the home folder, as a checkout, git isn't asked for the files it doesn't
// track: looking for them reads everything there.
func TestChangesInTheHomeFolder(t *testing.T) {
	h := changesWindow(t)
	bin, asked := t.TempDir(), filepath.Join(t.TempDir(), "asked")
	script := "#!/bin/sh\necho \"$@\" >> " + asked + "\nprintf ' M .zshrc\\0'\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := os.MkdirAll(filepath.Join(h.m.home, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.m.home, ".git", "HEAD"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range h.m.allTabs {
		h.m.allTabs[i].Cwd = h.m.home
	}
	h.update(loadEdits(t, h)())
	inTurn(t, h.plain(), "ALSO CHANGED", "M .zshrc", "New files in the home folder aren't listed")
	if b, _ := os.ReadFile(asked); !strings.Contains(string(b), "--untracked-files=no") || strings.Contains(string(b), "=all") {
		t.Fatalf("git was asked:\n%s", b)
	}
}

func TestChangesListsWhatTheCheckoutHasUnrecorded(t *testing.T) {
	was := gitWait
	gitWait = time.Minute // git can take seconds on a busy machine
	t.Cleanup(func() { gitWait = was })
	// Short, as a test's own temporary folder reads as a secret in a path.
	tmp, err := os.MkdirTemp("", "co")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	repo, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git: %v %s", err, out)
	}
	for _, name := range []string{"go.sum", "recorded.go"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte("x\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := changesWindow(t)
	h.press("esc")
	dir := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout")
	if err := os.WriteFile(filepath.Join(dir, "session-a.jsonl"), []byte(editLog("session-a", repo+"/recorded.go", 9, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range h.m.allTabs {
		if h.m.allTabs[i].ID == "a" {
			h.m.allTabs[i].Cwd, h.m.allTabs[i].Repo = repo, repo
		}
	}
	loadActivity(h, h.press("ctrl+b", "V"))
	got := h.plain()
	inTurn(t, got, "recorded.go", "ALSO CHANGED, BY A COMMAND OR ANOTHER EDITOR", "go.sum")
	if strings.Count(got, "recorded.go") != 1 {
		t.Fatalf("a recorded file is listed once:\n%s", got)
	}
	// The timeline's edit is the same one, though the page draws its path
	// from the checkout.
	h.press("esc")
	h.m.SelectTab("a")
	loadActivity(h, h.press("ctrl+b", "Y"))
	h.press("enter")
	loadActivity(h, h.press("c"))
	if got := h.plain(); !strings.Contains(got, "old0") {
		t.Fatalf("c didn't open the edit:\n%s", got)
	}
}

func TestPaletteOpensAProjectsChanges(t *testing.T) {
	h := changesWindow(t)
	h.press("esc", "ctrl+alt+p")
	typeInto(h, "changes")
	found := false
	for _, it := range h.m.paletteResults() {
		found = found || it.kind == palChanges && it.project == "p"
	}
	if !found {
		t.Fatalf("no row for the project's changes: %+v", h.m.paletteResults())
	}
}
