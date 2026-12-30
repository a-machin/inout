package sameplace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const keysDiff = `diff --git a/src/keys.go b/src/keys.go
index 111..222 100644
--- a/src/keys.go
+++ b/src/keys.go
@@ -10,2 +10,3 @@ func (m *Model) handleKey(k string) bool {
-	a := 1
-	b := 2
+	a := 3
+
+	b := 4
@@ -40,0 +42,4 @@ func last() {
+
+func added() {
+	run()
+}
@@ -60 +64,0 @@ type T struct {
--- a line of SQL that looks like a header
diff --git a/old name.txt b/old name.txt
deleted file mode 100644
--- a/old name.txt	
+++ /dev/null
@@ -1,2 +0,0 @@
-one
-two
\ No newline at end of file
diff --git a/logo.png b/logo.png
Binary files a/logo.png and b/logo.png differ
`

func TestParseDiff(t *testing.T) {
	files, err := parseDiff(strings.NewReader(keysDiff))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files %v", files)
	}
	keys := files["src/keys.go"]
	if len(keys) != 3 {
		t.Fatalf("keys.go %+v", keys)
	}
	for i, want := range []change{
		{Old: 10, OldN: 2, New: 10, NewN: 3, Funcs: []string{"Model.handleKey"}},
		{Old: 40, OldN: 0, New: 42, NewN: 4, Funcs: []string{"added"}}, // after last, not in it
		{Old: 60, OldN: 1, New: 64, NewN: 0},
	} {
		got := keys[i]
		if got.Sum == 0 {
			t.Errorf("change %d has no sum", i)
		}
		if got.Sum = 0; !reflect.DeepEqual(got, want) {
			t.Errorf("change %d is %+v, want %+v", i, got, want)
		}
	}
	if gone := files["old name.txt"]; len(gone) != 1 || gone[0].OldN != 2 {
		t.Errorf("the deleted file %+v", gone)
	}
	if _, err := parseDiff(strings.NewReader("+++ b/a\n@@ -1 +1 @@\n-x\n")); err == nil {
		t.Error("a hunk cut short was taken")
	}
}

func TestParseDiffLongLine(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	files, err := parseDiff(strings.NewReader("+++ b/a.js\n@@ -1 +1 @@\n-" + long + "\n+y\n@@ -9 +9 @@\n-a\n+b\n"))
	if err != nil || len(files["a.js"]) != 2 {
		t.Fatalf("%+v, %v", files, err)
	}
}

func TestFuncName(t *testing.T) {
	for line, want := range map[string]string{
		"func Hook(stdin io.Reader) int {":           "Hook",
		"func (m *Model) handleKey(k string) bool {": "Model.handleKey",
		"func (Model) String() string {":             "Model.String",
		"func (s Set[K]) Add(k K) {":                 "Set.Add",
		"func Map[T any](in []T) []T {":              "Map",
		"	func() {":                                  "",
		"type funcs struct {":                        "",
		"":                                           "",
	} {
		if got := funcName(line); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestCarry(t *testing.T) {
	// Lines 10-11 became 10-12, 4 lines went in after 40, and 60 was removed.
	changes := []change{{Old: 10, OldN: 2, New: 10, NewN: 3}, {Old: 40, New: 42, NewN: 4}, {Old: 60, OldN: 1, New: 64}}
	for _, c := range []struct {
		first, last int
		back        bool
		lo, hi      int
	}{
		{5, 6, false, 5, 6},
		{10, 10, false, 10, 12},
		{12, 12, false, 13, 13},
		{40, 40, false, 41, 41},
		{41, 41, false, 46, 46},
		{61, 61, false, 65, 65},
		{9, 41, false, 9, 46},
		{5, 5, true, 5, 5},
		{12, 12, true, 10, 11},
		{13, 13, true, 12, 12},
		{43, 44, true, 40, 40},
		{46, 46, true, 41, 41},
		{65, 65, true, 61, 61},
	} {
		if lo, hi := carry(changes, c.first, c.last, c.back); lo != c.lo || hi != c.hi {
			t.Errorf("%d-%d back=%v: %d-%d, want %d-%d", c.first, c.last, c.back, lo, hi, c.lo, c.hi)
		}
	}
}

// made is a tree at root whose changes are what diff says, from main.
func made(t *testing.T, root, diff string, commits ...string) *Tree {
	t.Helper()
	files, err := parseDiff(strings.NewReader(diff))
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]bool{}
	for _, c := range commits {
		own[c] = true
	}
	return &Tree{Root: root, Main: "m", base: "m", files: files, commits: own}
}

// hunk is a diff of file with one line changed at line, in the function whose
// line head is.
func hunk(file string, line int, head, text string) string {
	n := strconv.Itoa(line)
	return "diff --git a/" + file + " b/" + file + "\n--- a/" + file + "\n+++ b/" + file + "\n@@ -" + n + " +" + n + " @@ " + head + "\n-	was\n+	" + text + "\n"
}

func TestShares(t *testing.T) {
	const key, draw = "func handleKey() {", "func draw() {"
	for _, c := range []struct {
		name string
		a, b *Tree
		want []Place
	}{
		{"the same function, far apart", made(t, "/a", hunk("k.go", 10, key, "x")), made(t, "/b", hunk("k.go", 90, key, "y")), []Place{{"k.go", "handleKey"}}},
		{"lines close by", made(t, "/a", hunk("k.txt", 10, "", "x")), made(t, "/b", hunk("k.txt", 13, "", "y")), []Place{{"k.txt", ""}}},
		{"lines just too far", made(t, "/a", hunk("k.txt", 10, "", "x")), made(t, "/b", hunk("k.txt", 14, "", "y")), nil},
		{"two functions", made(t, "/a", hunk("k.go", 10, key, "x")), made(t, "/b", hunk("k.go", 30, draw, "y")), nil},
		{"another file", made(t, "/a", hunk("k.go", 10, key, "x")), made(t, "/b", hunk("j.go", 10, key, "y")), nil},
		{"the same change", made(t, "/a", hunk("k.go", 10, key, "x")), made(t, "/b", hunk("k.go", 10, key, "x")), nil},
		{"one folder", made(t, "/a", hunk("k.go", 10, key, "x")), made(t, "/a", hunk("k.go", 10, key, "y")), nil},
		{"functions come first", made(t, "/a", hunk("a.txt", 1, "", "x")+hunk("k.go", 10, key, "x")), made(t, "/b", hunk("a.txt", 1, "", "y")+hunk("k.go", 12, key, "y")),
			[]Place{{"k.go", "handleKey"}, {"a.txt", ""}}},
	} {
		if got := c.a.Shares(c.b); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if got := c.b.Shares(c.a); len(got) != len(c.want) {
			t.Errorf("%s, the other way: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMeets(t *testing.T) {
	a := made(t, "/a", "")
	b := made(t, "/b", hunk("k.go", 90, "func (m *Model) handleKey() {", "y")+"diff --git a/new.go b/new.go\n--- /dev/null\n+++ b/new.go\n@@ -0,0 +1 @@\n+package a\n")
	for _, c := range []struct {
		name, file string
		spans      []Span
		fn         string
		ok         bool
	}{
		{"its function", "k.go", []Span{{10, 12, "Model.handleKey"}}, "Model.handleKey", true},
		{"another type's method", "k.go", []Span{{10, 12, "Page.handleKey"}}, "", false},
		{"lines close by", "k.go", []Span{{93, 95, "draw"}}, "", true},
		{"the second of two spans", "k.go", []Span{{1, 1, ""}, {88, 88, ""}}, "", true},
		{"a file it hasn't changed", "j.go", []Span{{90, 90, ""}}, "", false},
		{"the same new file", "new.go", nil, "", true},
	} {
		if fn, ok := a.Meets(b, c.file, c.spans); fn != c.fn || ok != c.ok {
			t.Errorf("%s: %q %v, want %q %v", c.name, fn, ok, c.fn, c.ok)
		}
	}
}

func TestRelated(t *testing.T) {
	a, b, c := made(t, "/a", "", "c1", "c2"), made(t, "/b", "", "c2", "c3"), made(t, "/c", "", "c4")
	if !a.Related(b) || !b.Related(a) || a.Related(c) || c.Related(made(t, "/d", "")) {
		t.Error("only a and b share a commit")
	}
}

// A file main added isn't the other's new file, though it has taken it in.
func TestMeetsMainsNewFile(t *testing.T) {
	b := made(t, "/b", "--- /dev/null\n+++ b/new.go\n@@ -0,0 +1 @@\n+package a\n")
	b.files["new.go"][0].Mains = true
	if _, ok := made(t, "/a", "").Meets(b, "new.go", nil); ok {
		t.Error("main's file is taken as the other session's")
	}
}

// While what main has changed isn't known, only functions are compared.
func TestMainNotFollowedYet(t *testing.T) {
	a, b := made(t, "/a", ""), made(t, "/b", hunk("k.go", 10, "func draw() {", "y"))
	a.base = "older"
	if _, ok := a.Meets(b, "k.go", []Span{{10, 10, ""}}); ok {
		t.Error("lines of two mains were compared")
	}
	if _, ok := a.Meets(b, "k.go", []Span{{10, 10, "draw"}}); !ok {
		t.Error("the function wasn't")
	}
}

const goFile = `package a

// one does it.
func one(
	a int,
) error {
	x := 1
	return nil
}

var y = 2

func (t *T) two() {
	x := 1
}
`

func TestReplaced(t *testing.T) {
	for _, c := range []struct {
		name, old, new string
		all            bool
		want           []Span
	}{
		{"one line", "	return nil", "	return err", false, []Span{{8, 8, "one"}}},
		{"shared lines left out", "	x := 1\n	return nil\n}", "	x := 1\n	return err\n}", false, []Span{{8, 8, "one"}}},
		{"a line added", "	x := 1\n	return nil", "	x := 1\n	x++\n	return nil", false, []Span{{7, 7, "one"}}},
		{"between functions", "var y = 2", "var y = 3", false, []Span{{11, 11, ""}}},
		{"a function added after one", "}\n\nvar y", "}\n\nfunc three() {}\n\nvar y", false, []Span{{10, 10, ""}}},
		{"everywhere", "	x := 1", "	x := 2", true, []Span{{7, 7, "one"}, {14, 14, "T.two"}}},
		{"not there", "nothing like it", "x", false, nil},
	} {
		if got := Replaced("a.go", goFile, c.old, c.new, c.all); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRewritten(t *testing.T) {
	if got := Rewritten("a.go", goFile, goFile); got != nil {
		t.Errorf("writing the same: %v", got)
	}
	got := Rewritten("a.go", goFile, strings.Replace(goFile, "return nil", "return err", 1))
	if want := []Span{{8, 8, "one"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// gitIn runs git in dir with no settings but these.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Sam", "-c", "user.email=sam@example.test", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Two working trees of a real repo, one from before main moved.
func TestReadAndFollow(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, login, photo := filepath.Join(dir, "recipes"), filepath.Join(dir, "login"), filepath.Join(dir, "photo")
	lines := func(change int, text string) string {
		var b strings.Builder
		for i := 1; i <= 100; i++ {
			if i == change {
				b.WriteString(text + "\n")
				continue
			}
			b.WriteString("line " + strconv.Itoa(i) + "\n")
		}
		return b.String()
	}
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, "list.txt"), lines(0, ""))
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "login", login)
	// main then gains 20 lines at the top, and photo starts from there.
	write(t, filepath.Join(repo, "list.txt"), strings.Repeat("new\n", 20)+lines(0, ""))
	gitIn(t, repo, "commit", "-q", "-am", "second")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "photo", photo)

	// login changes line 50 and doesn't commit it. photo changes the same
	// line, 70 there, and commits it.
	write(t, filepath.Join(login, "list.txt"), lines(50, "login's"))
	write(t, filepath.Join(photo, "list.txt"), strings.Repeat("new\n", 20)+lines(50, "photo's"))
	gitIn(t, photo, "commit", "-q", "-am", "photo")

	for path, want := range map[string]string{filepath.Join(login, "deep", "new.txt"): login, repo: repo} {
		if root, shared := Find(path); root != want || shared != filepath.Join(repo, ".git") {
			t.Errorf("Find(%s) = %s, %s", path, root, shared)
		}
	}
	if root, _ := Find(dir); root != "" {
		t.Errorf("a folder outside git is in %s", root)
	}

	ctx := context.Background()
	read := func(root string) *Tree {
		t.Helper()
		tree, err := Read(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		if tree, err = tree.Follow(ctx, nil, []string{"list.txt"}); err != nil {
			t.Fatal(err)
		}
		return tree
	}
	a, b := read(login), read(photo)
	if got := a.Shares(b); len(got) != 1 || got[0].File != "list.txt" {
		t.Fatalf("they share %v", got)
	}
	if a.Edited("list.txt").IsZero() {
		t.Error("when it was edited isn't known")
	}
	if _, ok := a.Meets(b, "list.txt", []Span{{First: 70, Last: 70}}); ok {
		t.Error("line 70 before main moved is taken as line 70 now")
	}
	if _, ok := a.Meets(b, "list.txt", []Span{{First: 51, Last: 51}}); !ok {
		t.Error("line 51, now 71, isn't by photo's change")
	}

	// Once photo is merged there's nothing left to clash with.
	gitIn(t, repo, "merge", "-q", "photo")
	if a, b = read(login), read(photo); len(a.Shares(b)) != 0 {
		t.Errorf("merged, they still share %v", a.Shares(b))
	}
}

// Two branches started from one that isn't merged share its changes, which
// are no clash. Main's own, which one of them has since taken in, aren't
// either.
func TestSplitAndFrom(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, login, photo := filepath.Join(dir, "recipes"), filepath.Join(dir, "login"), filepath.Join(dir, "photo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	text := func(change map[int]string) string {
		var b strings.Builder
		for i := 1; i <= 100; i++ {
			b.WriteString("line " + strconv.Itoa(i) + change[i] + "\n")
		}
		return b.String()
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, "list.txt"), text(nil))
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	gitIn(t, repo, "checkout", "-q", "-b", "batch")
	write(t, filepath.Join(repo, "list.txt"), text(map[int]string{50: " batch"}))
	gitIn(t, repo, "commit", "-q", "-am", "batch")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "login", login)
	gitIn(t, repo, "worktree", "add", "-q", "-b", "photo", photo)
	gitIn(t, repo, "checkout", "-q", "main")
	write(t, filepath.Join(repo, "list.txt"), text(map[int]string{20: " main"}))
	gitIn(t, repo, "commit", "-q", "-am", "main")
	gitIn(t, photo, "merge", "-q", "-m", "take main in", "main")

	ctx := context.Background()
	shares := func() []Place {
		t.Helper()
		a, err := Read(ctx, login)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Read(ctx, photo)
		if err != nil {
			t.Fatal(err)
		}
		if !a.Related(b) {
			t.Fatal("they aren't related")
		}
		split, err := a.Split(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		if a, err = a.From(ctx, split); err != nil {
			t.Fatal(err)
		}
		if b, err = b.From(ctx, split); err != nil {
			t.Fatal(err)
		}
		return a.Shares(b)
	}
	write(t, filepath.Join(login, "list.txt"), text(map[int]string{23: " login", 50: " batch"}))
	if got := shares(); len(got) != 0 {
		t.Errorf("only what batch and main changed is shared, but got %v", got)
	}
	write(t, filepath.Join(photo, "list.txt"), text(map[int]string{20: " main", 26: " photo", 50: " batch"}))
	if got := shares(); len(got) != 1 {
		t.Errorf("lines 23 and 26 are changed, but got %v", got)
	}

	// login takes main in too, then main changes its line again. The batch's
	// line 50 is only login's to have changed, and line 20 is main's.
	gitIn(t, login, "commit", "-q", "-am", "login")
	gitIn(t, login, "merge", "-q", "-m", "take main in", "main")
	write(t, filepath.Join(repo, "list.txt"), text(map[int]string{20: " main again"}))
	gitIn(t, repo, "commit", "-q", "-am", "main again")
	write(t, filepath.Join(login, "list.txt"), text(map[int]string{18: " login", 20: " main", 50: " batch login"}))
	write(t, filepath.Join(photo, "list.txt"), text(map[int]string{20: " main", 50: " batch"}))
	if got := shares(); len(got) != 0 {
		t.Errorf("photo has changed nothing of its own, but got %v", got)
	}
}
