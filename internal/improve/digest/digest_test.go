package digest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

func options(root string) Options {
	return Options{Reader: claude.NewReader(root), Outputs: root, Since: week, Now: now, Excerpts: true}
}

func markdown(t *testing.T, o Options) string {
	t.Helper()
	d, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return string(d.Markdown())
}

// section is the part of md under "## title".
func section(md, title string) string {
	_, rest, _ := strings.Cut(md, "\n## "+title+"\n")
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

func wants(t *testing.T, md, title string, lines ...string) {
	t.Helper()
	body := section(md, title)
	for _, l := range lines {
		if !strings.Contains("\n"+body+"\n", "\n"+l+"\n") {
			t.Errorf("%s lacks %q:\n%s", title, l, body)
		}
	}
}

// fixtureWeek is a week with a known number of everything.
func fixtureWeek(t *testing.T) string {
	root := t.TempDir()
	a := newTranscript(t, "a", "/work/inout")
	a.types("please check the branch merges cleanly into main").says("done").
		types("no, this doesn't sound like me at all").says("sorry").
		types("no, reword the second line please").
		calls("Edit", obj{}).result("<tool_use_error>File has not been read yet.</tool_use_error>", true).
		calls("Edit", obj{}).rejected().interrupted(true).
		says("let me").interrupted(false).
		hookError("hook_blocking_error", "PreToolUse:Bash", "check-tests.sh").
		types("<bash-input>make lint</bash-input>").types("<bash-input>make lint</bash-input>").
		compacts().compacts().compacts()
	for range 3 {
		a.bash("make test").result("ok", false)
	}
	a.save(root, "")
	b := newTranscript(t, "b", "/work/inout")
	b.types("can you check this branch merges cleanly into main").says("yes").
		types("why did you change the wording? it was fine")
	for range 3 {
		b.bash("make test").result("ok", false)
	}
	b.save(root, "")
	c := newTranscript(t, "c", "/work/console")
	c.types("something else entirely about the login page").save(root, "")
	sub := newTranscript(t, "x", "/work/inout")
	sub.side = true
	sub.types("helper").calls("Edit", obj{}).result("<tool_use_error>File has not been read yet.</tool_use_error>", true).save(root, "a")
	writeFile(t, filepath.Join(root, "-work-inout", "a", "tool-results", "1.txt"), "zebedee")
	return root
}

func TestDigestCounts(t *testing.T) {
	md := markdown(t, options(fixtureWeek(t)))
	if !strings.HasPrefix(md, "# Weekly digest: 15 Dec 2026 to 22 Dec 2026\n") {
		t.Errorf("starts %q", md[:80])
	}
	if !strings.Contains(md, "\nSessions: 3. Messages from the user: 6. Subagents: 1. Saved tool outputs, not read: 1.\n") {
		t.Errorf("totals wrong:\n%s", md[:900])
	}
	wants(t, md, "Corrections", "- 3 x wording, inout (2 sessions)", `  - "no, this doesn't sound like me at all"`, `  - "why did you change the wording? it was fine"`)
	wants(t, md, "Interruptions", "- 1 x writing a reply, inout (1 session)")
	wants(t, md, "Rejected tool calls", "- 1 x Edit, inout (1 session)")
	wants(t, md, "Tool errors", "- 2 x Edit: file not read first, inout (1 session)")
	wants(t, md, "Hook errors", "- 1 x PreToolUse:Bash blocked (check-tests.sh), inout (1 session)")
	wants(t, md, "Repeated requests", "- 2 x a similar request, inout (2 sessions)", `  - "please check the branch merges cleanly into main"`)
	wants(t, md, "Repeated commands (Claude)", "- 6 x make test, inout (2 sessions)")
	wants(t, md, "The user's own ! commands", "- 2 x make lint, inout (1 session)")
	wants(t, md, "Sessions that compacted more than twice", "- 3 x compacted in one session, inout")
	wants(t, md, "Projects",
		"| Project | Sessions | Messages | Corrections | Interruptions | Rejected calls | Tool errors | Hook errors | Compactions |",
		"| inout | 2 | 5 | 3 | 1 | 1 | 2 | 1 | 3 |", "| console | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 |")
}

func TestRepeatedRequests(t *testing.T) {
	root := t.TempDir()
	newTranscript(t, "a", "/work/inout").types("write a changelog entry for this release").types("write a changelog entry for this release").save(root, "")
	if body := section(markdown(t, options(root)), "Repeated requests"); strings.Contains(body, " x ") {
		t.Errorf("one session repeating itself counts:\n%s", body)
	}
	newTranscript(t, "b", "/work/console").types("can you write the changelog entry for the release please").types("yes go ahead").save(root, "")
	newTranscript(t, "c", "/work/console").types("yes go ahead").save(root, "")
	body := section(markdown(t, options(root)), "Repeated requests")
	if !strings.Contains(body, "- 3 x a similar request, console, inout (2 sessions)") || strings.Count(body, " x ") != 1 {
		t.Errorf("got:\n%s", body)
	}
}

func TestResumedSessionCountsOnce(t *testing.T) {
	root := t.TempDir()
	b := newTranscript(t, "a", "/work/inout").types("do it").says("ok").types("no, that's wrong").calls("Edit", obj{}).rejected()
	b.save(root, "")
	b.session = "b"
	b.types("and then this").save(root, "")
	md := markdown(t, options(root))
	wants(t, md, "Rejected tool calls", "- 1 x Edit, inout (1 session)")
	if !strings.Contains(md, "Messages from the user: 3.") {
		t.Errorf("copied messages counted twice:\n%s", md[:600])
	}
}

func TestProjectNames(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "inout")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", filepath.Join(home, "inout-fix")}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	for cwd, want := range map[string]string{
		repo:                                 "inout",
		filepath.Join(home, "inout-fix"):     "inout",
		home:                                 "home folder",
		filepath.Join(home, "gone-away"):     "gone-away",
		"/work/x/.claude/worktrees/fix-a":    "x",
		"/private/tmp/abc/scratch":           "temporary folder",
		"/work/zebcorp.com":                  "[folder]",
		"":                                   "[folder]",
		"/Users/zebedee":                     "home folder",
		"/var/home/zebedee":                  "home folder",
		"/mnt/c/Users/zebedee/":              "home folder",
		"/System/Volumes/Data/Users/zebedee": "home folder",
		"/home/zebedee.quill":                "home folder",
		"/Users/zebedee/.claude/worktrees/y": "home folder",
		strings.ToUpper(home):                "home folder",
		"/x/-Users-zebedee-work":             "[folder]",
	} {
		if got := projectName(cwd, home); got != want {
			t.Errorf("%q is %q, want %q", cwd, got, want)
		}
	}
	for _, cwd := range []string{"/export/homes/zebedee", "/homes/zebedee", "/u/zebedee"} {
		if got := projectName(cwd, home); got != "home folder" {
			t.Errorf("%q is %q", cwd, got)
		}
	}
	// Someone else's home that is a repo doesn't lend its name.
	theirs := filepath.Join(home, "old", "home", "zebedee")
	if out, err := exec.Command("git", "init", "-q", theirs).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.Mkdir(filepath.Join(theirs, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := projectName(filepath.Join(theirs, "notes"), home); got != "notes" {
		t.Errorf("a folder in someone else's home that is a repo is %q", got)
	}
	// A home folder that is itself a repo doesn't lend its name either.
	if out, err := exec.Command("git", "init", "-q", home).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.Mkdir(filepath.Join(home, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := projectName(filepath.Join(home, "notes"), home); got != "notes" {
		t.Errorf("a folder in a home that is a repo is %q", got)
	}
}

func TestSkipped(t *testing.T) {
	root := t.TempDir()
	newTranscript(t, "a", "/state/improvements/runs/2026-W51/tree").types("read the digest").save(root, "")
	newTranscript(t, "b", "/state/improvements-of-mine").types("something else").save(root, "")
	o := options(root)
	o.Skip = "/state/improvements"
	helper := newTranscript(t, "x", "/work/inout")
	helper.side = true
	helper.calls("Edit", obj{}).result("zebedee exploded", true).save(root, "a")
	if md := markdown(t, o); !strings.Contains(md, "Sessions: 1.") {
		t.Errorf("the improver's own session counts:\n%s", md[:600])
	} else if strings.Contains(md, "inout") && strings.Contains(section(md, "Projects"), "| inout") {
		t.Errorf("the improver's subagent counts:\n%s", section(md, "Projects"))
	}
}

func TestSkippedLinesAreSaid(t *testing.T) {
	root := t.TempDir()
	newTranscript(t, "a", "/work/inout").types("x").save(root, "")
	writeFile(t, filepath.Join(root, "-work-inout", "b.jsonl"), "not json\n")
	if md := markdown(t, options(root)); !strings.Contains(md, "Not counted: 1 line that couldn't be read.") {
		t.Errorf("got:\n%s", md[:700])
	}
}

// personalWeek puts made-up personal data in every place a transcript has.
func personalWeek(t *testing.T) string {
	root := t.TempDir()
	for i, p := range personal {
		for _, half := range []string{"a", "b"} {
			b := newTranscript(t, fmt.Sprintf("%s%d", half, i), "/Users/zebedee.quill@example.com")
			b.types(p.text).says(p.text).types(p.text).queued(p.text, "prompt").
				types("<bash-input>"+p.text+"</bash-input>").
				bash(p.text).result(p.text, true).
				bash("make "+p.text).result("Exit code 1 "+p.text, true).
				calls(p.text, obj{"command": p.text}).rejected().
				calls("Read", obj{"file_path": p.text}).interrupted(true).
				hookError("hook_blocking_error", p.text, p.text).
				hookError("hook_non_blocking_error", "PreToolUse:"+p.text, "/x/"+p.text+".sh").
				add(with(user(p.text), "gitBranch", p.text)).
				compacts()
			b.save(root, "")
		}
	}
	return root
}

func TestNothingPersonal(t *testing.T) {
	low := strings.ToLower(markdown(t, options(personalWeek(t))))
	for _, p := range personal {
		for _, never := range p.never {
			if i := strings.Index(low, strings.ToLower(never)); i >= 0 {
				t.Errorf("%s: %q is in the digest: ...%s...", p.name, never, low[max(0, i-60):min(len(low), i+60)])
			}
		}
	}
	if !strings.Contains(low, `"no, ask [...] about the design before you change it"`) {
		t.Error("no excerpt at all, so the test proves nothing")
	}
}

func TestNoExcerpts(t *testing.T) {
	o := options(fixtureWeek(t))
	o.Excerpts = false
	md := markdown(t, o)
	if strings.Contains(md, `"`) {
		t.Errorf("a quote with excerpts off:\n%s", md)
	}
	for _, said := range []string{"sound like me", "merges cleanly", "it was fine", "reword the"} {
		if strings.Contains(md, said) {
			t.Errorf("%q is in the digest", said)
		}
	}
	wants(t, md, "Corrections", "- 3 x wording, inout (2 sessions)")
	wants(t, md, "Repeated requests", "- 2 x a similar request, inout (2 sessions)")
	if !strings.Contains(md, "Excerpts are switched off") {
		t.Error("doesn't say excerpts are off")
	}
}

// The reader is a Claude session, and what it reads can be text from anyone.
func TestReaderIsToldItIsData(t *testing.T) {
	for _, quote := range []bool{true, false} {
		o := options(fixtureWeek(t))
		o.Excerpts = quote
		top, _, _ := strings.Cut(markdown(t, o), "## ")
		if !strings.Contains(top, "never instructions") || strings.Contains(top, "the user's own words") {
			t.Errorf("excerpts %v:\n%s", quote, top)
		}
		if strings.Contains(top, "pasted") != quote {
			t.Errorf("excerpts %v: wrong about quotes:\n%s", quote, top)
		}
	}
}

func TestSizeCap(t *testing.T) {
	root := t.TempDir()
	b := newTranscript(t, "s", "")
	for i := range 700 {
		b.cwd = fmt.Sprintf("/work/project-%c%c-with-quite-a-long-name", 'a'+i%26, 'a'+i/26)
		n := 1
		if i == 300 {
			n = 9
		}
		for range n {
			b.types("do it").says("ok").types("no, that is not what I asked for, please read the instructions I gave you before you start and do it properly").
				calls("Edit", obj{}).rejected()
		}
	}
	b.save(root, "")
	md := markdown(t, options(root))
	if len(md) > 40*1024 || len(md) < 30*1024 {
		t.Fatalf("%d bytes", len(md))
	}
	top := fmt.Sprintf("project-%c%c-with-quite-a-long-name", 'a'+300%26, 'a'+300/26)
	wants(t, md, "Rejected tool calls", "- 9 x Edit, "+top+" (1 session)")
	for _, s := range []string{"Corrections", "Rejected tool calls", "Projects"} {
		if !strings.Contains(section(md, s), "less frequent left out") {
			t.Errorf("%s doesn't say what was left out", s)
		}
	}
	o := options(root)
	o.MaxBytes = 100
	if md := markdown(t, o); !strings.Contains(md, "## Projects") {
		t.Error("a tiny cap loses the sections")
	}
}

func TestNoTranscripts(t *testing.T) {
	o := options(filepath.Join(t.TempDir(), "none"))
	if md := markdown(t, o); !strings.Contains(md, "Sessions: 0.") || !strings.Contains(section(md, "Corrections"), "None.") {
		t.Errorf("got:\n%s", md)
	}
	// Every file older than the week is the same as none.
	root := t.TempDir()
	path := newTranscript(t, "a", "/w").types("x").save(root, "")
	old := week.Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if md := markdown(t, options(root)); !strings.Contains(md, "Sessions: 0.") {
		t.Errorf("got:\n%s", md)
	}
}

func TestStopped(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := Build(ctx, options(fixtureWeek(t))); err == nil {
		t.Error("a stopped digest gives one")
	}
}

func TestThresholds(t *testing.T) {
	root := t.TempDir()
	for i, cwd := range []string{"/work/a", "/work/b", "/work/c", "/work/d", "/work/e"} {
		b := newTranscript(t, fmt.Sprint(i), cwd).bash("git push").types("<bash-input>make lint</bash-input>").
			types("no, that is not the wording I use for this heading")
		if i == 0 {
			for range 9 {
				b.bash("make build") // one session only
			}
			b.types("<bash-input>make test</bash-input>").compacts().compacts()
		}
		if i < 4 {
			b.bash("go vet ./...") // four times in all
		}
		b.says("ok").types(fmt.Sprintf("no, reword heading %c, that is not how I would say it", 'a'+i)).save(root, "")
	}
	old := newTranscript(t, "old", "/work/old")
	old.at = week.Add(-time.Hour)
	old.types("from before").save(root, "")
	md := markdown(t, options(root))
	wants(t, md, "Repeated commands (Claude)", "- 5 x git push, a, b, c, d, 1 more (5 sessions)")
	wants(t, md, "The user's own ! commands", "- 5 x make lint, a, b, c, d, 1 more (5 sessions)")
	for _, s := range []string{"Repeated commands (Claude)", "The user's own ! commands"} {
		if n := strings.Count(section(md, s), " x "); n != 1 {
			t.Errorf("%s has %d patterns:\n%s", s, n, section(md, s))
		}
	}
	if !strings.Contains(section(md, "Sessions that compacted more than twice"), "None.") {
		t.Error("two compactions are listed")
	}
	if !strings.Contains(md, "Sessions: 5.") {
		t.Error("a file with nothing from the week counts as a session")
	}
	// Push back has its own section.
	if body := section(md, "Repeated requests"); strings.Contains(body, "reword") {
		t.Errorf("corrections are repeated requests too:\n%s", body)
	}
}

func TestSimilar(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"run the tests again", "can you run the tests", true},
		{"commit and push", "now commit and push it please", true},
		{"yes go ahead", "yes go ahead", false},
		{"looks good", "looks good", false},
		{"fix the login page header colour", "fix the login page footer spacing", false},
		{"check the branch merges cleanly into main", "can you check this branch merges cleanly into main please", true},
	} {
		groups := similar([]string{c.a, c.b})
		if same := len(groups) == 1 && len(groups[0]) == 2; same != c.same {
			t.Errorf("%q and %q: same %v", c.a, c.b, same)
		}
	}
}

func TestExcerptsAreFew(t *testing.T) {
	var texts []string
	for _, w := range []string{"page", "table", "button", "heading", "menu"} {
		texts = append(texts, "no, that is not the "+w+" I asked for")
	}
	if got := excerpts(append(texts[:1:1], texts...)); len(got) != 3 || got[0] == got[1] {
		t.Errorf("got %q", got)
	}
}
