package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

const keysGo = "package src\n\nfunc handleKey() {\n\ta := 1\n\tb := 2\n}\n\nfunc draw() {\n\tc := 3\n}\n"

// twoSessions is a repo with sessions "login" and "photo" in a worktree each,
// what compares them, and a count of the times the marks changed.
func twoSessions(t *testing.T) (p *samePlaces, login, photo string, changes func() int) {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	gitIn(t, repo, "init", "-q", "-b", "main")
	must(t, os.WriteFile(filepath.Join(repo, "keys.go"), []byte(keysGo), 0o600))
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "keys")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	login, photo = filepath.Join(dir, "login"), filepath.Join(dir, "photo")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "login", login)
	gitIn(t, repo, "worktree", "add", "-q", "-b", "photo-upload", photo)

	var mu sync.Mutex
	n := 0
	var reads sync.WaitGroup
	closed, done := false, make(chan struct{})
	p = &samePlaces{
		changed: func() { mu.Lock(); n++; mu.Unlock() },
		begin: func() bool {
			mu.Lock()
			defer mu.Unlock()
			if closed {
				return false
			}
			reads.Add(1)
			return true
		},
		end:  reads.Done,
		done: done,
		now:  time.Now,
		low:  func() bool { return false },
		in:   map[string]string{}, repos: map[string]*sameRepo{}, told: map[[3]string]bool{},
	}
	p.tabs = func() []*Tab { return sessionsIn(login, photo) }
	t.Cleanup(func() { mu.Lock(); closed = true; mu.Unlock(); close(done); reads.Wait() })
	return p, login, photo, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func sessionsIn(login, photo string) []*Tab {
	return []*Tab{
		{Record: store.TabRecord{ID: "login", Name: "Login page", Kind: "claude", Cwd: login}},
		{Record: store.TabRecord{ID: "photo", Name: "Photo upload", Kind: "claude", Cwd: photo}},
		{Record: store.TabRecord{ID: "zsh", Name: "zsh", Kind: "shell", Cwd: photo}},
	}
}

// change puts new in place of old in keys.go in dir, as tab's Claude would,
// and gives what it was told before.
func changeKeys(t *testing.T, p *samePlaces, tab, dir, old, new string) string {
	t.Helper()
	file := filepath.Join(dir, "keys.go")
	data, err := os.ReadFile(file)
	must(t, err)
	e := claude.Event{Name: "PreToolUse", ToolName: "Edit", Edit: &claude.Edit{File: file, Spans: sameplace.Replaced(file, string(data), old, new, false)}}
	told := p.hook(tab, e)
	must(t, os.WriteFile(file, []byte(strings.Replace(string(data), old, new, 1)), 0o600))
	p.hook(tab, claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	return told
}

// marksBecome waits until tab's marks are want.
func marksBecome(t *testing.T, p *samePlaces, login, photo, tab string, want []protocol.SamePlace) {
	t.Helper()
	eventually(t, 10*time.Second, "the marks", func() bool {
		return sameMarks(map[string][]protocol.SamePlace{tab: p.all(sessionsIn(login, photo))[tab]}, map[string][]protocol.SamePlace{tab: want})
	})
}

// known waits until what tab's folder has changed has been read.
func known(t *testing.T, p *samePlaces, root string) {
	t.Helper()
	eventually(t, 10*time.Second, "the changes to be read", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, r := range p.repos {
			if tree := r.known.trees[root]; tree != nil && len(tree.Files()) > 0 && !r.reading {
				return true
			}
		}
		return false
	})
}

func TestSamePlaceIsSaidOnceAndMarked(t *testing.T) {
	p, login, photo, changes := twoSessions(t)
	if told := changeKeys(t, p, "photo", photo, "a := 1", "a := 10"); told != "" {
		t.Fatalf("the first to edit was told %q", told)
	}
	known(t, p, photo)

	told := changeKeys(t, p, "login", login, "b := 2", "b := 20")
	want := "InOut: another session, Photo upload, has unmerged changes to the same function (handleKey) in keys.go, last changed just now on branch photo-upload. Your edit goes ahead, and this is said once for this file."
	if told != want {
		t.Fatalf("told\n%s\nwant\n%s", told, want)
	}
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})
	marksBecome(t, p, login, photo, "photo", []protocol.SamePlace{{Tab: "login", File: "keys.go", Func: "handleKey"}})

	// Once for the pair: not again to either.
	if told := changeKeys(t, p, "login", login, "b := 20", "b := 21"); told != "" {
		t.Errorf("told again %q", told)
	}
	if told := changeKeys(t, p, "photo", photo, "a := 10", "a := 11"); told != "" {
		t.Errorf("the other was told too %q", told)
	}
	eventually(t, 10*time.Second, "the windows to be told of the marks", func() bool { return changes() > 0 })

	// A closed session takes its mark with it at once.
	if marks := p.all(sessionsIn(login, photo)[:1]); len(marks) != 0 {
		t.Errorf("with photo closed: %v", marks)
	}
}

func TestSamePlaceLeavesOtherFunctionsAlone(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	// Both have the same comment added too, which is no clash either.
	for _, dir := range []string{login, photo} {
		file := filepath.Join(dir, "keys.go")
		must(t, os.WriteFile(file, []byte(strings.Replace(keysGo, "func draw", strings.Repeat("// more\n", 9)+"func draw", 1)), 0o600))
	}
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	if told := changeKeys(t, p, "login", login, "c := 3", "c := 30"); told != "" {
		t.Errorf("told %q", told)
	}
}

// A merge, by any session, clears the marks.
func TestSamePlaceGoesOnceMerged(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	changeKeys(t, p, "login", login, "b := 2", "b := 20")
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})

	gitIn(t, photo, "commit", "-q", "-am", "photo")
	gitIn(t, photo, "update-ref", "refs/heads/main", "refs/heads/photo-upload")
	p.hook("photo", claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	marksBecome(t, p, login, photo, "login", nil)
}

// With one session in the repo, git is never asked.
func TestOneSessionIsntRead(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	p.tabs = func() []*Tab { return sessionsIn(login, photo)[:1] }
	changeKeys(t, p, "login", login, "a := 1", "a := 10")
	eventually(t, 10*time.Second, "the read to end", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, r := range p.repos {
			return !r.ended.IsZero() && !r.reading && len(r.known.trees) == 0
		}
		return false
	})
}

// A session that edits in another worktree of its repo is counted there.
func TestSessionWorksWhereItEdits(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	p.in["login"] = photo
	for _, o := range p.openIn(p.tabs()) {
		if o.root != photo {
			t.Errorf("%s is in %s, want %s", o.name, o.root, photo)
		}
	}
	p.in["login"] = t.TempDir()
	if got := p.openIn(p.tabs())[0].root; got != login {
		t.Errorf("after an edit outside git it's in %s, want %s", got, login)
	}
}

// On low no session is told, but the marks are still made. Back on high it's
// told, as it never was.
func TestSamePlaceOnLowTokenUse(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	low := true
	p.low = func() bool { return low } // only asked on this goroutine
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	if told := changeKeys(t, p, "login", login, "b := 2", "b := 20"); told != "" {
		t.Errorf("on low it was told %q", told)
	}
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})
	low = false
	if told := changeKeys(t, p, "login", login, "b := 20", "b := 21"); !strings.Contains(told, "Photo upload") {
		t.Errorf("back on high it was told %q", told)
	}
}

// Whether a session is told goes by the token use setting, as it is now.
func TestSamePlaceGoesByTokenUse(t *testing.T) {
	gate := spend.New(spend.Low)
	p := newSamePlaces(&Server{spend: gate})
	if !p.low() {
		t.Error("on low a session would be told")
	}
	gate.Set(spend.High)
	if p.low() {
		t.Error("on high no session would be told")
	}
}

// A merge made from the main checkout, by a session that has edited nothing
// there, clears the marks too.
func TestSamePlaceGoesOnceMergedFromTheMainCheckout(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	_, repo := sameplace.Find(login)
	repo = filepath.Dir(repo)
	p.tabs = func() []*Tab {
		return append(sessionsIn(login, photo), &Tab{Record: store.TabRecord{ID: "main", Name: "Recipe app", Kind: "claude", Cwd: repo}})
	}
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	changeKeys(t, p, "login", login, "b := 2", "b := 20")
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})
	gitIn(t, photo, "commit", "-q", "-am", "photo")
	gitIn(t, repo, "merge", "-q", "photo-upload")
	p.hook("main", claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	marksBecome(t, p, login, photo, "login", nil)
}

// With two sessions in one folder and the first closed, the other is named.
func TestSamePlaceNamesTheOneStillOpen(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	second := &Tab{Record: store.TabRecord{ID: "photo2", Name: "Photo sizes", Kind: "claude", Cwd: photo}}
	var closed atomic.Bool // the reads in the background ask too
	p.tabs = func() []*Tab {
		tabs := append(sessionsIn(login, photo), second)
		if closed.Load() {
			tabs = slices.Delete(tabs, 1, 2)
		}
		return tabs
	}
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	changeKeys(t, p, "login", login, "b := 2", "b := 20")
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})
	p.mu.Lock()
	clear(p.told)
	p.mu.Unlock()
	closed.Store(true)
	if told := changeKeys(t, p, "login", login, "b := 20", "b := 21"); !strings.Contains(told, "Photo sizes") {
		t.Errorf("it was told %q", told)
	}
}

// A file edited in a worktree that has gone doesn't place its session in the
// checkout the worktree was inside.
func TestSamePlaceWhenAWorktreeHasGone(t *testing.T) {
	p, login, _, _ := twoSessions(t)
	_, repo := sameplace.Find(login)
	repo = filepath.Dir(repo)
	p.in["login"] = filepath.Join(repo, "worktrees", "old")
	if got := p.openIn(p.tabs()); got[0].root != login {
		t.Errorf("it's placed in %s", got[0].root)
	}
}

// A session started in one worktree that edits in another stays placed there
// when the folder it edited in is moved.
func TestSamePlaceAfterItsFolderMoved(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	p.hook("login", claude.Event{Name: "PreToolUse", ToolName: "Write", Edit: &claude.Edit{File: filepath.Join(photo, "old", "new.go")}})
	if got := p.openIn(p.tabs()); got[0].root != photo {
		t.Errorf("it's placed in %s, started in %s", got[0].root, login)
	}
}

// Both started from a branch that isn't merged, as sessions building on a batch
// do: a clash is still found, and the batch's own changes aren't one.
func TestSamePlaceOnASharedBranch(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	gitIn(t, login, "commit", "-q", "--allow-empty", "-m", "batch")
	gitIn(t, photo, "merge", "-q", "login")
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	if told := changeKeys(t, p, "login", login, "b := 2", "b := 20"); !strings.Contains(told, "Photo upload") {
		t.Errorf("told %q", told)
	}
	marksBecome(t, p, login, photo, "photo", []protocol.SamePlace{{Tab: "login", File: "keys.go", Func: "handleKey"}})
}

// The main checkout may have the user's own edits: a session there counts only
// once it has edited a file in it.
func TestMainCheckoutCountsOnceEdited(t *testing.T) {
	p, login, _, _ := twoSessions(t)
	_, repo := sameplace.Find(login)
	p.tabs = func() []*Tab { return sessionsIn(login, filepath.Dir(repo)) }
	if got := p.openIn(p.tabs()); len(got) != 2 || got[0].apart || !got[1].apart {
		t.Errorf("before it edits: %+v", got)
	}
	p.in["photo"] = filepath.Dir(repo)
	if got := p.openIn(p.tabs()); len(got) != 2 || got[1].apart {
		t.Errorf("after: %+v", got)
	}
}

func TestAgoText(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Second: "just now", 40 * time.Minute: "40m ago", 3 * time.Hour: "3h ago", 50 * time.Hour: "2d ago",
	} {
		if got := agoText(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// A merge from elsewhere fires no hook, so the marked ones are read again now
// and then.
func TestSamePlaceGoesOnceMergedFromElsewhere(t *testing.T) {
	p, login, photo, _ := twoSessions(t)
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	changeKeys(t, p, "login", login, "b := 2", "b := 20")
	marksBecome(t, p, login, photo, "login", []protocol.SamePlace{{Tab: "photo", File: "keys.go", Func: "handleKey"}})
	now := time.Now()
	p.again(now)
	gitIn(t, photo, "commit", "-q", "-am", "photo")
	gitIn(t, photo, "update-ref", "refs/heads/main", "refs/heads/photo-upload")
	p.again(now.Add(stageAgain))
	marksBecome(t, p, login, photo, "login", nil)
}
