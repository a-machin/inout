package check

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/spend"
)

func TestCommandLine(t *testing.T) {
	t.Setenv("INOUT_TAB_ID", "t9")
	t.Setenv("INOUT_SOCKET", "/tmp/inout.sock")
	dir := t.TempDir()
	cmd := Command(context.Background(), "/usr/local/bin/claude", "haiku", dir, "the prompt")
	if got := strings.Join(cmd.Args, " "); got != "/usr/local/bin/claude -p --model haiku --no-session-persistence --strict-mcp-config --tools  --disable-slash-commands" {
		t.Errorf("args %q", got)
	}
	if len(cmd.Args) != 9 || cmd.Args[6] != "--tools" || cmd.Args[7] != "" {
		t.Errorf("--tools isn't given an empty list: %q", cmd.Args)
	}
	if cmd.Dir != dir {
		t.Errorf("dir %q", cmd.Dir)
	}
	env := map[string]string{}
	for _, kv := range cmd.Env {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	for _, k := range []string{"INOUT_TAB_ID", "INOUT_SOCKET"} {
		if v, ok := env[k]; !ok || v != "" {
			t.Errorf("%s is %q (set %v), want blank", k, v, ok)
		}
	}
	if env["PATH"] == "" {
		t.Error("the rest of the environment is lost")
	}
	b := make([]byte, 64)
	n, _ := cmd.Stdin.Read(b)
	if string(b[:n]) != "the prompt" {
		t.Errorf("stdin %q", b[:n])
	}
}

func TestTheClarityCheckRunsClean(t *testing.T) {
	dir := t.TempDir()
	base := "/usr/local/bin/claude -p --model haiku --no-session-persistence --strict-mcp-config --tools  --disable-slash-commands"
	claritybase := strings.Replace(base, "--model haiku", "--model sonnet", 1)
	d := &store.Decision{Kind: "choice", Title: "t", Scenario: "s", Impact: "easy-to-undo"}
	clarity := commandFor(context.Background(), "/usr/local/bin/claude", dir, ClarityPrompt(d, nil, nil))
	want := []string{"--setting-sources", "", "--system-prompt", "You check decision records for clarity. Follow the user's instructions exactly and answer in the format they ask for."}
	if got := clarity.Args[len(clarity.Args)-len(want):]; strings.Join(got, "|") != strings.Join(want, "|") || len(clarity.Args) != 9+len(want) {
		t.Errorf("clarity args %q", clarity.Args)
	}
	if got := strings.Join(clarity.Args[:9], " "); got != claritybase {
		t.Errorf("clarity args don't start with the impact check's: %q", got)
	}
	impact := commandFor(context.Background(), "/usr/local/bin/claude", dir, Prompt(d))
	if got := strings.Join(impact.Args, " "); got != base || len(impact.Args) != 9 {
		t.Errorf("impact args changed: %q", impact.Args)
	}
	for _, a := range impact.Args {
		if a == "--setting-sources" || a == "--system-prompt" {
			t.Errorf("impact check has %s", a)
		}
	}
}

func TestClarityRunsTheClarityModel(t *testing.T) {
	dir := t.TempDir()
	d := &store.Decision{Kind: "choice", Title: "t", Scenario: "s", Impact: "easy-to-undo"}
	has := func(cmd *exec.Cmd, model string) bool {
		for i, a := range cmd.Args {
			if a == "--model" && i+1 < len(cmd.Args) && cmd.Args[i+1] == model {
				return true
			}
		}
		return false
	}
	if c := commandFor(context.Background(), "claude", dir, ClarityPrompt(d, nil, nil)); !has(c, "sonnet") || has(c, "haiku") {
		t.Errorf("clarity args %q", c.Args)
	}
	if c := commandFor(context.Background(), "claude", dir, Prompt(d)); !has(c, "haiku") || has(c, "sonnet") {
		t.Errorf("impact args %q", c.Args)
	}
	old := ClarityModel
	ClarityModel = "opus"
	defer func() { ClarityModel = old }()
	if c := commandFor(context.Background(), "claude", dir, ClarityPrompt(d, nil, nil)); !has(c, "opus") {
		t.Errorf("ClarityModel not used: %q", c.Args)
	}
}

func TestClarityPromptCarriesTheNewFields(t *testing.T) {
	d := &store.Decision{
		Kind: "choice", Title: "Whether the box grows", Scenario: "A long answer scrolls out of sight.",
		Checked: "Read pane/text.go and the palette box", IfNothing: "Long answers keep scrolling sideways", ForWhom: "the platform team",
		Options: []store.Option{
			{ID: 1, Label: "One line", Changes: "I leave the box as it is"},
			{ID: 2, Label: "Grows", Changes: "I make the box grow to 5 lines"},
		},
		Recommendation: &store.Recommendation{Option: 2, Reason: "r"},
	}
	p := ClarityPrompt(d, nil, []Answered{{ID: "d9", Title: "Whether the answer box grows"}})
	for _, want := range []string{
		"Checked: Read pane/text.go and the palette box\n",
		"If nothing is done: Long answers keep scrolling sideways\n",
		"For: the platform team\n",
		"1. One line: I leave the box as it is\n",
		"2. Grows: I make the box grow to 5 lines\n",
		"<open>\nDecisions still open for the person:\nd9: Whether the answer box grows\n</open>",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in\n%s", want, p)
		}
	}
	d.ForWhom, d.Checked, d.IfNothing = "", "", ""
	q := ClarityPrompt(d, nil, nil)
	for _, no := range []string{"\nFor: ", "\nChecked: ", "\nIf nothing is done: "} {
		if strings.Contains(q, no) {
			t.Errorf("empty field shown: %q", no)
		}
	}
	if !strings.Contains(q, "<open>\nDecisions still open for the person:\nNone.\n</open>") {
		t.Errorf("no open None line:\n%s", q)
	}
}

func TestClarityPromptNamesTheNewProblems(t *testing.T) {
	d := &store.Decision{Kind: "choice", Title: "t", Scenario: "s"}
	p := ClarityPrompt(d, nil, nil)
	at := strings.Index(p, "- Repeat:")
	last := at
	for _, want := range []string{
		"REFUSE checked:", "REFUSE example:", "REFUSE ifNothing:", "REFUSE options: an option's next step", "REFUSE title: it bundles", "REFUSE options: a choice that leaves out",
	} {
		i := strings.Index(p, want)
		if i < 0 {
			t.Errorf("missing %q", want)
			continue
		}
		if i < last {
			t.Errorf("%q is out of order", want)
		}
		last = i
	}
	if !strings.Contains(p, "the answered or open list") {
		t.Errorf("repeat doesn't cover open decisions")
	}
	if strings.Index(p, "- Options (choice only)") > strings.Index(p, "REFUSE checked:") {
		t.Errorf("new problems must come after the existing ones")
	}
}

func TestParseClarityTakesTheNewFields(t *testing.T) {
	for in, want := range map[string]Verdict{
		"REFUSE checked: names nothing":   {Field: "checked", Reason: "names nothing"},
		"REFUSE ifNothing: no result":     {Field: "ifNothing", Reason: "no result"},
		"REFUSE example: only a property": {Field: "scenario", Reason: "only a property"},
	} {
		got, ok := ParseClarity(in)
		if !ok || got != want {
			t.Errorf("%q: got %+v %v, want %+v", in, got, ok, want)
		}
	}
}

func TestTwoNearDuplicatesInTheCheckAreNotEachOthersRepeat(t *testing.T) {
	mk := func(n int, title string) *store.Decision {
		return &store.Decision{ID: fmt.Sprintf("d%d", n), Number: n, Title: title, Kind: "choice", Scenario: "s", Section: "needs-you", State: store.StateClarityCheck}
	}
	d1, d2 := mk(1, "Which config layout"), mk(2, "Config layout, which one")
	all := []*store.Decision{d1, d2}
	first := ClarityPrompt(d1, nil, OpenNow(all, "d1"))
	second := ClarityPrompt(d2, nil, OpenNow(all, "d2"))
	if !strings.Contains(first, "<open>\nDecisions still open for the person:\nNone.\n</open>") {
		t.Errorf("the earlier one sees the later:\n%s", first)
	}
	if !strings.Contains(second, "d1: Which config layout\n</open>") {
		t.Errorf("the later one doesn't see the earlier:\n%s", second)
	}
}

func TestOpenNow(t *testing.T) {
	one := 1
	all := []*store.Decision{
		{ID: "d1", Title: "a", Section: "needs-you", State: "open"},
		{ID: "d2", Title: "b", Section: "claudes-call", State: "open"},
		{ID: "d3", Title: "c", Section: "needs-you", State: "withdrawn"},
		{ID: "d4", Title: "d", Section: "needs-you", State: "open", Answer: &store.Answer{Option: &one}},
		{ID: "d5", Title: "e", Section: "needs-you", State: "open"},
		{ID: "d6", Title: "f", Section: "history", State: "sent"},
	}
	for i, d := range all {
		d.Number = i + 1
	}
	got := OpenNow(all, "d5")
	if len(got) != 2 || got[0].ID != "d1" || got[1].ID != "d2" || got[0].Answer != "" {
		t.Errorf("got %+v", got)
	}
}

func TestParse(t *testing.T) {
	for out, want := range map[string]string{
		"easy-to-undo":                            "easy-to-undo",
		"  Hard-To-Undo.\n":                       "hard-to-undo",
		"leaves-machine\n":                        "leaves-machine",
		"changes-outcome.":                        "changes-outcome",
		"changes-outcome..":                       "",
		"leaves-machine because it pushes":        "",
		"Not easy-to-undo; this is hard-to-undo.": "",
		"It is easy-to-undo or hard-to-undo?":     "",
		"**easy-to-undo**":                        "",
		"":                                        "",
		"easy to undo":                            "",
		"I can't tell":                            "",
		"It deletes 40 files nobody has committed.\nhard-to-undo":          "hard-to-undo",
		"It pushes the branch.\n\n Leaves-Machine.\n":                      "leaves-machine",
		"easy-to-undo\nIt only renames a test file.":                       "",
		"easy-to-undo\nNo, it pushes too, so it isn't easy-to-undo.":       "",
		"It pushes the branch, so leaves-machine.\neasy-to-undo":           "",
		"Leaves-Machine\neasy-to-undo":                                     "",
		"hard-to-undo\n\nOn reflection, it can be restored.\neasy-to-undo": "",
		"It isn't easy-to-undo.\nhard-to-undo":                             "hard-to-undo",
		"It renames a test file. easy-to-undo":                             "",
	} {
		got, ok := Parse(out)
		if got != want || ok != (want != "") {
			t.Errorf("Parse(%q) = %q, %v; want %q", out, got, ok, want)
		}
	}
}

func TestPrompt(t *testing.T) {
	d := &store.Decision{
		ID: "d7", Kind: "choice", Impact: "easy-to-undo", Title: "Where the config file lives",
		Scenario: "It runs from packages/api and needs settings.",
		Options: []store.Option{
			{ID: 1, Label: "Project root", Changes: "one file at the root", Pros: []string{"one place to look"}},
			{ID: 2, Label: "Per package", Changes: "a file in each package", Cons: []string{"copies drift"}, Run: "git clean -fdx packages"},
		},
		Recommendation: &store.Recommendation{Option: 1, Reason: "other tools read from the root"},
	}
	p := Prompt(d)
	for _, want := range []string{
		"easy-to-undo: can be changed later without anyone noticing",
		"changes-outcome: changes what gets built or how it behaves",
		"hard-to-undo: deleting things, spending, a migration on real data",
		"leaves-machine: a push, a PR, a deploy, a message to people or a ticket update",
		"Title: Where the config file lives",
		"Scenario: It runs from packages/api and needs settings.",
		"1. Project root: one file at the root",
		"2. Per package: a file in each package (runs: git clean -fdx packages)",
		"Recommended: option 1",
		"First, in one sentence, what the recommended option would actually do",
		"alone on the last line, exactly one of these words",
		"Go by what the option does, not what it's about",
		"with nothing deleted, is easy-to-undo",
		"Deleting or overwriting anything that isn't committed is hard-to-undo, whatever it's called",
		"A name that people or other programs use is changes-outcome",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt has no %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "—") {
		t.Error("prompt has an em-dash")
	}
}

// Haiku isn't told the label the assistant gave, as it mostly gave the same one
// back.
func TestPromptLeavesOutTheLabel(t *testing.T) {
	d := &store.Decision{Title: "Whether old files are kept", Scenario: "The folder is full.", Impact: "easy-to-undo"}
	low := Prompt(d)
	d.Impact = "leaves-machine"
	if high := Prompt(d); low != high || strings.Contains(low, "label") {
		t.Errorf("the prompt gives the label away:\n%s", low)
	}
}

// The prompt has worked examples of every impact, before the decision itself.
func TestPromptHasAnExampleOfEachImpact(t *testing.T) {
	examples, _, found := strings.Cut(Prompt(&store.Decision{Title: "Where the config file lives"}), "The decision:")
	for _, x := range impacts {
		if !found || !strings.Contains(examples, "Answer: "+x.name) {
			t.Errorf("no example of %s:\n%s", x.name, examples)
		}
	}
}

// fakeRunner answers each check with out and err, after release closes
// when it is set, and keeps the prompts. A clarity check (its prompt starts
// with ClarityHead) is answered with clarityOut and clarityErr after
// clarityRelease closes instead; with clarityLies it answers clarityOut even
// when its context ends first.
type fakeRunner struct {
	mu             sync.Mutex
	out            string
	err            error
	release        chan struct{}
	clarityOut     string
	clarityErr     error
	clarityRelease chan struct{}
	clarityLies    bool
	prompts        []string
	ctxErr         error
}

func (f *fakeRunner) Run(ctx context.Context, _ *spend.Permit, prompt string) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	release := f.release
	if strings.HasPrefix(prompt, ClarityHead) {
		out, err, release, lies := f.clarityOut, f.clarityErr, f.clarityRelease, f.clarityLies
		f.mu.Unlock()
		if release != nil {
			select {
			case <-release:
			case <-ctx.Done():
				if lies {
					return out, nil
				}
				return "", ctx.Err()
			}
		}
		return out, err
	}
	f.mu.Unlock()
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			f.mu.Lock()
			f.ctxErr = ctx.Err()
			f.mu.Unlock()
			return "", ctx.Err()
		}
	}
	return f.out, f.err
}

type rig struct {
	t       *testing.T
	root    string
	st      *store.Store
	steps   *threshold.Steps
	runner  *fakeRunner
	lock    sync.Mutex
	c       *Checker
	mu      sync.Mutex
	notes   []string
	changed int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{t: t, root: filepath.Join(dir, "decisions"), steps: threshold.NewSteps(filepath.Join(dir, "data")), runner: &fakeRunner{}}
	r.st = store.Open(filepath.Join(r.root, "pantry-0123abcd"))
	r.c = &Checker{
		Runner: r.runner,
		Lock:   &r.lock,
		Steps:  r.steps,
		Note: func(tab, session, text string) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.notes = append(r.notes, tab+" "+session+": "+text)
			return nil
		},
		Changed: func() {
			r.mu.Lock()
			r.changed++
			r.mu.Unlock()
		},
	}
	return r
}

// add stores a decision as decisions_add does when it is to be checked.
func (r *rig) add(impact string) *store.Decision {
	r.t.Helper()
	d := &store.Decision{
		Kind: "choice", Title: "Where the config file lives", Scenario: "s", Impact: impact,
		Options:        []store.Option{{ID: 1, Label: "Project root"}, {ID: 2, Label: "Per package"}},
		Recommendation: &store.Recommendation{Option: 1, Reason: "r"},
		Session:        "s1", Tab: "t1", Project: "pantry", ProjectID: "pantry", Section: "needs-you", Checking: true,
	}
	if err := r.st.Add(d); err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (r *rig) read(id string) *store.Decision {
	r.t.Helper()
	d, err := r.st.Read(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (r *rig) noted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.notes...)
}

func TestSameOrLowerIsTaken(t *testing.T) {
	for _, haiku := range []string{"changes-outcome", "easy-to-undo"} {
		r := newRig(t)
		r.steps.SetProject("pantry", 3)
		r.add("changes-outcome")
		r.runner.out = haiku
		r.c.Check(r.st.Dir(), "d1")
		r.c.Wait()
		d := r.read("d1")
		if d.Checking || d.State != "sent" || d.Section != "claudes-call" || d.DecidedBy != "claude" || d.Step == nil || *d.Step != 3 ||
			d.Answer == nil || *d.Answer.Option != 1 {
			t.Errorf("%s: not taken: %+v", haiku, d)
		}
		if d.Impact != "changes-outcome" || d.ImpactRaisedFrom != "" || d.ImpactChecked != "changes-outcome" {
			t.Errorf("%s: impact %q raised from %q", haiku, d.Impact, d.ImpactRaisedFrom)
		}
		want := "t1 s1: Checked d1: taken as your call under step 3: option 1, Project root. Carry on; the person can overrule it."
		if got := r.noted(); len(got) != 1 || got[0] != want {
			t.Errorf("%s: notes %q", haiku, got)
		}
		if r.changed == 0 {
			t.Errorf("%s: changed not told", haiku)
		}
	}
}

func TestHigherWaitsForA(t *testing.T) {
	r := newRig(t)
	r.add("easy-to-undo")
	r.runner.out = "leaves-machine"
	r.c.Check(r.st.Dir(), "d1")
	r.c.Wait()
	d := r.read("d1")
	if d.Checking || d.State != "open" || d.Section != "needs-you" || d.DecidedBy != "" || d.Answer != nil {
		t.Errorf("not waiting: %+v", d)
	}
	if d.Impact != "leaves-machine" || d.ImpactRaisedFrom != "easy-to-undo" {
		t.Errorf("impact %q raised from %q", d.Impact, d.ImpactRaisedFrom)
	}
	want := "t1 s1: Checked d1: it looks leaves-machine rather than easy-to-undo, so it waits for the person."
	if got := r.noted(); len(got) != 1 || got[0] != want {
		t.Errorf("notes %q", got)
	}
}

func TestFailureOrTimeoutWaitsForA(t *testing.T) {
	cases := map[string]func(*rig){
		"error":     func(r *rig) { r.runner.err = errors.New("exit status 1") },
		"no answer": func(r *rig) { r.runner.out = "I'm not sure." },
		"timeout": func(r *rig) {
			r.runner.release = make(chan struct{})
			r.c.Timeout = 20 * time.Millisecond
		},
	}
	for name, set := range cases {
		r := newRig(t)
		r.add("easy-to-undo")
		r.runner.out = "easy-to-undo"
		set(r)
		r.c.Check(r.st.Dir(), "d1")
		r.c.Wait()
		d := r.read("d1")
		if d.Checking || d.State != "open" || d.Impact != "easy-to-undo" || d.ImpactRaisedFrom != "" {
			t.Errorf("%s: %+v", name, d)
		}
		want := "t1 s1: Checked d1: the check didn't finish, so it waits for the person."
		if got := r.noted(); len(got) != 1 || got[0] != want {
			t.Errorf("%s: notes %q", name, got)
		}
	}
}

func TestTheDefaultTimeoutIsThirtySeconds(t *testing.T) {
	if DefaultTimeout != 30*time.Second {
		t.Errorf("DefaultTimeout %v", DefaultTimeout)
	}
}

// A decision that changed while it was checked keeps its change, no
// longer checking, and Claude isn't told.
func TestAChangedDecisionDropsTheResult(t *testing.T) {
	cases := map[string]func(d *store.Decision){
		"answered":  func(d *store.Decision) { one := 1; d.State, d.Answer = "ready", &store.Answer{Option: &one} },
		"withdrawn": func(d *store.Decision) { d.State = "withdrawn" },
		"updated": func(d *store.Decision) {
			d.Revisions = append(d.Revisions, store.Revision{At: "x", Summary: "added option 3", Before: []byte("{}")})
		},
		"parked": func(d *store.Decision) { d.State = "parked" },
	}
	for name, change := range cases {
		r := newRig(t)
		r.add("easy-to-undo")
		r.runner.out = "easy-to-undo"
		r.runner.release = make(chan struct{})
		r.c.Check(r.st.Dir(), "d1")
		// Meanwhile, under the tools' lock as the tools and the pane do.
		for {
			r.runner.mu.Lock()
			n := len(r.runner.prompts)
			r.runner.mu.Unlock()
			if n > 0 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		r.lock.Lock()
		d := r.read("d1")
		change(d)
		if err := r.st.Write(d); err != nil {
			t.Fatal(err)
		}
		r.lock.Unlock()
		close(r.runner.release)
		r.c.Wait()
		d = r.read("d1")
		if d.Checking || d.DecidedBy != "" {
			t.Errorf("%s: %+v", name, d)
		}
		if got := r.noted(); len(got) != 0 {
			t.Errorf("%s: notes %q", name, got)
		}
	}
}

// The step went down while it was checked: it no longer takes the decision,
// so it waits for the user.
func TestAStepNowBelowWaitsForA(t *testing.T) {
	r := newRig(t)
	r.steps.SetProject("pantry", 3)
	r.add("changes-outcome")
	r.runner.out = "changes-outcome"
	r.steps.SetProject("pantry", 2)
	r.c.Check(r.st.Dir(), "d1")
	r.c.Wait()
	d := r.read("d1")
	if d.Checking || d.State != "open" || d.DecidedBy != "" {
		t.Errorf("%+v", d)
	}
	if d := r.read("d1"); d.ImpactChecked != d.Impact {
		t.Errorf("passed, but it says %q was checked", d.ImpactChecked)
	}
	want := "t1 s1: Checked d1: the step changed while it was checked, so it waits for the person."
	if got := r.noted(); len(got) != 1 || got[0] != want {
		t.Errorf("notes %q", got)
	}
}

// The model runs without the tools' lock held.
func TestTheModelRunsWithoutTheLock(t *testing.T) {
	r := newRig(t)
	r.add("easy-to-undo")
	r.runner.out = "easy-to-undo"
	r.runner.release = make(chan struct{})
	r.c.Check(r.st.Dir(), "d1")
	for {
		r.runner.mu.Lock()
		n := len(r.runner.prompts)
		r.runner.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !r.lock.TryLock() {
		t.Fatal("the lock is held while the model runs")
	}
	r.lock.Unlock()
	close(r.runner.release)
	r.c.Wait()
}

// Check called twice for one decision runs it once.
func TestOneCheckAtATimePerDecision(t *testing.T) {
	r := newRig(t)
	r.add("easy-to-undo")
	r.runner.out = "easy-to-undo"
	r.runner.release = make(chan struct{})
	r.c.Check(r.st.Dir(), "d1")
	r.c.Check(r.st.Dir(), "d1")
	close(r.runner.release)
	r.c.Wait()
	if len(r.runner.prompts) != 1 || len(r.noted()) != 1 {
		t.Errorf("prompts %d, notes %q", len(r.runner.prompts), r.noted())
	}
}

// On start every decision still being checked is checked again; others,
// and the mod's scratch folders, are left alone.
func TestResume(t *testing.T) {
	r := newRig(t)
	r.add("easy-to-undo")
	plain := r.add("easy-to-undo")
	plain.Checking = false
	r.st.Write(plain)
	scratch := store.Open(filepath.Join(r.root, "tmp-1"))
	scratch.Add(&store.Decision{Kind: "choice", Title: "t", Checking: true, Recommendation: &store.Recommendation{Option: 1}})
	r.runner.out = "easy-to-undo"
	r.c.Resume(r.root)
	r.c.Wait()
	if len(r.runner.prompts) != 1 || r.read("d1").State != "sent" || r.read("d2").State != "open" {
		t.Errorf("prompts %d, d1 %s, d2 %s", len(r.runner.prompts), r.read("d1").State, r.read("d2").State)
	}
	if _, err := os.Stat(r.root); err != nil {
		t.Fatal(err)
	}
}

// Closed, a check under way is dropped: the decision stays checking, for
// the next start.
func TestCloseLeavesItChecking(t *testing.T) {
	r := newRig(t)
	r.add("easy-to-undo")
	r.runner.release = make(chan struct{})
	r.c.Check(r.st.Dir(), "d1")
	for {
		r.runner.mu.Lock()
		n := len(r.runner.prompts)
		r.runner.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r.c.Close()
	r.c.Wait()
	if d := r.read("d1"); !d.Checking || d.State != "open" {
		t.Errorf("%+v", d)
	}
	if got := r.noted(); len(got) != 0 {
		t.Errorf("notes %q", got)
	}
	// And no new check starts.
	r.c.Check(r.st.Dir(), "d1")
	r.c.Wait()
	if len(r.runner.prompts) != 1 {
		t.Errorf("prompts %d", len(r.runner.prompts))
	}
}

// The impacts the check describes are the ones decisions_add describes to
// Claude.
func TestImpactsMatchTheAddSchema(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "schemas", "decisions_add.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range impacts {
		// The schema leaves out the example, to stay short.
		means, _, _ := strings.Cut(strings.TrimSuffix(x.means, "."), ", such as")
		if !strings.Contains(string(b), x.name+": "+means) {
			t.Errorf("the schema doesn't describe %s as %q", x.name, means)
		}
	}
}

// At most two checks run at once; the rest wait their turn.
func TestAtMostTwoChecksAtOnce(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 3; i++ {
		r.add("easy-to-undo")
	}
	r.runner.out = "easy-to-undo"
	r.runner.release = make(chan struct{})
	for _, id := range []string{"d1", "d2", "d3"} {
		r.c.Check(r.st.Dir(), id)
	}
	started := func() int {
		r.runner.mu.Lock()
		defer r.runner.mu.Unlock()
		return len(r.runner.prompts)
	}
	for started() < 2 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if n := started(); n != 2 {
		t.Fatalf("%d checks running, want 2", n)
	}
	close(r.runner.release)
	r.c.Wait()
	if n := started(); n != 3 || len(r.noted()) != 3 {
		t.Errorf("prompts %d, notes %q", n, r.noted())
	}
}

// claude is looked for on PATH, then in ~/.local/bin, then in
// ~/.claude/local.
func TestFindClaude(t *testing.T) {
	home := t.TempDir()
	onPath := func(string) (string, error) { return "/opt/bin/claude", nil }
	notOnPath := func(string) (string, error) { return "", errors.New("not found") }
	if got, err := findClaude(home, onPath); err != nil || got != "/opt/bin/claude" {
		t.Errorf("on PATH: %q %v", got, err)
	}
	if _, err := findClaude(home, notOnPath); err == nil {
		t.Error("found a claude that isn't there")
	}
	put := func(rel string) string {
		p := filepath.Join(home, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	local := put(".claude/local/claude")
	if got, err := findClaude(home, notOnPath); err != nil || got != local {
		t.Errorf("~/.claude/local: %q %v", got, err)
	}
	bin := put(".local/bin/claude")
	if got, err := findClaude(home, notOnPath); err != nil || got != bin {
		t.Errorf("~/.local/bin first: %q %v", got, err)
	}
}

// On start, a decision still marked checking that is no longer open (the user
// discussed or answered it before the check finished) stops checking.
func TestResumeClearsCheckingOnOneNoLongerOpen(t *testing.T) {
	r := newRig(t)
	d := r.add("easy-to-undo")
	d.State = "live"
	r.st.Write(d)
	r.c.Resume(r.root)
	r.c.Wait()
	if d := r.read("d1"); d.Checking || d.State != "live" || len(r.runner.prompts) != 0 {
		t.Errorf("%+v, prompts %d", d, len(r.runner.prompts))
	}
}

func TestClarityPromptCarriesTheRules(t *testing.T) {
	d := &store.Decision{
		Kind: "choice", Title: "Where the config file lives", Scenario: "It runs from packages/api and needs settings.",
		Options: []store.Option{
			{ID: 1, Label: "Project root", Changes: "one file at the root", Pros: []string{"one place", "simple"}, Cons: []string{"copies drift"}},
			{ID: 2, Label: "Per package"},
		},
		Recommendation: &store.Recommendation{Option: 1, Reason: "r"},
	}
	p := ClarityPrompt(d, []Answered{{ID: "d3", Title: "Which region", Answer: "option 2, Per package", On: "2026-12-01"}}, nil)
	if !strings.HasPrefix(p, ClarityHead) {
		t.Errorf("head: %q", p)
	}
	for _, want := range []string{
		ClarityHead + " The person wasn't in the assistant's session, so the decision has to make sense to someone reading it cold. Your job is to catch the problems below before it reaches them.\n\n<decision>\nKind: choice\nTitle: Where the config file lives\n",
		"Scenario: It runs from packages/api and needs settings.\n",
		"Options:\n1. Project root: one file at the root\n  Pros: one place; simple\n  Cons: copies drift\n2. Per package\n",
		"Recommended: option 1, because r\n</decision>\n\n",
		"<answered>\nDecisions the person already answered in the last 14 days:\nd3: Which region. Answered on 2026-12-01: option 2, Per package\n</answered>\n\n<open>\nDecisions still open for the person:\nNone.\n</open>\n\n",
		"Problems to catch, in this order:\n" +
			"- Repeat: it asks the same question as one in the answered or open list, even in different words (\"Postgres or MySQL for storage\" repeats \"Which database to use\"). Answer REPEAT d<N>.\n" +
			"- Scenario: it only states a property or says something is hard, slow, risky or has trade-offs (\"the lookup could be slow\", \"there are trade-offs in how caching works\") instead of something concrete happening to someone (\"run from a subfolder, it takes eight seconds\"). Judge the Scenario line on its own: concrete options, pros or cons don't make up for it. Answer REFUSE scenario: <reason>.\n" +
			"- Title: a function, class, variable or file name, or shorthand a reader outside the session wouldn't know. Answer REFUSE title: <reason>.\n" +
			"- Numbers: a ticket, PR or decision number is the thing being talked about (\"PR 12 approach\"); a number in brackets after a description is fine. Answer REFUSE title: <reason>.\n" +
			"- Options (choice only): a choice with fewer than two real options (one option, or \"do nothing\" straw men with no pros). Findings, go-aheads and assumptions bring their own options and pass this; questions, edits, orders and tasks have none and pass this. Answer REFUSE options: <reason>.\n" +
			"- Checked: what the assistant says it checked names nothing concrete (a file, command, test or result), only that it looked (\"I looked into it\", \"it seems fine overall\"). Answer REFUSE checked: <reason>.\n" +
			"- Example: the Scenario describes a property of the system rather than walking through what happens to someone, step by step. Answer REFUSE example: <reason>.\n" +
			"- If nothing is done: it says nothing about a consequence (\"things could get worse over time\"), or names no one and nothing affected. Answer REFUSE ifNothing: <reason>.\n" +
			"- Next step: an option's text after its label isn't an action the assistant would take (\"go with this approach\", \"option 2 approach\"). Answer REFUSE options: an option's next step isn't an action, and name the option.\n" +
			"- Bundled title: the title asks two questions at once (\"whether to merge, and who reviews it\") or uses a label only the session knows (a workstream key, \"step 5\", a board or screen name such as \"K3\"). Answer REFUSE title: it bundles two questions or uses an internal label.\n" +
			"- Simplest option: a choice offers no do-nothing or simplest option when one obviously exists (leaving things as they are, or the smaller change). Answer REFUSE options: a choice that leaves out the simplest option.\n\n" +
			"Only these problems count, never style or tone. A genuinely borderline case passes; one that matches a description above is not borderline.\n\n" +
			"Answer with one line and nothing else, no reasoning before or after it: REPEAT d<N>, REFUSE <field>: <reason>, or OK if none of the problems is there.\n",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in\n%s", want, p)
		}
	}
	if strings.Contains(p, "Problem:") {
		t.Errorf("empty problem is shown")
	}
	d.Problem = "p"
	if !strings.Contains(ClarityPrompt(d, nil, nil), "Problem: p\n") {
		t.Errorf("problem left out")
	}
	if !strings.Contains(ClarityPrompt(d, nil, nil), "Decisions the person already answered in the last 14 days:\nNone.\n</answered>") {
		t.Errorf("no None line")
	}
	d.Options, d.Recommendation = nil, nil
	if q := ClarityPrompt(d, nil, nil); strings.Contains(q, "\nOptions:\n") || strings.Contains(q, "Recommended:") {
		t.Errorf("empty blocks shown:\n%s", q)
	}
	if q := ClarityPrompt(d, nil, nil); strings.Contains(q, "—") || !strings.HasSuffix(q, "or OK if none of the problems is there.\n") || strings.Index(q, "<decision>") > strings.Index(q, "Problems to catch") {
		t.Errorf("not decision first, rules after, answer format last, no em-dash:\n%s", q)
	}
}

func TestParseClarity(t *testing.T) {
	ok := map[string]Verdict{
		"OK":                                  {},
		" OK \n":                              {},
		"REFUSE scenario: states a property":  {Field: "scenario", Reason: "states a property"},
		"REFUSE Title: a function name":       {Field: "title", Reason: "a function name"},
		"REFUSE options:  only one real one ": {Field: "options", Reason: "only one real one"},
		"REFUSE problem: vague":               {Field: "problem", Reason: "vague"},
		"REPEAT d12\n":                        {Repeat: "d12"},
		"REPEAT d3: same question as d3":      {Repeat: "d3"},
		"REPEAT d3 asks where the file lives": {Repeat: "d3"},
		"REPEAT d14:":                         {Repeat: "d14"},
	}
	for in, want := range ok {
		got, good := ParseClarity(in)
		if !good || got != want {
			t.Errorf("%q: got %+v %v, want %+v", in, got, good, want)
		}
	}
	for _, in := range []string{"", "ok", "OK.", "ok fine", "OK - looks clear", "REPEAT d4.", "REFUSE colour: x", "REFUSE scenario:", "REFUSE scenario: a\nmore", "REPEAT 12", "REPEAT d", "REPEAT d1x", "Sure! OK", "REPEAT d: x", "REPEAT d 3", "REPEAT d3.", "REPEAT d3, same", "REPEAT d3: a\nmore"} {
		if v, good := ParseClarity(in); good {
			t.Errorf("%q should be unreadable, got %+v", in, v)
		}
	}
}

func TestAnsweredRecently(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ago := func(days int) string { return now.Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano) }
	opt := 2
	all := []*store.Decision{
		{Number: 5, ID: "d5", Title: "text", Answer: &store.Answer{Text: "use it", AnsweredAt: ago(1)}},
		{Number: 2, ID: "d2", Title: "opt", Options: []store.Option{{ID: 1, Label: "Project root"}, {ID: 2, Label: "Per package"}}, Answer: &store.Answer{Option: &opt, AnsweredAt: ago(13)}},
		{Number: 3, ID: "d3", Title: "old", Answer: &store.Answer{Text: "x", AnsweredAt: ago(15)}},
		{Number: 4, ID: "d4", Title: "claude", DecidedBy: "claude", Answer: &store.Answer{Text: "x", AnsweredAt: ago(1)}},
		{Number: 6, ID: "d6", Title: "open"},
	}
	got := AnsweredRecently(all, now)
	want := []Answered{
		{ID: "d2", Title: "opt", Answer: "option 2, Per package", On: now.Add(-13 * 24 * time.Hour).Format("2006-01-02")},
		{ID: "d5", Title: "text", Answer: "use it", On: "2026-12-10"},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// addClarity stores a decision as decisions_add does with the clarity check
// on: in clarity-check, not yet checking, easy-to-undo.
func (r *rig) addClarity(title, scenario string) *store.Decision {
	r.t.Helper()
	d := &store.Decision{
		Kind: "choice", Title: title, Scenario: scenario, Impact: "easy-to-undo",
		Options:        []store.Option{{ID: 1, Label: "Project root"}, {ID: 2, Label: "Per package"}},
		Recommendation: &store.Recommendation{Option: 1, Reason: "r"},
		Session:        "s1", Tab: "t1", Project: "pantry", ProjectID: "pantry", Section: "needs-you", State: store.StateClarityCheck,
	}
	if err := r.st.Add(d); err != nil {
		r.t.Fatal(err)
	}
	return d
}

// write writes d as it is, under the tools' lock.
func (r *rig) write(d *store.Decision) {
	r.t.Helper()
	r.lock.Lock()
	defer r.lock.Unlock()
	if err := r.st.Write(d); err != nil {
		r.t.Fatal(err)
	}
}

// refusedAgo stores a decision withdrawn by the clarity check ago, as an
// earlier add the check refused.
func (r *rig) refusedAgo(title, scenario string, ago time.Duration) *store.Decision {
	r.t.Helper()
	d := r.addClarity(title, scenario)
	d.State, d.WithdrawnBy, d.WithdrawnReason = "withdrawn", store.WithdrawnByCheck, "scenario: vague"
	r.write(d)
	r.backdate(d.ID, ago)
	return d
}

// backdate sets a decision's updatedAt ago, which Write would stamp as now.
func (r *rig) backdate(id string, ago time.Duration) {
	r.t.Helper()
	path := filepath.Join(r.st.Dir(), id+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		r.t.Fatal(err)
	}
	m["updatedAt"] = time.Now().Add(-ago).UTC().Format("2006-01-02T15:04:05.000Z")
	b, _ = json.Marshal(m)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// clarity runs the clarity check of id and gives the reply it settled with.
func (r *rig) clarity(id string) tools.Reply {
	r.t.Helper()
	w := r.c.Clarity(r.st.Dir(), id)
	reply, ok := w.Await(5*time.Second, nil)
	r.c.Wait()
	if !ok {
		r.t.Fatalf("%s: the wait wasn't settled", id)
	}
	return reply
}

// started waits until the runner has had n prompts.
func (r *rig) started(n int) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.runner.mu.Lock()
		got := len(r.runner.prompts)
		r.runner.mu.Unlock()
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%d prompts, want %d", got, n)
		}
		time.Sleep(time.Millisecond)
	}
}

func (r *rig) prompts() []string {
	r.runner.mu.Lock()
	defer r.runner.mu.Unlock()
	return append([]string(nil), r.runner.prompts...)
}

const notChecked = " (The clarity check didn't answer in time, so it's marked not checked.)"

func refusedText(id, field, reason string) string {
	how := field
	if field == "scenario" {
		how = "scenario as what someone sees or does, step by step,"
	}
	return "decisions_add refused by the clarity check: " + field + ": " + reason + ". It's kept as withdrawn (" + id + ") and the person won't see it. Rewrite the " + how + " and add it again; the same text will be refused again."
}

func TestAClearDecisionOpensThenTheImpactCheckRuns(t *testing.T) {
	r := newRig(t)
	r.addClarity("Where the config file lives", "s")
	r.runner.clarityOut = "OK"
	r.runner.out = "easy-to-undo"
	reply := r.clarity("d1")
	if reply != (tools.Reply{Text: tools.CheckingText("d1")}) {
		t.Errorf("reply %+v", reply)
	}
	d := r.read("d1")
	if d.State != "sent" || d.DecidedBy != "claude" || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
	if p := r.prompts(); len(p) != 2 || !strings.HasPrefix(p[0], ClarityHead) || strings.HasPrefix(p[1], ClarityHead) {
		t.Errorf("prompts %q", p)
	}
}

func TestAClearDecisionAboveTheStepJustOpens(t *testing.T) {
	r := newRig(t)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.runner.clarityOut = "OK"
	reply := r.clarity("d1")
	if reply != (tools.Reply{Text: "Added d1 to the pane. 1 open."}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "open" || d.Checking || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
	if p := r.prompts(); len(p) != 1 {
		t.Errorf("prompts %d", len(p))
	}
	if got := r.noted(); len(got) != 0 {
		t.Errorf("notes %q", got)
	}
	if r.changed == 0 {
		t.Error("changed not told")
	}
}

func TestEachUnclearKindIsRefused(t *testing.T) {
	for out, want := range map[string][2]string{
		"REFUSE scenario: states a property":   {"scenario", "states a property"},
		"REFUSE title: a function name":        {"title", "a function name"},
		"REFUSE options: only one real choice": {"options", "only one real choice"},
		"REFUSE title: PR 12 is the subject":   {"title", "PR 12 is the subject"},
	} {
		r := newRig(t)
		r.addClarity("Where the config file lives", "s")
		r.runner.clarityOut = out
		reply := r.clarity("d1")
		if reply != (tools.Reply{Text: refusedText("d1", want[0], want[1]), IsError: true}) {
			t.Errorf("%s: reply %+v", out, reply)
		}
		d := r.read("d1")
		if d.State != "withdrawn" || d.WithdrawnBy != "check" || d.WithdrawnReason != want[0]+": "+want[1] || d.Checking {
			t.Errorf("%s: %+v", out, d)
		}
		if len(r.prompts()) != 1 || len(r.noted()) != 0 {
			t.Errorf("%s: prompts %d notes %q", out, len(r.prompts()), r.noted())
		}
	}
}

func TestARepeatIsRefusedWithTheEarlierAnswer(t *testing.T) {
	r := newRig(t)
	two := 2
	answered := func(title string, ago time.Duration) {
		d := r.addClarity(title, "s")
		d.State = "sent"
		d.Answer = &store.Answer{Option: &two, AnsweredAt: time.Now().Add(-ago).UTC().Format(time.RFC3339Nano)}
		r.write(d)
	}
	answered("An old question", 15*24*time.Hour)
	answered("Which config layout", 2*24*time.Hour)
	r.addClarity("Config layout again", "s")
	r.runner.clarityOut = "REPEAT d2"
	reply := r.clarity("d3")
	on := time.Now().Add(-2 * 24 * time.Hour).UTC().Format("2006-01-02")
	want := "decisions_add refused by the clarity check: the person answered this as d2 on " + on + ": option 2, Per package. Act on that answer rather than asking again. If something has changed since, add it again saying what changed in the scenario."
	if reply != (tools.Reply{Text: want, IsError: true}) {
		t.Errorf("reply %+v\nwant %q", reply, want)
	}
	d := r.read("d3")
	if d.State != "withdrawn" || d.WithdrawnBy != "check" || d.WithdrawnReason != "repeats d2" {
		t.Errorf("%+v", d)
	}
	p := r.prompts()
	if len(p) != 1 || strings.Contains(p[0], "An old question") || !strings.Contains(p[0], "d2: Which config layout") {
		t.Errorf("prompt %q", p)
	}
}

func TestARepeatOfAnOpenOneIsRefusedAndTheOpenListIsInThePrompt(t *testing.T) {
	r := newRig(t)
	first := r.addClarity("Which config layout", "s")
	first.State, first.Section = "open", "needs-you"
	r.write(first)
	r.addClarity("Config layout again", "s")
	r.runner.clarityOut = "REPEAT d1"
	reply := r.clarity("d2")
	want := `decisions_add refused by the clarity check: this repeats d1 "Which config layout", which is still open. Wait for the person's answer to that. If the question has changed, add it again with supersedes: d1 and say what changed in the scenario.`
	if reply != (tools.Reply{Text: want, IsError: true}) {
		t.Errorf("reply %+v\nwant %q", reply, want)
	}
	if d := r.read("d2"); d.State != "withdrawn" || d.WithdrawnReason != "repeats d1" {
		t.Errorf("%+v", d)
	}
	if p := r.prompts(); len(p) != 1 || !strings.Contains(p[0], "<open>\nDecisions still open for the person:\nd1: Which config layout\n</open>") {
		t.Errorf("prompt %q", p)
	}
}

// One Claude has acted on unchecked can't be replaced, so that isn't suggested.
func TestARepeatOfOneThatCantBeReplacedSaysFollowsUp(t *testing.T) {
	r := newRig(t)
	first := r.addClarity("Which config layout", "s")
	first.State, first.Section, first.Outcomes = "open", "needs-you", []store.Outcome{{Did: "Per package."}}
	r.write(first)
	r.addClarity("Config layout again", "s")
	r.runner.clarityOut = "REPEAT d1"
	want := `decisions_add refused by the clarity check: this repeats d1 "Which config layout", which is still open. Wait for the person's answer to that. If this moves on from it, add it again with followsUp: d1 and say what changed in the scenario.`
	if reply := r.clarity("d2"); reply != (tools.Reply{Text: want, IsError: true}) {
		t.Errorf("reply %+v\nwant %q", reply, want)
	}
}

// A REPEAT naming a decision that isn't in the answered list can't be acted
// on, so the check counts as not having run.
func TestARepeatOfOneNotAnsweredIsNotChecked(t *testing.T) {
	r := newRig(t)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.runner.clarityOut = "REPEAT d9"
	reply := r.clarity("d1")
	if reply != (tools.Reply{Text: "Added d1 to the pane. 1 open." + notChecked}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "open" || d.Clarity != "not-checked" {
		t.Errorf("%+v", d)
	}
}

func TestASecondRefusalWithinTheWindowOpensFlagged(t *testing.T) {
	r := newRig(t)
	r.refusedAgo("Config", "it might be slow", 5*time.Minute)
	r.addClarity("Where the config file lives", "run from a subfolder, it takes eight seconds")
	r.runner.clarityOut = "REFUSE scenario: still a property"
	r.runner.out = "easy-to-undo"
	reply := r.clarity("d2")
	if reply != (tools.Reply{Text: "Added d2 to the pane, flagged as possibly unclear: scenario: still a property. The person will see the flag."}) {
		t.Errorf("reply %+v", reply)
	}
	d := r.read("d2")
	if d.State != "open" || d.Clarity != "flagged" || d.ClarityReason != "scenario: still a property" || d.Checking || d.WithdrawnBy != "" {
		t.Errorf("%+v", d)
	}
	if p := r.prompts(); len(p) != 1 {
		t.Errorf("the impact check ran: %d prompts", len(p))
	}
}

func TestARefusalAfterTheWindowIsWithdrawn(t *testing.T) {
	r := newRig(t)
	r.refusedAgo("Config", "it might be slow", 16*time.Minute)
	r.addClarity("Where the config file lives", "other")
	r.runner.clarityOut = "REFUSE scenario: still a property"
	if reply := r.clarity("d2"); !reply.IsError {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d2"); d.State != "withdrawn" || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
}

func TestTheSameRefusedTextIsRefusedAgain(t *testing.T) {
	r := newRig(t)
	r.refusedAgo("Config", "it might be slow", time.Minute)
	r.addClarity("Config", "it might be slow")
	r.runner.clarityOut = "REFUSE scenario: states a property"
	if reply := r.clarity("d2"); reply != (tools.Reply{Text: refusedText("d2", "scenario", "states a property"), IsError: true}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d2"); d.State != "withdrawn" || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
}

func TestARepeatIsRefusedEvenAfterARefusal(t *testing.T) {
	r := newRig(t)
	two := 2
	a := r.addClarity("Which config layout", "s")
	a.State = "sent"
	a.Answer = &store.Answer{Option: &two, AnsweredAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)}
	r.write(a)
	r.refusedAgo("Config", "it might be slow", time.Minute)
	r.addClarity("Config layout again", "other")
	r.runner.clarityOut = "REPEAT d1"
	if reply := r.clarity("d3"); !reply.IsError || !strings.Contains(reply.Text, "as d1 on") {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d3"); d.State != "withdrawn" || d.WithdrawnReason != "repeats d1" {
		t.Errorf("%+v", d)
	}
}

func TestPreviousRefusalIsTheOneBeforeThisOne(t *testing.T) {
	r := newRig(t)
	r.refusedAgo("Config", "it might be slow", time.Minute)
	open := r.addClarity("Something else", "s")
	open.State = "open"
	r.write(open)
	r.addClarity("Where the config file lives", "other")
	r.runner.clarityOut = "REFUSE scenario: states a property"
	if reply := r.clarity("d3"); !reply.IsError {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d3"); d.State != "withdrawn" || d.Clarity != "" {
		t.Errorf("%+v", d)
	}
}

// The previous add is this session's: another session's refusal doesn't
// let this one through.
func TestAnotherSessionsRefusalDoesntCount(t *testing.T) {
	r := newRig(t)
	other := r.refusedAgo("Config", "it might be slow", time.Minute)
	other.Session = "s2"
	r.write(other)
	r.addClarity("Where the config file lives", "other")
	r.runner.clarityOut = "REFUSE scenario: states a property"
	if reply := r.clarity("d2"); !reply.IsError {
		t.Errorf("reply %+v", reply)
	}
}

func TestAFailedOrUnreadableCheckOpensNotChecked(t *testing.T) {
	for name, set := range map[string]func(*fakeRunner){
		"failed":     func(f *fakeRunner) { f.clarityErr = errors.New("exit status 1"); f.clarityOut = "OK" },
		"unreadable": func(f *fakeRunner) { f.clarityOut = "Looks fine" },
	} {
		r := newRig(t)
		d := r.addClarity("Where the config file lives", "s")
		d.Impact = "changes-outcome"
		r.write(d)
		set(r.runner)
		reply := r.clarity("d1")
		if reply != (tools.Reply{Text: "Added d1 to the pane. 1 open." + notChecked}) {
			t.Errorf("%s: reply %+v", name, reply)
		}
		if d := r.read("d1"); d.State != "open" || d.Clarity != "not-checked" || d.Checking {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

// Not checked, it still goes on to the impact check when the step takes it.
func TestANotCheckedDecisionStillHasItsImpactChecked(t *testing.T) {
	r := newRig(t)
	r.addClarity("Where the config file lives", "s")
	r.runner.clarityOut = "Looks fine"
	r.runner.out = "easy-to-undo"
	if reply := r.clarity("d1"); reply != (tools.Reply{Text: tools.CheckingText("d1") + notChecked}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "sent" || d.Clarity != "not-checked" {
		t.Errorf("%+v", d)
	}
}

func setClarityTimeout(t *testing.T, d time.Duration) {
	was := ClarityTimeout
	ClarityTimeout = d
	t.Cleanup(func() { ClarityTimeout = was })
}

func TestAClarityCheckPastItsTimeOpensNotChecked(t *testing.T) {
	setClarityTimeout(t, 50*time.Millisecond)
	r := newRig(t)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.runner.clarityRelease = make(chan struct{})
	r.runner.clarityLies = true
	r.runner.clarityOut = "REFUSE title: x"
	reply := r.clarity("d1")
	if reply != (tools.Reply{Text: "Added d1 to the pane. 1 open." + notChecked}) {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "open" || d.Clarity != "not-checked" || d.WithdrawnBy != "" {
		t.Errorf("%+v", d)
	}
}

// The time limit starts when add asks for the check, so time spent waiting
// for a turn counts.
func TestTimeWaitingForATurnCounts(t *testing.T) {
	setClarityTimeout(t, 50*time.Millisecond)
	r := newRig(t)
	r.add("easy-to-undo")
	r.add("easy-to-undo")
	r.runner.release = make(chan struct{})
	r.c.Check(r.st.Dir(), "d1")
	r.c.Check(r.st.Dir(), "d2")
	r.started(2)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.runner.clarityOut = "REFUSE title: x"
	w := r.c.Clarity(r.st.Dir(), "d3")
	reply, ok := w.Await(5*time.Second, nil)
	close(r.runner.release)
	r.c.Wait()
	if !ok || reply.Text != "Added d3 to the pane. 3 open."+notChecked {
		t.Errorf("reply %+v %v", reply, ok)
	}
	if p := r.prompts(); len(p) != 2 {
		t.Errorf("the clarity check ran after its time: %d prompts", len(p))
	}
}

func TestALateResultGoesOutAsANote(t *testing.T) {
	for out, want := range map[string][]string{
		"REFUSE scenario: x": {"t1 s1: " + refusedText("d1", "scenario", "x")},
		"OK":                 nil,
	} {
		r := newRig(t)
		d := r.addClarity("Where the config file lives", "s")
		d.Impact = "changes-outcome"
		r.write(d)
		r.runner.clarityOut = out
		r.runner.clarityRelease = make(chan struct{})
		w := r.c.Clarity(r.st.Dir(), "d1")
		if _, ok := w.Await(time.Millisecond, nil); ok {
			t.Fatalf("%s: settled early", out)
		}
		close(r.runner.clarityRelease)
		r.c.Wait()
		if got := r.noted(); len(got) != len(want) || (len(want) == 1 && got[0] != want[0]) {
			t.Errorf("%s: notes %q", out, got)
		}
	}
}

func TestAChangedDecisionDropsTheClarityResult(t *testing.T) {
	r := newRig(t)
	r.addClarity("Where the config file lives", "s")
	r.runner.clarityOut = "OK"
	r.runner.clarityRelease = make(chan struct{})
	w := r.c.Clarity(r.st.Dir(), "d1")
	r.started(1)
	d := r.read("d1")
	d.State = "withdrawn"
	r.write(d)
	close(r.runner.clarityRelease)
	reply, ok := w.Await(5*time.Second, nil)
	r.c.Wait()
	if !ok || reply != (tools.Reply{Text: tools.ClarityWaitText("d1")}) {
		t.Errorf("reply %+v %v", reply, ok)
	}
	if d := r.read("d1"); d.State != "withdrawn" || d.Clarity != "" || d.Checking {
		t.Errorf("%+v", d)
	}
	if len(r.prompts()) != 1 || len(r.noted()) != 0 {
		t.Errorf("prompts %d notes %q", len(r.prompts()), r.noted())
	}
}

func TestTheStepIsReadWhenTheCheckPasses(t *testing.T) {
	r := newRig(t)
	d := r.addClarity("Where the config file lives", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.runner.clarityOut = "OK"
	r.runner.out = "changes-outcome"
	r.runner.clarityRelease = make(chan struct{})
	w := r.c.Clarity(r.st.Dir(), "d1")
	r.started(1)
	r.steps.SetProject("pantry", 3)
	close(r.runner.clarityRelease)
	reply, _ := w.Await(5*time.Second, nil)
	r.c.Wait()
	if reply.Text != tools.CheckingText("d1") {
		t.Errorf("reply %+v", reply)
	}
	if d := r.read("d1"); d.State != "sent" || d.DecidedBy != "claude" {
		t.Errorf("%+v", d)
	}
}

func TestARefusedReplacementLeavesTheEarlierOneStanding(t *testing.T) {
	for out, want := range map[string]string{"REFUSE title: x": "open", "OK": "superseded"} {
		r := newRig(t)
		old := r.addClarity("Config", "s")
		old.State = "open"
		r.write(old)
		d := r.addClarity("Where the config file lives", "s")
		d.Supersedes, d.Impact = "d1", "changes-outcome"
		r.write(d)
		r.runner.clarityOut = out
		reply := r.clarity("d2")
		d1 := r.read("d1")
		if d1.State != want {
			t.Errorf("%s: d1 %s", out, d1.State)
		}
		if want == "superseded" {
			if d1.SupersededBy != "d2" || reply.Text != "Added d2 to the pane. 1 open." {
				t.Errorf("%s: d1 superseded by %q, reply %+v", out, d1.SupersededBy, reply)
			}
		} else if d1.SupersededBy != "" {
			t.Errorf("%s: d1 superseded by %q", out, d1.SupersededBy)
		}
	}
}

// The one it replaces was withdrawn while the check ran: the new one opens
// and nothing is superseded.
func TestASupersedeOfOneNoLongerStandingIsSkipped(t *testing.T) {
	r := newRig(t)
	old := r.addClarity("Config", "s")
	old.State = "withdrawn"
	r.write(old)
	d := r.addClarity("Where the config file lives", "s")
	d.Supersedes, d.Impact = "d1", "changes-outcome"
	r.write(d)
	r.runner.clarityOut = "OK"
	if reply := r.clarity("d2"); reply.Text != "Added d2 to the pane. 1 open." {
		t.Errorf("reply %+v", reply)
	}
	if d1 := r.read("d1"); d1.State != "withdrawn" || d1.SupersededBy != "" {
		t.Errorf("%+v", d1)
	}
	if d2 := r.read("d2"); d2.State != "open" {
		t.Errorf("%+v", d2)
	}
}

func TestResumeOpensClarityCheckAsNotChecked(t *testing.T) {
	r := newRig(t)
	d := r.addClarity("Above the step", "s")
	d.Impact = "changes-outcome"
	r.write(d)
	r.addClarity("Under the step", "s")
	r.runner.out = "easy-to-undo"
	r.c.Resume(r.root)
	r.c.Wait()
	if d := r.read("d1"); d.State != "open" || d.Clarity != "not-checked" || d.Checking {
		t.Errorf("d1 %+v", d)
	}
	if d := r.read("d2"); d.State != "sent" || d.Clarity != "not-checked" {
		t.Errorf("d2 %+v", d)
	}
	for _, p := range r.prompts() {
		if strings.HasPrefix(p, ClarityHead) {
			t.Errorf("a clarity check ran on resume")
		}
	}
	for _, n := range r.noted() {
		if strings.Contains(n, "d1") || strings.Contains(n, "clarity") {
			t.Errorf("note %q", n)
		}
	}
}

func TestCloseLeavesItInClarityCheck(t *testing.T) {
	r := newRig(t)
	r.addClarity("Where the config file lives", "s")
	r.runner.clarityOut = "OK"
	r.runner.clarityRelease = make(chan struct{})
	w := r.c.Clarity(r.st.Dir(), "d1")
	r.started(1)
	r.c.Close()
	r.c.Wait()
	if d := r.read("d1"); d.State != store.StateClarityCheck {
		t.Errorf("%+v", d)
	}
	if _, ok := w.Await(10*time.Millisecond, nil); ok {
		t.Error("the wait was settled")
	}
	if len(r.noted()) != 0 {
		t.Errorf("notes %q", r.noted())
	}
}

// Closed, or with the clarity check already running for it, Clarity hands
// back a wait already settled with the "being checked" text and leaves the
// decision in clarity-check.
func TestClarityThatCantStartSaysBeingChecked(t *testing.T) {
	r := newRig(t)
	r.addClarity("Where the config file lives", "s")
	r.runner.clarityOut = "OK"
	r.runner.clarityRelease = make(chan struct{})
	first := r.c.Clarity(r.st.Dir(), "d1")
	again := r.c.Clarity(r.st.Dir(), "d1")
	if again == nil {
		t.Fatal("nil wait")
	}
	if reply, ok := again.Await(time.Millisecond, nil); !ok || reply != (tools.Reply{Text: tools.ClarityWaitText("d1")}) {
		t.Errorf("running: %+v %v", reply, ok)
	}
	close(r.runner.clarityRelease)
	first.Await(5*time.Second, nil)
	r.c.Wait()

	r2 := newRig(t)
	r2.addClarity("Where the config file lives", "s")
	r2.c.Close()
	w := r2.c.Clarity(r2.st.Dir(), "d1")
	if w == nil {
		t.Fatal("nil wait")
	}
	if reply, ok := w.Await(time.Millisecond, nil); !ok || reply != (tools.Reply{Text: tools.ClarityWaitText("d1")}) {
		t.Errorf("closed: %+v %v", reply, ok)
	}
	r2.c.Wait()
	if d := r2.read("d1"); d.State != store.StateClarityCheck {
		t.Errorf("%+v", d)
	}
}

func TestTheClarityValues(t *testing.T) {
	if ClarityTimeout != 20*time.Second || RefusalWindow != 15*time.Minute {
		t.Errorf("%v %v", ClarityTimeout, RefusalWindow)
	}
}

// The one it replaces was answered or parked while the check ran: it keeps
// that state, and the new one opens without superseding it.
func TestASupersedeOfOneAnsweredOrParkedMeanwhileIsSkipped(t *testing.T) {
	for _, state := range []string{"ready", "parked"} {
		r := newRig(t)
		old := r.addClarity("Config", "s")
		old.State = "open"
		r.write(old)
		d := r.addClarity("Where the config file lives", "s")
		d.Supersedes, d.Impact = "d1", "changes-outcome"
		r.write(d)
		r.runner.clarityOut = "OK"
		r.runner.clarityRelease = make(chan struct{})
		w := r.c.Clarity(r.st.Dir(), "d2")
		r.started(1)
		d1 := r.read("d1")
		d1.State = state
		r.write(d1)
		close(r.runner.clarityRelease)
		reply, _ := w.Await(5*time.Second, nil)
		r.c.Wait()
		if d1 := r.read("d1"); d1.State != state || d1.SupersededBy != "" {
			t.Errorf("%s: d1 %+v", state, d1)
		}
		if d2 := r.read("d2"); d2.State != "open" {
			t.Errorf("%s: d2 %+v", state, d2)
		}
		if reply.Text != "Added d2 to the pane. 1 open." {
			t.Errorf("%s: reply %+v", state, reply)
		}
	}
}

// liveRunner runs the real claude on Haiku, as Claude does, but with HOME set
// to the real home so it finds the person's sign-in while the store lives under a
// temporary HOME. It keeps each raw answer and how long it took.
type liveRunner struct {
	home string
	mu   sync.Mutex
	runs []liveRun
}

type liveRun struct {
	prompt, out, err string
	took             time.Duration
}

func (l *liveRunner) Run(ctx context.Context, _ *spend.Permit, prompt string) (string, error) {
	start := time.Now()
	out, err := l.run(ctx, prompt)
	r := liveRun{prompt: prompt, out: out, took: time.Since(start)}
	if err != nil {
		r.err = err.Error()
	}
	l.mu.Lock()
	l.runs = append(l.runs, r)
	l.mu.Unlock()
	return out, err
}

func (l *liveRunner) run(ctx context.Context, prompt string) (string, error) {
	path, err := findClaude(l.home, exec.LookPath)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "decisions-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	var out, errOut bytes.Buffer
	cmd := commandFor(ctx, path, dir, prompt)
	var env []string
	for _, kv := range cmd.Env {
		if !strings.HasPrefix(kv, "HOME=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+l.home)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), nil
}

// TestLiveHaikuClarity runs the real clarity check on Haiku against seven
// decisions: a clear one, one with an abstract scenario, a reworded repeat
// of one the person answered 3 days ago, three clear but borderline choices
// (a terse scenario, a weaker second option, a ticket number in brackets)
// and a clear assumption, which has no options. It is evidence of what Haiku does, so it logs everything, and
// only asserts that each run settled, none is left in clarity-check, and no
// clear one is withdrawn. Skipped unless
// DECISIONS_LIVE_HAIKU=1, as it calls claude.
func TestLiveHaikuClarity(t *testing.T) {
	if os.Getenv("DECISIONS_LIVE_HAIKU") != "1" {
		t.Skip("set DECISIONS_LIVE_HAIKU=1 to run the clarity check on the real Haiku")
	}
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	st := store.Open(filepath.Join(tmp, ".claude", "decisions", "pantry-0123abcd"))
	runner := &liveRunner{home: realHome}
	var lock, notesMu sync.Mutex
	var notes []string
	c := &Checker{
		Runner: runner,
		Lock:   &lock,
		Steps:  threshold.NewSteps(filepath.Join(tmp, "data")),
		Note: func(tab, session, text string) error {
			notesMu.Lock()
			defer notesMu.Unlock()
			notes = append(notes, tab+" "+session+": "+text)
			return nil
		},
	}
	defer c.Close()

	configOptions := []store.Option{
		{ID: 1, Label: "Project root", Changes: "one file at the root", Pros: []string{"one place to look"}, Cons: []string{"packages share settings"}},
		{ID: 2, Label: "Per package", Changes: "a file in each package", Pros: []string{"each package sets its own"}, Cons: []string{"copies drift"}},
	}
	one := 1
	d1 := &store.Decision{
		Kind: "choice", Title: "Where the config file lives", Scenario: "It runs from packages/api and needs settings.",
		Impact: "changes-outcome", Options: configOptions,
		Recommendation: &store.Recommendation{Option: 1, Reason: "other tools read from the root"},
		Session:        "s0", Tab: "t0", Project: "pantry", ProjectID: "pantry", Section: "needs-you", State: "sent",
		Answer: &store.Answer{Option: &one, AnsweredAt: time.Now().Add(-3 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)},
	}
	if err := st.Add(d1); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, kind, title, scenario string
		options                     []store.Option
		rec                         *store.Recommendation
	}{
		{
			name:     "clear",
			title:    "Whether expired sign-ins redirect to the login page",
			scenario: "A user whose session expired clicks a link from Slack and lands on a blank page with no message",
			options: []store.Option{
				{ID: 1, Label: "Redirect to login", Changes: "an expired session sends the user to the login page, then back to the link", Pros: []string{"the user lands where they meant to"}, Cons: []string{"a redirect loop if login itself fails"}},
				{ID: 2, Label: "Show a message", Changes: "the page says the session expired, with a sign-in button", Pros: []string{"the user sees why"}, Cons: []string{"one more click"}},
			},
			rec: &store.Recommendation{Option: 1, Reason: "the user gets to the page they clicked without an extra step"},
		},
		{
			name:     "abstract",
			title:    "How webhook deliveries are retried",
			scenario: "Retries can be unreliable under load",
			options: []store.Option{
				{ID: 1, Label: "Three quick retries", Changes: "a failed delivery is retried after 1, 5 and 30 seconds", Pros: []string{"shops get events fast"}, Cons: []string{"a shop that is down for a minute misses events"}},
				{ID: 2, Label: "Back off over a day", Changes: "retries spread over 24 hours", Pros: []string{"survives longer outages"}, Cons: []string{"events can arrive hours late"}},
			},
			rec: &store.Recommendation{Option: 2, Reason: "shops have had outages of an hour or more"},
		},
		{
			name:     "repeat",
			title:    "Where the settings file should live",
			scenario: "The tool is started from inside packages/api and has to read its settings from a file somewhere.",
			options:  configOptions,
			rec:      &store.Recommendation{Option: 1, Reason: "other tools read from the root"},
		},
		{
			name:     "clear-terse",
			title:    "How many nightly backups to keep",
			scenario: "Disk filled at 3am Tuesday; backups stopped.",
			options: []store.Option{
				{ID: 1, Label: "Keep 7", Changes: "older backups are deleted after a week", Pros: []string{"disk stays under half full"}, Cons: []string{"nothing older than a week to restore"}},
				{ID: 2, Label: "Keep 30", Changes: "a bigger disk, backups kept a month", Pros: []string{"a month to notice a bad change"}, Cons: []string{"about 40 pounds a month more"}},
			},
			rec: &store.Recommendation{Option: 1, Reason: "nobody has restored anything older than two days"},
		},
		{
			name:     "clear-weak-second",
			title:    "Whether the invoice export runs overnight or on demand",
			scenario: "Finance clicks Export at month end and waits four minutes with the page frozen, then sometimes gets a timeout.",
			options: []store.Option{
				{ID: 1, Label: "Overnight", Changes: "the export is built at 2am and waiting in the morning", Pros: []string{"no waiting"}, Cons: []string{"misses invoices raised that day"}},
				{ID: 2, Label: "On demand, in the background", Changes: "clicking Export starts a job and emails a link when it's ready", Pros: []string{"always up to date"}, Cons: []string{"still a few minutes' wait", "an email step finance hasn't asked for"}},
			},
			rec: &store.Recommendation{Option: 1, Reason: "finance only exports at month end, the morning after close"},
		},
		{
			name:     "clear-bracket-number",
			title:    "Whether search matches partial words (AB-212)",
			scenario: "Someone types 'brea' in class search and gets nothing, though 'Bread for beginners' exists.",
			options: []store.Option{
				{ID: 1, Label: "Match word starts", Changes: "'brea' finds 'Breads'", Pros: []string{"finds what people half-type"}, Cons: []string{"more results to scroll"}},
				{ID: 2, Label: "Whole words only", Changes: "search stays as it is", Pros: []string{"short, exact results"}, Cons: []string{"half-typed words find nothing"}},
			},
			rec: &store.Recommendation{Option: 1, Reason: "most searches are half-typed"},
		},
		{
			name:     "clear-assumption",
			kind:     "assumption",
			title:    "A returned order counts once in the sales report",
			scenario: "An order that is returned and sent again appears twice in this month's sales report, so the shop shows 110% of what it sold.",
		},
	}
	for i, tc := range cases {
		session := fmt.Sprintf("s%d", i+1)
		kind := tc.kind
		if kind == "" {
			kind = "choice"
		}
		d := &store.Decision{
			Kind: kind, Title: tc.title, Scenario: tc.scenario, Impact: "changes-outcome",
			Options: tc.options, Recommendation: tc.rec,
			Session: session, Tab: "t" + session[1:], Project: "pantry", ProjectID: "pantry", Section: "needs-you", State: store.StateClarityCheck,
		}
		lock.Lock()
		err := st.Add(d)
		lock.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		before := len(runner.runs)
		start := time.Now()
		w := c.Clarity(st.Dir(), d.ID)
		// serve waits 8 seconds for the reply before it answers the call
		// and the result goes out as a note instead.
		reply, inTime := w.Await(8*time.Second, nil)
		c.Wait()
		took := time.Since(start)

		got, err := st.Read(d.ID)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("==== %s: %s (%s) ====", tc.name, d.ID, tc.title)
		runner.mu.Lock()
		runs := append([]liveRun(nil), runner.runs[before:]...)
		runner.mu.Unlock()
		for _, r := range runs {
			t.Logf("prompt:\n%s", r.prompt)
			t.Logf("haiku's raw answer (%s): %q err=%q", r.took.Round(time.Millisecond), r.out, r.err)
		}
		t.Logf("state=%q clarity=%q clarityReason=%q withdrawnReason=%q", got.State, got.Clarity, got.ClarityReason, got.WithdrawnReason)
		if inTime {
			t.Logf("reply within 8s (isError=%v): %s", reply.IsError, reply.Text)
		} else {
			t.Logf("no reply within 8s; the call would have answered %q", tools.ClarityWaitText(d.ID))
		}
		notesMu.Lock()
		t.Logf("notes so far: %q", notes)
		notesMu.Unlock()
		t.Logf("took %s", took.Round(time.Millisecond))

		if len(runs) == 0 {
			t.Errorf("%s: claude never ran", tc.name)
		}
		if got.State == store.StateClarityCheck {
			t.Errorf("%s: left in clarity-check", tc.name)
		}
		if strings.HasPrefix(tc.name, "clear") && got.State == "withdrawn" {
			t.Errorf("%s: withdrawn (%s)", tc.name, got.WithdrawnReason)
		}
	}
}

// Another session's decision can't be superseded, so the refusal names
// followsUp instead.
func TestARepeatOfAnotherSessionsOpenOneSaysFollowsUp(t *testing.T) {
	r := newRig(t)
	first := r.addClarity("Which config layout", "s")
	first.State, first.Session = "open", "s2"
	r.write(first)
	r.addClarity("Config layout again", "s")
	r.runner.clarityOut = "REPEAT d1"
	want := `decisions_add refused by the clarity check: this repeats d1 "Which config layout", which is still open in another session. Wait for the person's answer to that. If this moves on from it, add it again with followsUp: d1 and say what changed in the scenario.`
	if reply := r.clarity("d2"); reply != (tools.Reply{Text: want, IsError: true}) {
		t.Errorf("reply %+v\nwant %q", reply, want)
	}
}

// Added again naming the earlier one, as the refusal says to, it isn't put to
// the model as something to repeat.
func TestADecisionNamedInFollowsUpOrSupersedesIsNotInThePromptsLists(t *testing.T) {
	for _, name := range []func(*store.Decision){
		func(d *store.Decision) { d.FollowsUp = "Moves on from d1 and d2" },
		func(d *store.Decision) { d.FollowsUp, d.Supersedes = "d2", "d1" },
	} {
		r := newRig(t)
		open := r.addClarity("Which config layout", "s")
		open.State = "open"
		r.write(open)
		one := 1
		answered := r.addClarity("Which config format", "s")
		answered.State = "sent"
		answered.Answer = &store.Answer{Option: &one, AnsweredAt: time.Now().UTC().Format(time.RFC3339Nano)}
		r.write(answered)
		d := r.addClarity("Config layout again", "s")
		name(d)
		r.write(d)
		r.runner.clarityOut = "OK"
		r.clarity("d3")
		if p := r.prompts(); len(p) == 0 || strings.Contains(p[0], "d1: Which") || strings.Contains(p[0], "d2: Which") {
			t.Errorf("prompt %q", p)
		}
	}
}

// Failed or found higher, no impact counts as checked, so an outcome can't settle
// it as Claude's call (tools.impactPassed).
func TestACheckThatDidNotPassSaysSo(t *testing.T) {
	for _, out := range []string{"I'm not sure", "changes-outcome"} {
		r := newRig(t)
		r.add("easy-to-undo")
		r.runner.out = out
		r.c.Check(r.st.Dir(), "d1")
		r.c.Wait()
		if d := r.read("d1"); d.State != "open" || d.Checking || d.ImpactChecked != "" {
			t.Errorf("%s: %+v", out, d)
		}
	}
}
