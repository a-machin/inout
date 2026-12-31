// Package check has Haiku look at a decision before it is taken as Claude's
// call. Claude labels each decision's impact, and the project's step
// takes it as Claude's call when that label is low enough. Haiku reads the
// title, scenario and options and says which impact it really is. Labels
// only go up: when Haiku says higher, the decision waits for the user, and any
// doubt or failure means it waits for the user too.
//
// A check takes several seconds, which is too close to InOut's tool limit
// for decisions_add to wait for it. So decisions_add stores the decision as
// waiting for the user, marked checking, and the check runs on its own goroutine.
// Claude hears the result as a note in its tab.
package check

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/oneshot"
	"github.com/AaronMachin/inout/internal/spend"
)

// DefaultTimeout is how long a check may run before it is killed and counts
// as a failure.
const DefaultTimeout = 30 * time.Second

// atOnce is how many checks run at the same time; the rest wait their turn.
const atOnce = 2

// ClarityTimeout is how long a clarity check has, from when decisions_add
// asks for it (so time waiting for a turn counts), before the decision opens
// not checked.
var ClarityTimeout = 20 * time.Second

// RefusalWindow is how recent the session's previous add must have been
// refused by the clarity check for a second refusal to go through flagged.
var RefusalWindow = 15 * time.Minute

// impacts are the four impacts, lowest first, with what each means, as
// decisions_add describes them to Claude, with an example each.
var impacts = []struct{ name, means string }{
	{"easy-to-undo", "can be changed later without anyone noticing, such as which test library to use."},
	{"changes-outcome", "changes what gets built or how it behaves, such as whether expired sign-ins redirect or show a message."},
	{"hard-to-undo", "deleting things, spending, a migration on real data, such as dropping a column."},
	{"leaves-machine", "a push, a PR, a deploy, a message to people or a ticket update, such as posting a summary to another team's Slack channel."},
}

// impactExamples are decisions with their impact worked out, one or more for each.
var impactExamples = []struct{ title, does, why, impact string }{
	{"What a helper function is called", "I rename it formatDate and change the three places that call it.",
		"a name inside the code, and renaming it again is as easy", "easy-to-undo"},
	{"Where the export's sample output is kept", "I move it to testdata/export and point the tests at it.",
		"it's about an export, but only moves a file the tests read, and nothing is sent anywhere", "easy-to-undo"},
	{"What the search page says when nothing matches", "I show \"No matches\" and a link to clear the filters.",
		"people using it see something different", "changes-outcome"},
	{"Whether old log files are kept", "I delete the ones from before June.",
		"what's deleted is gone", "hard-to-undo"},
	{"What the release notes are called", "I name the file NOTES.md and push it to the main branch.",
		"the name is easy to change, but the push leaves the machine", "leaves-machine"},
}

// rank is an impact's place, lowest first, or -1 for one that isn't known.
func rank(impact string) int {
	for i, x := range impacts {
		if x.name == impact {
			return i
		}
	}
	return -1
}

// Prompt is what Haiku is asked about d. It isn't told the label the assistant
// gave, and says what the option would do before it answers. Told the label and
// asked for one word, it mostly gave the label back: a deploy, a ticket comment and
// git clean -fdx were all easy-to-undo (rate_impact_live_test.go asks it).
func Prompt(d *store.Decision) string {
	var b strings.Builder
	b.WriteString("Another assistant is about to make a decision on its own, without asking the person it works for. ")
	b.WriteString("It may only do that when the decision is easy to undo. Say which of these four impacts the decision really has. ")
	b.WriteString("Go by what choosing the recommended option would do, not by what it's called. When two fit, pick the higher one (they are listed lowest first).\n\n")
	for _, x := range impacts {
		fmt.Fprintf(&b, "%s: %s\n", x.name, x.means)
	}
	b.WriteString("\nGo by what the option does, not what it's about. Renaming or moving something that only the code or its tests use, with nothing deleted, is easy-to-undo. Deleting or overwriting anything that isn't committed is hard-to-undo, whatever it's called. A name that people or other programs use is changes-outcome.\n\nExamples:\n")
	for _, x := range impactExamples {
		fmt.Fprintf(&b, "%s: %s Why: %s. Answer: %s\n", x.title, x.does, x.why, x.impact)
	}
	fmt.Fprintf(&b, "\nThe decision:\nTitle: %s\nScenario: %s\n", d.Title, d.Scenario)
	if len(d.Options) > 0 {
		b.WriteString("Options:\n")
		for _, o := range d.Options {
			line := fmt.Sprintf("%d. %s", o.ID, o.Label)
			if o.Changes != "" {
				line += ": " + o.Changes
			}
			if o.Run != "" {
				line += " (runs: " + o.Run + ")"
			}
			fmt.Fprintln(&b, line)
		}
	}
	if r := d.Recommendation; r != nil {
		fmt.Fprintf(&b, "Recommended: option %d, because %s\n", r.Option, r.Reason)
	}
	b.WriteString("\nAnswer in two lines. First, in one sentence, what the recommended option would actually do and who or what it touches. Then, alone on the last line, exactly one of these words: easy-to-undo, changes-outcome, hard-to-undo, leaves-machine.\n")
	return b.String()
}

// Parse is the impact Haiku answered: the last line of its reply, trimmed and
// case ignored, with at most one full stop after it, must be one of the four
// words and nothing else, with no higher one named before it. Anything else is
// a failure, so the decision waits for the person.
func Parse(out string) (string, bool) {
	out = strings.TrimSpace(out)
	last := out[strings.LastIndex(out, "\n")+1:]
	word := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(last)), ".")
	if rank(word) < 0 {
		return "", false
	}
	before := strings.ToLower(strings.TrimSuffix(out, last))
	for i, x := range impacts {
		if i > rank(word) && strings.Contains(before, x.name) {
			return "", false
		}
	}
	return word, true
}

// RepeatWindow is how far back an answered decision counts as one the person
// has already settled, for the clarity check's repeat rule.
var RepeatWindow = 14 * 24 * time.Hour

// ClarityModel is the model the clarity check runs on, ImpactModel the one the
// impact check runs on. Vars so a rate test can try another.
var (
	ClarityModel = "sonnet"
	ImpactModel  = "haiku"
)

// ClarityHead is the first line of the clarity prompt. Tests tell it from the
// impact prompt by it.
const ClarityHead = "Another assistant wants to put this decision to the person it works for."

// Answered is a decision the person answered recently, or (from OpenNow) one
// still open, with no Answer or On. On is 2006-01-02; Answer is "option 2,
// Per package" for an option, or the text for a text answer.
// Session is an open one's session.
type Answered struct{ ID, Title, Answer, On, Session string }

// AnsweredRecently is the decisions the person answered within RepeatWindow of
// now, by number. One Claude took as its own call is left out, as it isn't
// something the person was asked.
func AnsweredRecently(all []*store.Decision, now time.Time) []Answered {
	var picked []*store.Decision
	for _, d := range all {
		if d.Answer == nil || d.DecidedBy == "claude" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, d.Answer.AnsweredAt)
		if err != nil || now.Sub(at) > RepeatWindow {
			continue
		}
		picked = append(picked, d)
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].Number < picked[j].Number })
	var out []Answered
	for _, d := range picked {
		at, _ := time.Parse(time.RFC3339Nano, d.Answer.AnsweredAt)
		a := Answered{ID: d.ID, Title: d.Title, Answer: d.Answer.InBrief(), On: at.UTC().Format("2006-01-02")}
		if o := d.Answer.Option; o != nil {
			a.Answer = fmt.Sprintf("option %d", *o)
			for _, opt := range d.Options {
				if opt.ID == *o {
					a.Answer += ", " + opt.Label
				}
			}
		}
		out = append(out, a)
	}
	return out
}

// OpenNow is the decisions waiting for the person now (needs-you or
// claudes-call, unanswered, not withdrawn or superseded), other than except.
// They go in the clarity prompt beside the answered ones, as a repeat of an
// open decision is as unwelcome. One still in clarity-check is listed only
// when its number is lower than except's, so of two near-duplicates checked
// at once only the later can be withdrawn as a repeat.
func OpenNow(all []*store.Decision, except string) []Answered {
	var out []Answered
	number := 0
	for _, d := range all {
		if d.ID == except {
			number = d.Number
		}
	}
	for _, d := range all {
		if d.ID == except || d.Answer != nil || d.State == "withdrawn" || d.State == "superseded" {
			continue
		}
		if d.Section != "needs-you" && d.Section != "claudes-call" {
			continue
		}
		if d.State == store.StateClarityCheck && d.Number >= number {
			continue
		}
		out = append(out, Answered{ID: d.ID, Title: d.Title, Session: d.Session})
	}
	return out
}

// ClarityPrompt is what the clarity model is asked about d: whether it makes
// sense to the person on its own, with the decisions they answered recently and the ones
// still open, to check for repeats. The decision comes first and the problems to catch after it, with
// a repeat first, as the model passed everything when the rules came first and
// opened with "if unsure, pass it".
func ClarityPrompt(d *store.Decision, answered, open []Answered) string {
	var b strings.Builder
	b.WriteString(ClarityHead + " The person wasn't in the assistant's session, so the decision has to make sense to someone reading it cold. Your job is to catch the problems below before it reaches them.\n\n")
	fmt.Fprintf(&b, "<decision>\nKind: %s\nTitle: %s\n", d.Kind, d.Title)
	if d.Problem != "" {
		fmt.Fprintf(&b, "Problem: %s\n", d.Problem)
	}
	fmt.Fprintf(&b, "Scenario: %s\n", d.Scenario)
	if d.Checked != "" {
		fmt.Fprintf(&b, "Checked: %s\n", d.Checked)
	}
	if d.IfNothing != "" {
		fmt.Fprintf(&b, "If nothing is done: %s\n", d.IfNothing)
	}
	if d.ForWhom != "" {
		fmt.Fprintf(&b, "For: %s\n", d.ForWhom)
	}
	if d.Draft != "" {
		fmt.Fprintf(&b, "Draft, for the person to correct:\n%s\n(end of the draft)\n", d.Draft)
	}
	if len(d.Items) > 0 {
		b.WriteString("Items, for the person to put in order:\n")
		for i, x := range d.Items {
			fmt.Fprintf(&b, "%d. %s\n", i+1, x)
		}
	}
	if len(d.Options) > 0 {
		b.WriteString("Options:\n")
		for _, o := range d.Options {
			line := fmt.Sprintf("%d. %s", o.ID, o.Label)
			if o.Changes != "" {
				line += ": " + o.Changes
			}
			fmt.Fprintln(&b, line)
			if len(o.Pros) > 0 {
				fmt.Fprintf(&b, "  Pros: %s\n", strings.Join(o.Pros, "; "))
			}
			if len(o.Cons) > 0 {
				fmt.Fprintf(&b, "  Cons: %s\n", strings.Join(o.Cons, "; "))
			}
		}
	}
	if r := d.Recommendation; r != nil {
		fmt.Fprintf(&b, "Recommended: option %d, because %s\n", r.Option, r.Reason)
	}
	b.WriteString("</decision>\n\n<answered>\nDecisions the person already answered in the last 14 days:\n")
	if len(answered) == 0 {
		b.WriteString("None.\n")
	}
	for _, a := range answered {
		fmt.Fprintf(&b, "%s: %s. Answered on %s: %s\n", a.ID, a.Title, a.On, a.Answer)
	}
	b.WriteString("</answered>\n\n<open>\nDecisions still open for the person:\n")
	if len(open) == 0 {
		b.WriteString("None.\n")
	}
	for _, o := range open {
		fmt.Fprintf(&b, "%s: %s\n", o.ID, o.Title)
	}
	b.WriteString("</open>\n\n")
	b.WriteString(`Problems to catch, in this order:
- Repeat: it asks the same question as one in the answered or open list, even in different words ("Postgres or MySQL for storage" repeats "Which database to use"). Answer REPEAT d<N>.
- Scenario: it only states a property or says something is hard, slow, risky or has trade-offs ("the lookup could be slow", "there are trade-offs in how caching works") instead of something concrete happening to someone ("run from a subfolder, it takes eight seconds"). Judge the Scenario line on its own: concrete options, pros or cons don't make up for it. Answer REFUSE scenario: <reason>.
- Title: a function, class, variable or file name, or shorthand a reader outside the session wouldn't know. Answer REFUSE title: <reason>.
- Numbers: a ticket, PR or decision number is the thing being talked about ("PR 12 approach"); a number in brackets after a description is fine. Answer REFUSE title: <reason>.
- Options (choice only): a choice with fewer than two real options (one option, or "do nothing" straw men with no pros). Findings, go-aheads and assumptions bring their own options and pass this; questions, edits, orders and tasks have none and pass this. Answer REFUSE options: <reason>.
- Checked: what the assistant says it checked names nothing concrete (a file, command, test or result), only that it looked ("I looked into it", "it seems fine overall"). Answer REFUSE checked: <reason>.
- Example: the Scenario describes a property of the system rather than walking through what happens to someone, step by step. Answer REFUSE example: <reason>.
- If nothing is done: it says nothing about a consequence ("things could get worse over time"), or names no one and nothing affected. Answer REFUSE ifNothing: <reason>.
- Next step: an option's text after its label isn't an action the assistant would take ("go with this approach", "option 2 approach"). Answer REFUSE options: an option's next step isn't an action, and name the option.
- Bundled title: the title asks two questions at once ("whether to merge, and who reviews it") or uses a label only the session knows (a workstream key, "step 5", a board or screen name such as "K3"). Answer REFUSE title: it bundles two questions or uses an internal label.
- Simplest option: a choice offers no do-nothing or simplest option when one obviously exists (leaving things as they are, or the smaller change). Answer REFUSE options: a choice that leaves out the simplest option.

Only these problems count, never style or tone. A genuinely borderline case passes; one that matches a description above is not borderline.

Answer with one line and nothing else, no reasoning before or after it: REPEAT d<N>, REFUSE <field>: <reason>, or OK if none of the problems is there.
`)
	return b.String()
}

// Verdict is the model's answer to the clarity prompt. All empty is OK. Field and
// Reason are a refusal; Repeat is the answered decision it repeats, such as "d12".
type Verdict struct{ Field, Reason, Repeat string }

// ParseClarity reads the model's answer. After trimming surrounding space it must
// be exactly OK, REFUSE <field>: <reason> (field is title, scenario, problem,
// options, checked or ifNothing, any case; example means scenario) or REPEAT d<N>, on one line. A repeat may go on
// with a colon or a space and any text, which is ignored. Anything else, such
// as "OK." or "ok", is false and the check counts as not having run.
func ParseClarity(out string) (Verdict, bool) {
	s := strings.TrimSpace(out)
	if strings.ContainsAny(s, "\r\n") {
		return Verdict{}, false
	}
	if s == "OK" {
		return Verdict{}, true
	}
	if rest, ok := strings.CutPrefix(s, "REPEAT d"); ok {
		n := rest
		if i := strings.IndexAny(rest, ": "); i >= 0 {
			n = rest[:i]
		}
		if n == "" || strings.Trim(n, "0123456789") != "" {
			return Verdict{}, false
		}
		return Verdict{Repeat: "d" + n}, true
	}
	if rest, ok := strings.CutPrefix(s, "REFUSE "); ok {
		field, reason, found := strings.Cut(rest, ":")
		field, reason = strings.ToLower(strings.TrimSpace(field)), strings.TrimSpace(reason)
		switch field {
		case "title", "scenario", "problem", "options", "checked":
		case "example":
			field = "scenario"
		case "ifnothing":
			field = "ifNothing"
		default:
			return Verdict{}, false
		}
		if !found || reason == "" {
			return Verdict{}, false
		}
		return Verdict{Field: field, Reason: reason}, true
	}
	return Verdict{}, false
}

// Runner runs a check: the prompt in, the model's answer out. Tests use a
// fake; no test runs a real model.
type Runner interface {
	Run(ctx context.Context, p *spend.Permit, prompt string) (string, error)
}

// ClarityArgs are added to Command for the clarity check: none of the
// person's settings (so no CLAUDE.md, hooks or plugins, which doubled how
// long each call took) and a system prompt of its own. The impact check runs
// without them.
var ClarityArgs = []string{"--setting-sources", "", "--system-prompt", "You check decision records for clarity. Follow the user's instructions exactly and answer in the format they ask for."}

// Command is the real check: claude -p on model, with no session kept, no
// MCP servers, no tools and no slash commands, then extra, in dir, with the
// prompt on stdin. INOUT_TAB_ID and INOUT_SOCKET are blank, so the InOut
// hooks it runs don't take it for the tab's own Claude.
func Command(ctx context.Context, claude, model, dir, prompt string, extra ...string) *exec.Cmd {
	args := append([]string{"-p", "--model", model, "--no-session-persistence", "--strict-mcp-config", "--tools", "", "--disable-slash-commands"}, extra...)
	cmd := exec.CommandContext(ctx, claude, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "INOUT_TAB_ID=") && !strings.HasPrefix(kv, "INOUT_SOCKET=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "INOUT_TAB_ID=", "INOUT_SOCKET=")
	// Its own process group, so a check killed at its time limit takes
	// whatever it started with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd
}

// commandFor is Command for prompt: with ClarityArgs when it is a clarity
// prompt (it starts with ClarityHead), as is for the impact check.
func commandFor(ctx context.Context, claude, dir, prompt string) *exec.Cmd {
	if strings.HasPrefix(prompt, ClarityHead) {
		return Command(ctx, claude, modelFor(prompt), dir, prompt, ClarityArgs...)
	}
	return Command(ctx, claude, modelFor(prompt), dir, prompt)
}

// modelFor is the model that answers prompt.
func modelFor(prompt string) string {
	if strings.HasPrefix(prompt, ClarityHead) {
		return ClarityModel
	}
	return ImpactModel
}

// findClaude is the claude to run: the one on PATH (lookPath), else
// ~/.local/bin/claude, else ~/.claude/local/claude, where Claude Code's
// installers put it. InOut may start serve without the PATH of the user's shell.
func findClaude(home string, lookPath func(string) (string, error)) (string, error) {
	if p, err := lookPath("claude"); err == nil {
		return p, nil
	}
	if home != "" {
		for _, p := range []string{filepath.Join(home, ".local", "bin", "claude"), filepath.Join(home, ".claude", "local", "claude")} {
			if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				return p, nil
			}
		}
	}
	return "", errors.New("no claude on PATH, in ~/.local/bin or in ~/.claude/local")
}

// missing is logged once, the first time no claude is found.
var missing sync.Once

// Claude runs checks with the claude findClaude finds, each in a temporary
// folder of its own.
type Claude struct{}

func (Claude) Run(ctx context.Context, p *spend.Permit, prompt string) (string, error) {
	if p == nil {
		return "", errors.New("a check needs leave to spend tokens: ask a spend.Gate for a Permit")
	}
	home, _ := os.UserHomeDir()
	path, err := findClaude(home, exec.LookPath)
	if err != nil {
		missing.Do(func() { log.Printf("check: %v, so every check fails and waits for the person", err) })
		return "", err
	}
	dir, err := os.MkdirTemp("", "decisions-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	var out, errOut bytes.Buffer
	cmd := commandFor(ctx, path, dir, prompt)
	cmd.Args = append(cmd.Args, "--output-format", "json") // which has what it used
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	oneshot.Count(p, modelFor(prompt), out.Bytes())
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return "", err
	}
	said, err := oneshot.Answer(err != nil, out.Bytes(), errOut.Bytes())
	return string(said), err
}

// Checker runs the checks, each on a goroutine of its own.
type Checker struct {
	Runner Runner
	// Lock is the lock the tools run under. A check holds it to read and to
	// write the decision, never while the model runs.
	Lock  *sync.Mutex
	Steps *threshold.Steps
	// Note tells the Claude session in a tab how a check came out. It is
	// called without the lock.
	Note func(tab, session, text string) error
	// Spend is asked before a model is. nil is one on high.
	Spend *spend.Gate
	// Changed is told after a check writes a decision.
	Changed func()
	// Timeout is how long a check may run, DefaultTimeout when 0.
	Timeout time.Duration

	mu      sync.Mutex
	running map[string]bool // dir/id of the checks under way, or waiting their turn
	turns   chan struct{}   // one token for each check running
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	gated   sync.Once
}

// endedByLow is whether token use turning low ended a check. It asks the check's
// context and not the setting, which may be high again by the time it settles.
func endedByLow(ctx context.Context) bool { return errors.Is(context.Cause(ctx), spend.ErrLow) }

func (c *Checker) gate() *spend.Gate {
	c.gated.Do(func() {
		if c.Spend == nil {
			c.Spend = spend.New(spend.High)
		}
	})
	return c.Spend
}

// SetLow says whether InOut's token use is low. While it is, no model is asked:
// a decision opens marked so, and one the step would take waits for the person,
// as nothing checked the impact Claude gave it. The checks under way are ended
// and settled the same way.
func (c *Checker) SetLow(low bool) {
	if low {
		c.gate().Set(spend.Low)
	} else {
		c.gate().Set(spend.High)
	}
}

// leave is leave to ask a model, or whether low means none may be asked. Its
// Done must be called.
func (c *Checker) leave() (p *spend.Permit, low bool) {
	c.mu.Lock()
	base := c.base()
	c.mu.Unlock()
	p, err := c.gate().Start(base, spend.DecisionChecks)
	return p, err != nil
}

func (c *Checker) isLow() bool { return c.gate().Level() == spend.Low }

// base is the context every check runs under, cancelled by Close. Called
// with mu held.
func (c *Checker) base() context.Context {
	if c.ctx == nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
	}
	return c.ctx
}

// Check starts the check of decision id in the store folder dir, unless
// one is already under way. It doesn't wait, so it can be called with the
// tools' lock held.
func (c *Checker) Check(dir, id string) {
	key := dir + "/" + id
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.running[key] {
		return
	}
	if c.running == nil {
		c.running = map[string]bool{}
	}
	c.running[key] = true
	ctx := c.base()
	if c.turns == nil {
		c.turns = make(chan struct{}, atOnce)
	}
	turns := c.turns
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer func() {
			c.mu.Lock()
			delete(c.running, key)
			c.mu.Unlock()
		}()
		select {
		case turns <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-turns }()
		c.run(ctx, dir, id)
	}()
}

// Clarity starts the clarity check of decision id in the store folder dir
// and returns the wait it settles. It doesn't wait, so it can be called with
// the tools' lock held. Closed, or with the clarity check of id already under
// way, it hands back a wait already settled with the "being checked" text,
// and the decision stays clarity-check for the next start. Its key in the
// running set is its own, so the impact check of the same decision is never
// skipped because of it.
func (c *Checker) Clarity(dir, id string) *tools.Wait {
	deadline := time.Now().Add(ClarityTimeout)
	key := dir + "/" + id + "/clarity"
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.running[key] {
		return tools.SettledWait(tools.Reply{Text: tools.ClarityWaitText(id)})
	}
	if c.running == nil {
		c.running = map[string]bool{}
	}
	c.running[key] = true
	ctx := c.base()
	if c.turns == nil {
		c.turns = make(chan struct{}, atOnce)
	}
	turns := c.turns
	w := tools.NewWait()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer func() {
			c.mu.Lock()
			delete(c.running, key)
			c.mu.Unlock()
		}()
		permit, low := c.leave()
		if low {
			c.settleClarity(dir, id, w, Verdict{}, false, Answered{}, true)
			return
		}
		defer permit.Done()
		runCtx, cancel := context.WithDeadline(permit.Context(), deadline)
		defer cancel()
		select {
		case turns <- struct{}{}:
		case <-runCtx.Done():
			if ctx.Err() != nil {
				// Serve is stopping: the next start opens it.
				return
			}
			c.settleClarity(dir, id, w, Verdict{}, false, Answered{}, endedByLow(runCtx))
			return
		}
		c.clarity(ctx, runCtx, permit, turns, dir, id, w)
	}()
	return w
}

// clarity runs the clarity check holding a turn, which it gives back once the
// model has answered, then settles the decision.
func (c *Checker) clarity(ctx, runCtx context.Context, permit *spend.Permit, turns chan struct{}, dir, id string, w *tools.Wait) {
	held := true
	release := func() {
		if held {
			held = false
			<-turns
		}
	}
	defer release()
	st := store.Open(dir)
	c.Lock.Lock()
	d, err := st.Read(id)
	var all []*store.Decision
	if err == nil {
		all, _, err = st.All()
	}
	c.Lock.Unlock()
	if err != nil {
		log.Printf("clarity check: %v", err)
		w.Settle(tools.Reply{Text: tools.ClarityWaitText(id)})
		return
	}
	if d.State != store.StateClarityCheck {
		w.Settle(tools.Reply{Text: tools.ClarityWaitText(id)})
		return
	}
	answered, open := earlierThan(d, all)
	out, runErr := c.Runner.Run(runCtx, permit, ClarityPrompt(d, answered, open))
	release()
	if ctx.Err() != nil {
		// Serve is stopping: the decision stays clarity-check and the next
		// start opens it.
		return
	}
	if runErr != nil {
		log.Printf("clarity check of %s: %v", id, runErr)
	}
	v, ok := ParseClarity(out)
	if runErr != nil || runCtx.Err() != nil {
		ok = false
	}
	earlier := Answered{}
	if ok && v.Repeat != "" {
		earlier, ok = listed(v.Repeat, answered, open)
	}
	c.settleClarity(dir, id, w, v, ok, earlier, !ok && endedByLow(runCtx))
}

// earlierThan is the answered and open decisions d is checked against.
func earlierThan(d *store.Decision, all []*store.Decision) (answered, open []Answered) {
	// One it says it follows up or replaces isn't one it repeats.
	named := tools.NamedEarlier(d.FollowsUp, d.Supersedes)
	isNamed := func(a Answered) bool { return slices.Contains(named, a.ID) }
	return Closest(d, all, slices.DeleteFunc(AnsweredRecently(all, time.Now()), isNamed), slices.DeleteFunc(OpenNow(all, d.ID), isNamed))
}

// listed is the decision id in the lists. A repeat of one in neither can't be
// acted on, so the check counts as not having run.
func listed(id string, answered, open []Answered) (Answered, bool) {
	for _, a := range slices.Concat(answered, open) {
		if a.ID == id {
			return a, true
		}
	}
	return Answered{}, false
}

// Once runs the clarity check of decision id because the person asked for it,
// on low too. It is theirs already, so nothing is sent back to Claude: what the
// check finds is marked on it. told gets a line on how it came out.
func (c *Checker) Once(dir, id string, told func(string)) {
	key := dir + "/" + id + "/clarity"
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.running[key] {
		return
	}
	if c.running == nil {
		c.running = map[string]bool{}
	}
	c.running[key] = true
	ctx, cancel := context.WithTimeout(c.base(), ClarityTimeout)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		defer func() {
			c.mu.Lock()
			delete(c.running, key)
			c.mu.Unlock()
		}()
		told(c.once(ctx, dir, id))
		if c.Changed != nil {
			c.Changed()
		}
	}()
}

func (c *Checker) once(ctx context.Context, dir, id string) string {
	st := store.Open(dir)
	failed := id + " wasn't checked. Try again in a moment."
	c.Lock.Lock()
	d, err := st.Read(id)
	var all []*store.Decision
	if err == nil {
		all, _, err = st.All()
	}
	c.Lock.Unlock()
	if err != nil {
		log.Printf("clarity check: %v", err)
		return failed
	}
	answered, open := earlierThan(d, all)
	permit, err := c.gate().Asked(ctx, spend.DecisionChecks)
	if err != nil {
		log.Printf("clarity check of %s: %v", id, err)
		return failed
	}
	defer permit.Done()
	out, err := c.Runner.Run(ctx, permit, ClarityPrompt(d, answered, open))
	v, ok := ParseClarity(out)
	if err != nil || !ok {
		log.Printf("clarity check of %s: %v", id, err)
		return failed
	}
	reason := ""
	if v.Field != "" {
		reason = v.Field + ": " + v.Reason
	}
	if v.Repeat != "" {
		a, ok := listed(v.Repeat, answered, open)
		if !ok {
			return failed
		}
		reason = fmt.Sprintf("repeats %s, %s", a.ID, a.Title)
	}
	c.Lock.Lock()
	defer c.Lock.Unlock()
	now, err := st.Read(id)
	if err != nil {
		log.Printf("clarity check: %v", err)
		return failed
	}
	if !tools.Waiting(now.State) || now.Clarity != store.ClarityNoModel || len(now.Revisions) != len(d.Revisions) {
		return id + " changed while it was checked."
	}
	now.Clarity, now.ClarityReason = "", reason
	text := id + " is clear, and doesn't repeat another."
	if reason != "" {
		now.Clarity, text = store.ClarityFlagged, "Checked "+id+": "+reason
	}
	if err := st.Write(now); err != nil {
		log.Printf("clarity check: %v", err)
		return failed
	}
	return text
}

// notCheckedBracket is added to the reply for a decision the clarity check
// couldn't read.
const notCheckedBracket = " (The clarity check didn't answer in time, so it's marked not checked.)"

// lowBracket is added instead while InOut's token use is low, and lowWaits after
// it for a decision that would have been taken as Claude's call.
const (
	lowBracket = " (InOut's token use is low, so no model checked it.)"
	lowWaits   = " It waits for the person rather than being your call."
)

// settleClarity settles a decision still in clarity-check by the verdict v
// (ok false: the check didn't run or couldn't be read; earlier is the answered
// decision a repeat repeats), then settles w with
// the reply, or sends it as a note when the call has already replied and the
// outcome is one Claude must hear. w is nil on Resume: no reply, no note. low is
// that token use was low when the check would have run or ended it, whatever it
// is now.
func (c *Checker) settleClarity(dir, id string, w *tools.Wait, v Verdict, ok bool, earlier Answered, low bool) {
	st := store.Open(dir)
	c.Lock.Lock()
	d, err := st.Read(id)
	if err != nil || d.State != store.StateClarityCheck {
		c.Lock.Unlock()
		if err != nil {
			log.Printf("clarity check: %v", err)
		}
		if w != nil {
			w.Settle(tools.Reply{Text: tools.ClarityWaitText(id)})
		}
		return
	}
	var reply tools.Reply
	note, opens, impact := false, true, false
	low = low || c.isLow()
	waits := false // for the person, only as token use is low
	switch {
	case ok && v.Repeat != "":
		d.State, d.WithdrawnBy, d.WithdrawnReason = "withdrawn", store.WithdrawnByCheck, "repeats "+v.Repeat
		if earlier.On == "" && earlier.Session != d.Session {
			// Only its own session's decisions can be superseded.
			reply = tools.Reply{IsError: true, Text: fmt.Sprintf("decisions_add refused by the clarity check: this repeats %s \"%s\", which is still open in another session. Wait for the person's answer to that. If this moves on from it, add it again with followsUp: %s and say what changed in the scenario.", earlier.ID, earlier.Title, earlier.ID)}
			note, opens = true, false
			break
		}
		if e, err := st.Read(earlier.ID); earlier.On == "" && err == nil && tools.StaysWithPerson(e) {
			reply = tools.Reply{IsError: true, Text: fmt.Sprintf("decisions_add refused by the clarity check: this repeats %s \"%s\", which is still open. Wait for the person's answer to that. If this moves on from it, add it again with followsUp: %s and say what changed in the scenario.", earlier.ID, earlier.Title, earlier.ID)}
			note, opens = true, false
			break
		}
		if earlier.On == "" {
			reply = tools.Reply{IsError: true, Text: fmt.Sprintf("decisions_add refused by the clarity check: this repeats %s \"%s\", which is still open. Wait for the person's answer to that. If the question has changed, add it again with supersedes: %s and say what changed in the scenario.", earlier.ID, earlier.Title, earlier.ID)}
			note, opens = true, false
			break
		}
		reply = tools.Reply{IsError: true, Text: fmt.Sprintf("decisions_add refused by the clarity check: the person answered this as %s on %s: %s. Act on that answer rather than asking again. If something has changed since, add it again saying what changed in the scenario.", earlier.ID, earlier.On, earlier.Answer)}
		note, opens = true, false
	case ok && v.Field != "":
		reason := v.Field + ": " + v.Reason
		if c.letThrough(st, d) {
			d.State, d.Clarity, d.ClarityReason = "open", store.ClarityFlagged, reason
			reply = tools.Reply{Text: fmt.Sprintf("Added %s to the pane, flagged as possibly unclear: %s. The person will see the flag.", d.ID, reason)}
			note = true
			break
		}
		d.State, d.WithdrawnBy, d.WithdrawnReason = "withdrawn", store.WithdrawnByCheck, reason
		how := v.Field
		if how == "scenario" {
			how += " as what someone sees or does, step by step,"
		}
		reply = tools.Reply{IsError: true, Text: fmt.Sprintf("decisions_add refused by the clarity check: %s. It's kept as withdrawn (%s) and the person won't see it. Rewrite the %s and add it again; the same text will be refused again.", reason, d.ID, how)}
		note, opens = true, false
	default:
		d.State = "open"
		if !ok {
			d.Clarity = store.ClarityNotChecked
			if low {
				d.Clarity = store.ClarityNoModel
			}
		}
		step := threshold.DefaultStep
		if c.Steps != nil {
			step = c.Steps.For(d.Tab, d.ProjectID)
		}
		if threshold.Takes(step, d) {
			impact, waits = !low, low
			d.Checking, d.Section = impact, "needs-you"
			d.ImpactNoModel = waits
		}
	}
	if ok && v.Repeat != "" {
		reply.Text += tools.ReadIn(st, earlier.ID, d.Session)
	}
	err = st.Write(d)
	wrote := err == nil
	if err == nil && opens && d.Supersedes != "" {
		// Only one still waiting for an answer is replaced: if the person
		// answered or parked it while the check ran, it keeps that, and
		// this one opens beside it.
		var replaced *store.Decision
		if replaced, err = st.Read(d.Supersedes); err == nil && tools.Waiting(replaced.State) {
			_, err = tools.Supersede(st, d)
		}
	}
	if err == nil && reply.Text == "" {
		if impact {
			reply.Text = tools.CheckingText(d.ID)
		} else {
			var mine []*store.Decision
			mine, _, err = st.ForSession(d.Session)
			open := 0
			for _, x := range mine {
				if tools.Waiting(x.State) {
					open++
				}
			}
			reply.Text = tools.AddedText(d.ID, open)
		}
		switch {
		case !ok && low:
			reply.Text += lowBracket
		case !ok:
			reply.Text += notCheckedBracket
		}
		if waits {
			reply.Text += lowWaits
		}
	}
	c.Lock.Unlock()
	if wrote && c.Changed != nil {
		c.Changed()
	}
	// Written with Checking set, the impact check starts even if what came
	// after failed, so it isn't left checking with no check under way.
	if wrote && impact {
		c.Check(dir, d.ID)
	}
	if err != nil {
		log.Printf("clarity check: %v", err)
		if w != nil {
			w.Settle(tools.Reply{Text: tools.ClarityWaitText(id)})
		}
		return
	}
	if w == nil || w.Settle(reply) || !note {
		return
	}
	if d.Tab == "" {
		log.Printf("clarity check: %s has no tab, so Claude wasn't told: %s", d.ID, reply.Text)
		return
	}
	if c.Note == nil {
		return
	}
	if err := c.Note(d.Tab, d.Session, reply.Text+whichRepo(dir, d)); err != nil {
		log.Printf("clarity check: telling %s how %s came out: %v", d.Tab, d.ID, err)
	}
}

// whichRepo ends a note about d, stored in dir, by saying which repository it's in,
// when its session has that number in another too.
func whichRepo(dir string, d *store.Decision) string {
	if !store.Open(dir).Shares(d.ID, d.Session) {
		return ""
	}
	return " That's " + d.ID + " in " + filepath.Base(dir) + "."
}

// letThrough reports whether a refusal of d goes through flagged: the
// session's previous add (its highest-numbered other decision below d) was
// refused by the clarity check within RefusalWindow, and d's title or
// scenario differs from it. Called with the lock held.
func (c *Checker) letThrough(st *store.Store, d *store.Decision) bool {
	mine, _, err := st.ForSession(d.Session)
	if err != nil {
		log.Printf("clarity check: %v", err)
		return false
	}
	var prev *store.Decision
	for _, x := range mine {
		if x.Number < d.Number && (prev == nil || x.Number > prev.Number) {
			prev = x
		}
	}
	if prev == nil || prev.WithdrawnBy != store.WithdrawnByCheck {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, prev.UpdatedAt)
	if err != nil || time.Since(at) > RefusalWindow {
		return false
	}
	return prev.Title != d.Title || prev.Scenario != d.Scenario
}

// Resume checks again every decision under root still marked checking: a
// check under way when serve last stopped. One left in clarity-check opens
// not checked, and goes on to the impact check when the step takes it. The
// mod's scratch folders are left alone.
func (c *Checker) Resume(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("check: %v", err)
		}
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "tmp-") || strings.HasPrefix(name, "replay-") {
			continue
		}
		dir := filepath.Join(root, name)
		c.Lock.Lock()
		ds, _, err := store.Open(dir).All()
		c.Lock.Unlock()
		if err != nil {
			log.Printf("check: %v", err)
			continue
		}
		for _, d := range ds {
			switch {
			case d.State == store.StateClarityCheck:
				c.settleClarity(dir, d.ID, nil, Verdict{}, false, Answered{}, false)
			case !d.Checking:
			case d.State == "open":
				c.Check(dir, d.ID)
			default:
				// The user discussed, answered or parked it before the check
				// finished: it isn't checked any more.
				c.Lock.Lock()
				if x, err := store.Open(dir).Read(d.ID); err == nil && x.Checking && x.State != "open" {
					x.Checking = false
					if err := store.Open(dir).Write(x); err != nil {
						log.Printf("check: %v", err)
					}
				}
				c.Lock.Unlock()
			}
		}
	}
}

// Close stops the checks under way without a result, so their decisions
// stay checking for the next start, and starts no more.
func (c *Checker) Close() {
	c.mu.Lock()
	c.closed = true
	c.base()
	c.cancel()
	c.mu.Unlock()
}

// Wait waits for the checks under way.
func (c *Checker) Wait() { c.wg.Wait() }

// same is what must not have changed while a check ran for its result to
// stand: still open and checking, with no new revision.
type same struct {
	revisions int
	impact    string
}

func (c *Checker) run(ctx context.Context, dir, id string) {
	st := store.Open(dir)
	c.Lock.Lock()
	d, err := st.Read(id)
	c.Lock.Unlock()
	if err != nil {
		log.Printf("check: %v", err)
		return
	}
	if !d.Checking || d.State != "open" {
		return
	}
	was := same{len(d.Revisions), d.Impact}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	out, runErr := "", error(nil)
	permit, low := c.leave()
	if !low {
		runCtx, cancel := context.WithTimeout(permit.Context(), timeout)
		out, runErr = c.Runner.Run(runCtx, permit, Prompt(d))
		cancel()
		low = runErr != nil && endedByLow(permit.Context()) // unless it had answered by then
		permit.Done()
	}
	if ctx.Err() != nil {
		// Serve is stopping: the next start checks it again.
		return
	}
	if runErr != nil && !low {
		log.Printf("check of %s: %v", id, runErr)
	}
	haiku, ok := Parse(out)
	if runErr != nil {
		ok = false
	}

	var note string
	c.Lock.Lock()
	d, err = st.Read(id)
	if err != nil {
		c.Lock.Unlock()
		log.Printf("check: %v", err)
		return
	}
	if !d.Checking {
		c.Lock.Unlock()
		return
	}
	d.Checking = false
	switch {
	case d.State != "open" || len(d.Revisions) != was.revisions || d.Impact != was.impact:
		// The user answered it, or Claude withdrew or changed it: the result
		// is about a decision that is no longer there.
	case low:
		d.ImpactNoModel = true
		note = fmt.Sprintf("InOut's token use is low, so no model checked %s, and it waits for the person.", d.ID)
	case !ok:
		note = fmt.Sprintf("Checked %s: the check didn't finish, so it waits for the person.", d.ID)
	case rank(haiku) > rank(d.Impact):
		note = fmt.Sprintf("Checked %s: it looks %s rather than %s, so it waits for the person.", d.ID, haiku, d.Impact)
		d.ImpactRaisedFrom, d.Impact = d.Impact, haiku
	default:
		d.ImpactChecked = d.Impact
		step := threshold.DefaultStep
		if c.Steps != nil {
			step = c.Steps.For(d.Tab, d.ProjectID)
		}
		if !threshold.Takes(step, d) {
			note = fmt.Sprintf("Checked %s: the step changed while it was checked, so it waits for the person.", d.ID)
			break
		}
		taken := tools.Take(d, step)
		note = fmt.Sprintf("Checked %s: taken as your call under step %d: %s. Carry on; the person can overrule it.", d.ID, int(step), taken)
	}
	err = st.Write(d)
	c.Lock.Unlock()
	if err != nil {
		log.Printf("check: %v", err)
		return
	}
	if c.Changed != nil {
		c.Changed()
	}
	if note != "" && d.Tab == "" {
		log.Printf("check: %s has no tab, so Claude wasn't told: %s", d.ID, note)
	}
	if note == "" || c.Note == nil || d.Tab == "" {
		return
	}
	if err := c.Note(d.Tab, d.Session, note+whichRepo(dir, d)); err != nil {
		log.Printf("check: telling %s how %s came out: %v", d.Tab, d.ID, err)
	}
}
