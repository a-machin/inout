package store

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func sample(session string) *Decision {
	return &Decision{
		Group:    "g",
		Kind:     "choice",
		Title:    "A title with <angle> & ampersand",
		Scenario: "s",
		Options:  []Option{{ID: 1, Label: "one"}, {ID: 2, Label: "two", Pros: []string{"p"}}},
		Session:  session,
	}
}

func TestRepoKeyMatchesMod(t *testing.T) {
	// Computed once from the mod's own algorithm:
	// sha256 of "/Users/x/inout/.git", first four bytes in hex, after "inout-".
	if got := RepoKey("/Users/x/inout/.git"); got != "inout-14fe2e7f" {
		t.Fatalf("RepoKey = %q", got)
	}
}

func TestRepoKeyShape(t *testing.T) {
	a := RepoKey("/Users/x/inout/.git")
	b := RepoKey("/Users/x/inout/.git/")
	if a != b {
		t.Errorf("trailing slash changed the key: %q vs %q", a, b)
	}
	if RepoKey("/Users/x/other/.git") == a {
		t.Error("another repository got the same key")
	}
	if got := RepoKey("/Users/x/my repo.v2/.git"); !strings.HasPrefix(got, "my-repo-v2-") || len(got) != len("my-repo-v2-")+8 {
		t.Errorf("name not cleaned: %q", got)
	}
	// A character outside the basic plane is two UTF-16 units in the mod.
	if got := RepoKey("/Users/x/a\U0001F600b/.git"); !strings.HasPrefix(got, "a--b-") {
		t.Errorf("astral character: %q", got)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestDirSharedByWorktreesAndFallsBackToCwd(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	other := filepath.Join(root, "other")
	for _, d := range []string{repo, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, d, "init", "-q")
		gitIn(t, d, "commit", "-q", "--allow-empty", "-m", "x")
	}
	wt := filepath.Join(root, "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "side", wt)
	home := filepath.Join(root, "home")

	a, _ := Dir(home, repo)
	b, _ := Dir(home, wt)
	c, _ := Dir(home, other)
	if a != b {
		t.Errorf("a worktree and its main checkout differ: %s vs %s", a, b)
	}
	if a == c {
		t.Error("another repository got the same folder")
	}
	if want := filepath.Join(home, ".claude", "decisions", RepoKey(filepath.Join(repo, ".git"))); a != want {
		t.Errorf("Dir = %s, want %s", a, want)
	}
	plain := filepath.Join(root, "plain")
	os.Mkdir(plain, 0o755)
	p, _ := Dir(home, plain)
	if want := filepath.Join(home, ".claude", "decisions", RepoKey(plain)); p != want {
		t.Errorf("outside git: %s, want %s", p, want)
	}
	if _, err := Dir("", plain); err == nil {
		t.Error("no home should be an error")
	}
}

func TestAddReadAndReload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	s := Open(dir)
	d := sample("s1")
	if err := s.Add(d); err != nil {
		t.Fatal(err)
	}
	if d.ID != "d1" || d.Number != 1 || d.State != "open" || d.Section != "needs-you" || d.Version != 1 || d.CreatedAt == "" || d.UpdatedAt == "" {
		t.Fatalf("not filled in: %+v", d)
	}
	got, err := Open(dir).Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != d.Title || len(got.Options) != 2 || got.Options[1].Pros[0] != "p" {
		t.Fatalf("read back %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "d1.json"))
	if strings.Contains(string(raw), `\u003c`) || !strings.Contains(string(raw), "<angle> &") {
		t.Errorf("html escaped, the mod doesn't: %s", raw)
	}
	for _, key := range []string{`"thread": []`, `"revisions": []`, `"sources": []`, `"dependsOn": []`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("missing %s in %s", key, raw)
		}
	}
	if strings.HasSuffix(string(raw), "\n") {
		t.Error("the mod writes no trailing newline")
	}
}

func TestWriteReplacesAndStamps(t *testing.T) {
	s := Open(t.TempDir())
	d := sample("s1")
	s.Add(d)
	first := d.UpdatedAt
	d.State = "sent"
	d.UpdatedAt = "2000-01-01T00:00:00.000Z"
	if err := s.Write(d); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Read("d1")
	if got.State != "sent" || got.UpdatedAt == "2000-01-01T00:00:00.000Z" || got.UpdatedAt < first {
		t.Fatalf("got %+v", got)
	}
	if entries := files(s.dir); len(entries) != 1 {
		t.Errorf("temporary file left behind: %v", entries)
	}
}

func TestMissingFolderIsEmptyAndBadFileIsCounted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nothing")
	ds, bad, err := Open(dir).ForSession("s1")
	if err != nil || len(ds) != 0 || bad != 0 {
		t.Fatalf("missing folder: %v %d %v", ds, bad, err)
	}
	s := Open(dir)
	s.Add(sample("s1"))
	os.WriteFile(filepath.Join(dir, "d2.json"), []byte("not json"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o644)
	ds, bad, err = s.ForSession("s1")
	if err != nil || len(ds) != 1 || bad != 1 {
		t.Fatalf("got %d decisions, %d unreadable, %v", len(ds), bad, err)
	}
}

func TestForSessionOnlyThatSessionOldestFirst(t *testing.T) {
	s := Open(t.TempDir())
	for _, sess := range []string{"a", "b", "a", "", "a"} {
		s.Add(sample(sess))
	}
	ds, _, _ := s.ForSession("a")
	if len(ds) != 3 || ds[0].ID != "d1" || ds[1].ID != "d3" || ds[2].ID != "d5" {
		t.Fatalf("got %v", ids(ds))
	}
	if none, _, _ := s.ForSession(""); len(none) != 0 {
		t.Error("a decision with no session should belong to nobody")
	}
}

func TestAllIsEverySessionOldestFirst(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if s.Dir() != dir {
		t.Errorf("Dir() = %q, want %q", s.Dir(), dir)
	}
	for _, sess := range []string{"a", "b", ""} {
		s.Add(sample(sess))
	}
	ds, _, err := s.All()
	if err != nil || strings.Join(ids(ds), ",") != "d1,d2,d3" {
		t.Fatalf("got %v, %v", ids(ds), err)
	}
}

// files lists what is in a folder apart from the lock file Add keeps there.
func files(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != ".lock" {
			out = append(out, e.Name())
		}
	}
	return out
}

func ids(ds []*Decision) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return out
}

func TestNumberIsHighestPlusOne(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "d7.json"), []byte(`{"id":"d7","number":7}`), 0o644)
	d := sample("s")
	if err := Open(dir).Add(d); err != nil || d.ID != "d8" {
		t.Fatalf("%v %s", err, d.ID)
	}
}

func TestAddGivesUpAfterFiveClashes(t *testing.T) {
	s := Open(t.TempDir())
	os.WriteFile(filepath.Join(s.dir, "d1.json"), []byte("{}"), 0o644)
	// Every look for the next number answers d1, which is taken.
	orig := nextNumberFn
	nextNumberFn = func(*Store) (int, error) { return 1, nil }
	defer func() { nextNumberFn = orig }()
	err := s.Add(sample("s"))
	if err == nil || err.Error() != "could not allocate a decision id after five tries" {
		t.Fatalf("err = %v", err)
	}
}

func TestAddNeverShowsAnEmptyFile(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	stop := make(chan struct{})
	done := make(chan int)
	go func() {
		seen := 0
		for {
			select {
			case <-stop:
				done <- seen
				return
			default:
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if !fileName().MatchString(e.Name()) {
					continue
				}
				if info, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && info.Size() == 0 {
					seen++
				}
			}
			if _, bad, _ := s.ForSession("s"); bad > 0 {
				seen++
			}
		}
	}()
	for i := 0; i < 300; i++ {
		if err := s.Add(sample("s")); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	if seen := <-done; seen > 0 {
		t.Fatalf("a reader saw an empty or unreadable decision file %d times", seen)
	}
	if n := len(files(dir)); n != 300 {
		t.Errorf("%d files left, want 300 (temporary files cleaned up)", n)
	}
}

func TestAddStampsCreatedAndUpdatedTogether(t *testing.T) {
	d := sample("s")
	if err := Open(t.TempDir()).Add(d); err != nil {
		t.Fatal(err)
	}
	if d.CreatedAt != d.UpdatedAt {
		t.Errorf("createdAt %s, updatedAt %s", d.CreatedAt, d.UpdatedAt)
	}
}

func TestConcurrentAdd(t *testing.T) {
	dir := t.TempDir()
	stores := []*Store{Open(dir), Open(dir)}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- stores[i%2].Add(sample("s"))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := len(files(dir)); n != 20 {
		t.Fatalf("%d files", n)
	}
	for i := 1; i <= 20; i++ {
		d, err := stores[0].Read(fmt.Sprintf("d%d", i))
		if err != nil || d.Number != i {
			t.Fatalf("d%d: %v %+v", i, err, d)
		}
	}
}

func TestThreadEntryKeepsRevisionIndex(t *testing.T) {
	s := Open(t.TempDir())
	d := sample("s")
	zero := 0
	d.Thread = []ThreadEntry{{Who: "claude", Text: "t", At: "x", Revision: &zero, SeenByMain: true}}
	s.Add(d)
	got, _ := s.Read("d1")
	if got.Thread[0].Revision == nil || *got.Thread[0].Revision != 0 || !got.Thread[0].SeenByMain {
		t.Fatalf("%+v", got.Thread[0])
	}
}

func TestRoundTripKeepsUnknownFields(t *testing.T) {
	src, err := filepath.Glob("testdata/d*.json")
	if err != nil || len(src) != 3 {
		t.Fatalf("testdata: %v %v", src, err)
	}
	for _, f := range src {
		raw, _ := os.ReadFile(f)
		// Add a field the plugin has no field for at each level.
		var tree map[string]any
		json.Unmarshal(raw, &tree)
		tree["futureField"] = map[string]any{"a": []any{1, "two"}}
		for _, key := range []string{"options", "thread", "sources", "revisions"} {
			if list, ok := tree[key].([]any); ok && len(list) > 0 {
				list[0].(map[string]any)["futureInside"] = key
			}
		}
		if rec, ok := tree["recommendation"].(map[string]any); ok {
			rec["futureInside"] = true
		}
		if ans, ok := tree["answer"].(map[string]any); ok {
			ans["futureInside"] = 3
		}
		withExtras, _ := json.Marshal(tree)

		dir := t.TempDir()
		name := filepath.Base(f)
		os.WriteFile(filepath.Join(dir, name), withExtras, 0o644)
		s := Open(dir)
		id := strings.TrimSuffix(name, ".json")
		d, err := s.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Write(d); err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(filepath.Join(dir, name))

		var want, got map[string]any
		json.Unmarshal(withExtras, &want)
		json.Unmarshal(after, &got)
		want["updatedAt"], got["updatedAt"] = nil, nil
		wj, _ := json.Marshal(want)
		gj, _ := json.Marshal(got)
		if string(wj) != string(gj) {
			t.Errorf("%s changed in a round trip:\nwant %s\n got %s", name, wj, gj)
		}
	}
}

func TestNewFieldsRoundTrip(t *testing.T) {
	s := Open(t.TempDir())
	d := sample("s")
	step := 2
	d.Impact, d.Project, d.Tab, d.DecidedBy, d.Step = "hard-to-undo", "p", "t1", "claude", &step
	d.Overruled, d.AgreedAt, d.ToldAt, d.ToldTo = true, "a", "b", "s3"
	d.HeldFor = &HeldFor{Tab: "t2", Session: "s2", At: "c", As: "question", Delivery: "decisions-1"}
	s.Add(d)
	got, _ := s.Read("d1")
	if got.Impact != "hard-to-undo" || *got.Step != 2 || !got.Overruled || got.HeldFor.Tab != "t2" || got.DecidedBy != "claude" || got.AgreedAt != "a" || got.ToldAt != "b" {
		t.Fatalf("%+v", got)
	}
	if got.ToldTo != "s3" || got.HeldFor.As != "question" || got.HeldFor.Delivery != "decisions-1" {
		t.Fatalf("toldTo %q heldFor %+v", got.ToldTo, got.HeldFor)
	}
}

func TestRepoName(t *testing.T) {
	for folder, want := range map[string]string{"garden-89abcdef": "garden", "inout-decisions-0123abcd": "inout-decisions", "plain": "plain"} {
		if got := RepoName(folder); got != want {
			t.Errorf("RepoName(%q) = %q, want %q", folder, got, want)
		}
	}
}

func TestEverySkipsScratchFolders(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".claude", "decisions")
	for _, name := range []string{"inout-aaaa1111", "other-bbbb2222", "tmp-xyz", "replay-abc"} {
		st := Open(filepath.Join(root, name))
		if err := st.Add(sample("s")); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(root, "inout-aaaa1111", "d2.json"), []byte("{"), 0o644)
	os.WriteFile(filepath.Join(root, "stray.txt"), []byte("x"), 0o644)
	got, bad, err := Every(home)
	if err != nil || bad != 1 || len(got) != 2 {
		t.Fatalf("%d decisions, %d unreadable, %v", len(got), bad, err)
	}
	if got[0].Repo != "inout-aaaa1111" || got[1].Repo != "other-bbbb2222" {
		t.Errorf("repos %s %s", got[0].Repo, got[1].Repo)
	}
	if none, _, err := Every(t.TempDir()); err != nil || len(none) != 0 {
		t.Errorf("no folder: %v %v", none, err)
	}
}

func TestCarryOver(t *testing.T) {
	s := Open(t.TempDir())
	for _, state := range []string{"open", "live", "ready", "sent", "parked", "open"} {
		d := sample("old")
		d.State = state
		s.Add(d)
	}
	s.Add(sample("someone-else"))
	moved, err := CarryOver(s, "old", "new", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(moved, ",") != "d1,d2,d3,d4,d5,d6" {
		t.Fatalf("moved %v", moved)
	}
	for _, id := range moved {
		d, _ := s.Read(id)
		if d.Session != "new" || d.MovedFrom != "old" {
			t.Errorf("%s: %s from %s", id, d.Session, d.MovedFrom)
		}
	}
	if d, _ := s.Read("d7"); d.Session != "someone-else" {
		t.Error("another session's decision moved")
	}
	if m, _ := CarryOver(s, "new", "new", nil); len(m) != 0 {
		t.Error("carrying over to the same session moved something")
	}
}

func TestDecisionKeepsWaitingContextAndOutcomes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	d := sample("s1")
	d.Waiting = "blocked"
	d.Context = &Context{Title: "Plugin work", Summary: "Adding records", Now: "Task 2", Step: "build"}
	d.Outcomes = []Outcome{{At: "2026-12-09T10:00:00.000Z", Did: "Added fields", Commits: []string{"abc123"}, Files: []string{"store/store.go"}}}
	if err := Open(dir).Add(d); err != nil {
		t.Fatal(err)
	}
	got, err := Open(dir).Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Waiting != d.Waiting || !reflect.DeepEqual(got.Context, d.Context) || !reflect.DeepEqual(got.Outcomes, d.Outcomes) {
		t.Fatalf("came back %+v", got)
	}
}

func TestDecisionWithoutThemWritesNoKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Open(dir).Add(sample("s1")); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "d1.json"))
	for _, key := range []string{`"waiting"`, `"context"`, `"outcomes"`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("unexpected %s in %s", key, raw)
		}
	}
}

func TestClarityFieldsRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	d := sample("s1")
	d.Clarity, d.ClarityReason = ClarityFlagged, "scenario: x"
	d.WithdrawnBy, d.WithdrawnReason = WithdrawnByCheck, "title: y"
	if err := Open(dir).Add(d); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "d1.json"))
	for _, want := range []string{`"clarity": "flagged"`, `"clarityReason": "scenario: x"`, `"withdrawnBy": "check"`, `"withdrawnReason": "title: y"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
	got, err := Open(dir).Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Clarity != "flagged" || got.ClarityReason != "scenario: x" || got.WithdrawnBy != "check" || got.WithdrawnReason != "title: y" {
		t.Fatalf("came back %+v", got)
	}

	dir2 := filepath.Join(t.TempDir(), "repo")
	if err := Open(dir2).Add(sample("s1")); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(filepath.Join(dir2, "d1.json"))
	for _, key := range []string{`"clarity"`, `"clarityReason"`, `"withdrawnBy"`, `"withdrawnReason"`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("unexpected %s in %s", key, raw)
		}
	}
	if ClarityNotChecked != "not-checked" {
		t.Errorf("ClarityNotChecked = %q", ClarityNotChecked)
	}
}

func TestAddKeepsClarityCheckState(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "repo"))
	d := sample("s1")
	d.State = StateClarityCheck
	if err := s.Add(d); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "clarity-check" {
		t.Fatalf("state %q", got.State)
	}
}

func TestNewShapeFieldsRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	s := Open(dir)
	d := sample("s1")
	d.Checked = "Read store.go and the tests"
	d.IfNothing = "Nothing changes for the person"
	d.ForWhom = "the platform team"
	d.FollowsUp = "d3"
	d.Answer = &Answer{Text: "no", AnsweredAt: "2026-12-15T10:00:00.000Z", OverruleReason: "Too slow"}
	if err := s.Add(d); err != nil {
		t.Fatal(err)
	}
	got, err := Open(dir).Read(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, d) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, d)
	}
	if len(got.Extra) != 0 || len(got.Answer.Extra) != 0 {
		t.Fatalf("new keys landed in Extra: %v %v", got.Extra, got.Answer.Extra)
	}

	raw, err := os.ReadFile("testdata/d1.json")
	if err != nil {
		t.Fatal(err)
	}
	var old Decision
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	if old.Checked != "" || old.IfNothing != "" || old.ForWhom != "" || old.FollowsUp != "" {
		t.Fatalf("old shape has new fields: %+v", old)
	}
	for _, k := range []string{"checked", "ifNothing", "forWhom", "followsUp"} {
		if _, ok := old.Extra[k]; ok {
			t.Errorf("%s in Extra", k)
		}
	}
}

func TestRootUsesInoutDecisionsDirWhenSet(t *testing.T) {
	t.Setenv("INOUT_DECISIONS_DIR", "")
	if got, want := Root("/h"), filepath.Join("/h", ".claude", "decisions"); got != want {
		t.Errorf("unset: Root = %s, want %s", got, want)
	}
	t.Setenv("INOUT_DECISIONS_DIR", "/throwaway/decisions")
	if got := Root("/h"); got != "/throwaway/decisions" {
		t.Errorf("set: Root = %s, want the env value", got)
	}
}

func TestDirLivesUnderInoutDecisionsDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", filepath.Join(root, "own"))
	cwd := filepath.Join(root, "work")
	if err := os.Mkdir(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Dir(filepath.Join(root, "home"), cwd)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(got) != filepath.Join(root, "own") {
		t.Errorf("Dir = %s, want a folder directly under the env dir", got)
	}
}

// A relative INOUT_DECISIONS_DIR would mean a different store in every
// folder, so it counts as unset.
func TestRootIgnoresARelativeInoutDecisionsDir(t *testing.T) {
	t.Setenv("INOUT_DECISIONS_DIR", "throwaway/decisions")
	if got, want := Root("/h"), filepath.Join("/h", ".claude", "decisions"); got != want {
		t.Errorf("Root = %s, want %s", got, want)
	}
}
