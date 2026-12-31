package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/improve/repo"
)

// improveCommand is one subcommand of inout improve.
type improveCommand struct {
	name string
	u    usage
	run  func(ctx context.Context, args []string, stdout, stderr io.Writer) int
}

// improveCommands are the subcommands of inout improve. A line here is all
// one needs: the dispatch, --help and inout help read it.
var improveCommands = []improveCommand{
	{"commit", improveCommitUsage, improveCommit},
	{"diff", improveDiffUsage, improveDiff},
	{"apply", improveApplyUsage, improveApply},
	{"digest", improveDigestUsage, improveDigest},
	{"run", improveRunUsage, improveRun},
	{"ready", improveReadyUsage, improveReady},
	{"status", improveStatusUsage, improveStatus},
}

// improveUsage is inout improve's own usage, made from improveCommands.
func improveUsage() usage {
	u := usage{what: "Keeps the history of your Claude instruction files (CLAUDE.md, skills, memory, roles and settings), and shows and applies the changes a weekly run proposes."}
	for _, c := range improveCommands {
		u.forms = append(u.forms, c.u.forms...)
		u.examples = append(u.examples, c.u.examples[0])
	}
	return u
}

func init() {
	usages["improve"] = improveUsage()
	for _, c := range improveCommands {
		usages["improve "+c.name] = c.u
	}
}

// Improve is `inout improve <subcommand>`. It returns the exit code: 0 done,
// 1 failed, 2 a mistake in the arguments, or what the subcommand says.
func Improve(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return refuse(stderr, "improve", "say what to do", improveUsage())
	}
	if isHelp(args[0]) {
		return showHelp(stdout, improveUsage())
	}
	for _, c := range improveCommands {
		if c.name != args[0] {
			continue
		}
		if hasHelp(args[1:]) {
			return showHelp(stdout, c.u)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return c.run(ctx, args[1:], stdout, stderr)
	}
	return refuse(stderr, "improve", "don't know "+args[0], improveUsage())
}

// improveArgs reads args against flags, in any order: the values given for
// each flag ("" for one that takes none), and the arguments that aren't
// flags.
func improveArgs(args []string, flags []flagDoc) (given map[string][]string, rest []string, err error) {
	given = map[string][]string{}
	for i := 0; i < len(args); i++ {
		if len(args[i]) == 0 || args[i][0] != '-' {
			rest = append(rest, args[i])
			continue
		}
		f, ok := findFlag(flags, args[i])
		if !ok {
			return nil, nil, fmt.Errorf("don't know %s", args[i])
		}
		value := ""
		if f.value != "" {
			if i++; i == len(args) {
				return nil, nil, fmt.Errorf("%s needs %s", f.name, f.value)
			}
			value = args[i]
		}
		given[f.name] = append(given[f.name], value)
	}
	return given, rest, nil
}

// runArgs is improveArgs for a subcommand whose one argument is a run's id.
func runArgs(args []string, flags []flagDoc) (id string, given map[string][]string, err error) {
	given, rest, err := improveArgs(args, flags)
	switch {
	case err != nil:
		return "", nil, err
	case len(rest) == 0:
		return "", nil, errors.New("say which run, such as 2026-W52")
	case len(rest) > 1:
		return "", nil, fmt.Errorf("takes one run, not also %s", rest[1])
	}
	return rest[0], given, nil
}

var improveCommitUsage = usage{
	what:     "Commits every edit made to your instruction files since the last commit, and names any file it leaves out. The first time, it makes the repo. The files themselves are never changed. InOut runs this every few minutes. The list of files is track, in ~/.local/share/inout/instructions.git.",
	forms:    []string{"inout improve commit"},
	examples: []string{"inout improve commit"},
}

func improveCommit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return refuse(stderr, "improve commit", "takes no arguments, not "+args[0], improveCommitUsage)
	}
	c, err := repo.Open().Commit(ctx)
	if err != nil {
		return failer("improve commit", stderr)(err.Error())
	}
	if c.Commit == "" {
		fmt.Fprintln(stdout, "Nothing has changed since the last commit.")
	} else {
		fmt.Fprintf(stdout, "Committed %s: %s\n", c.Commit[:10], c.Message)
	}
	for _, s := range c.Skipped {
		fmt.Fprintf(stdout, "Left out %s: %s\n", s.Path, s.Reason)
	}
	return 0
}

var improveDiffFlags = []flagDoc{
	{"--json", "", "Print the files and their numbered changes as JSON"},
}

var improveDiffUsage = usage{
	what:     "Prints what a weekly run proposes, as a diff from the files as they were when it started.",
	forms:    []string{"inout improve diff <id> " + synopsis(improveDiffFlags)},
	flags:    improveDiffFlags,
	examples: []string{"inout improve diff 2026-W52"},
}

func improveDiff(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	id, given, err := runArgs(args, improveDiffFlags)
	if err != nil {
		return refuse(stderr, "improve diff", err.Error(), improveDiffUsage)
	}
	fail := failer("improve diff", stderr)
	if given["--json"] != nil {
		d, err := repo.Open().Diff(ctx, id)
		if err != nil {
			return fail(err.Error())
		}
		return printJSON(stdout, d)
	}
	patch, err := repo.Open().Patch(ctx, id)
	if err != nil {
		return fail(err.Error())
	}
	stdout.Write(patch)
	return 0
}

// printJSON prints v as one line of JSON and returns 0.
func printJSON(stdout io.Writer, v any) int {
	e := json.NewEncoder(stdout)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return 1
	}
	return 0
}

// applyExitMoved is inout improve apply's exit code when --head isn't the
// run's last commit any more, so its reader has to read the diff again.
const applyExitMoved = 3

var improveApplyFlags = []flagDoc{
	{"--all", "", "Accept every change that has no verdict yet, except on lines where you rejected one before"},
	{"--file", "<path>", "The same, for this file only"},
	{"--hunks", "<path>:<n>,...", "Accept these changes, numbered as in the diff"},
	{"--reject", "<path>:<n>,...", "Turn these changes down"},
	{"--head", "<commit>", "Do nothing if the run has moved on from this commit"},
	{"--json", "", "Print what happened as JSON"},
}

var improveApplyUsage = usage{
	what: "Writes the changes you accept from a weekly run to your real files, as one commit. Your own edits are committed first. A change that no longer fits its file is skipped and named, never forced. --reject on its own only records the verdict. --file, --hunks and --reject can be given more than once. InOut's window asks you first, unless you chose the changes on its Weekly suggestions page: nothing else can say yes for you.\n\n" +
		"Exit codes:\n" +
		"  exit 0  done, also when some changes were skipped\n" +
		"  exit 1  it failed, or the answer was no\n" +
		"  exit 2  a mistake in the arguments\n" +
		"  exit 3  the run has moved on from --head: nothing was done, so read the diff again",
	forms: []string{"inout improve apply <id> (--all | --file <path> | --hunks <path>:<n>,...) [--reject <path>:<n>,...] [--head <commit>] [--json]"},
	flags: improveApplyFlags,
	examples: []string{
		"inout improve apply 2026-W52 --all",
		"inout improve apply 2026-W52 --hunks .claude/CLAUDE.md:1,.claude/CLAUDE.md:3 --reject .claude/CLAUDE.md:2",
	},
}

func improveApply(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	id, given, err := runArgs(args, improveApplyFlags)
	var c repo.Choice
	if err == nil {
		c, err = choice(given)
	}
	if err != nil {
		return refuse(stderr, "improve apply", err.Error(), improveApplyUsage)
	}
	r := repo.Open()
	plan, head, err := r.Plan(ctx, id, c)
	if err == nil && len(plan.Accepted)+len(plan.Rejected) > 0 {
		c.Head = head // what is asked about is what is applied
		var yes bool
		yes, err = agreed(ctx, os.Getenv("INOUT_TAB_ID"), applyQuestion(plan), func() bool {
			ask := askOnTerminal(stderr)
			return ask != nil && ask(applyQuestion(plan).Title)
		})
		if err == nil && !yes {
			err = errors.New("nothing was applied: the answer was no")
		}
	}
	var a repo.Applied
	if err == nil {
		a, err = r.Apply(ctx, id, c)
	}
	if err != nil {
		code := failer("improve apply", stderr)(err.Error())
		if errors.Is(err, repo.ErrMoved) {
			return applyExitMoved
		}
		return code
	}
	if given["--json"] != nil {
		return printJSON(stdout, a)
	}
	switch {
	case a.Commit != "":
		fmt.Fprintf(stdout, "Committed %s: accepted %d.\n", a.Commit[:10], len(a.Accepted))
	case len(a.Rejected) == 0 || len(a.Skipped) > 0:
		fmt.Fprintln(stdout, "Nothing was applied.")
	}
	if n := len(a.Rejected); n > 0 {
		fmt.Fprintf(stdout, "Rejected %d.\n", n)
	}
	for _, s := range a.Skipped {
		fmt.Fprintf(stdout, "Skipped %s: %s\n", s.Pick, s.Reason)
	}
	return 0
}

// improvementsTab is where the user says yes to changes, so what it runs isn't
// asked about again.
const improvementsTab = "improvements/improvements.tab"

// applyQuestion asks whether to do what plan would.
func applyQuestion(plan repo.Applied) question {
	list := func(picks []repo.Pick) string {
		var paths, lines []string
		count := map[string]int{}
		for _, p := range picks {
			if count[p.Path]++; count[p.Path] == 1 {
				paths = append(paths, p.Path)
			}
		}
		for _, path := range paths {
			lines = append(lines, fmt.Sprintf("  %s: %s", path, changes(count[path])))
		}
		return strings.Join(lines, "\n")
	}
	accept, reject := len(plan.Accepted), len(plan.Rejected)
	q := question{Title: fmt.Sprintf("Apply %s to your instruction files?", changes(accept)), Yes: "apply", Page: improvementsTab, Body: "They're from Weekly suggestions. A yes writes them to these files:\n" + list(plan.Accepted)}
	switch {
	case accept == 0:
		q.Title, q.Yes, q.Body = fmt.Sprintf("Turn down %s to your instruction files?", changes(reject)), "turn down", "They're from Weekly suggestions. Your files stay as they are:\n"+list(plan.Rejected)
	case reject > 0:
		q.Body += "\n\nIt also turns down:\n" + list(plan.Rejected)
	}
	q.Body += "\n\nTo read them first, say no and open Weekly suggestions."
	return q
}

func changes(n int) string {
	if n == 1 {
		return "1 change"
	}
	return fmt.Sprintf("%d changes", n)
}

// choice is what apply's flags ask for.
func choice(given map[string][]string) (repo.Choice, error) {
	c := repo.Choice{All: given["--all"] != nil, Files: given["--file"]}
	ways := 0
	for _, name := range []string{"--all", "--file", "--hunks"} {
		if given[name] != nil {
			ways++
		}
	}
	if ways > 1 {
		return c, errors.New("give one of --all, --file and --hunks")
	}
	if ways == 0 && given["--reject"] == nil {
		return c, errors.New("say which changes: --all, --file, --hunks or --reject")
	}
	for name, to := range map[string]*[]repo.Pick{"--hunks": &c.Accept, "--reject": &c.Reject} {
		for _, text := range given[name] {
			picks, err := parsePicks(text)
			if err != nil {
				return c, fmt.Errorf("%s: %w", name, err)
			}
			*to = append(*to, picks...)
		}
	}
	for _, p := range c.Reject {
		if slices.Contains(c.Accept, p) {
			return c, fmt.Errorf("%s is both accepted and rejected", p)
		}
	}
	if heads := given["--head"]; len(heads) > 0 {
		c.Head = heads[len(heads)-1]
		if c.Head == "" {
			return c, errors.New("--head needs <commit>")
		}
	}
	return c, nil
}

// pickEnd is where one pick in a list ends. A comma only ends one after its
// number, so a path can have commas in it.
var pickEnd = regexp.MustCompile(`:([0-9]+)(,|$)`)

// parsePicks reads <path>:<n>,<path>:<n>...
func parsePicks(text string) ([]repo.Pick, error) {
	var picks []repo.Pick
	for rest := text; ; {
		m := pickEnd.FindStringSubmatchIndex(rest)
		if m == nil || m[0] == 0 {
			return nil, fmt.Errorf("%q isn't a list of <path>:<n>", text)
		}
		n, err := strconv.Atoi(rest[m[2]:m[3]])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%q: changes are numbered from 1", text)
		}
		picks = append(picks, repo.Pick{Path: rest[:m[0]], Hunk: n})
		if m[4] == m[5] {
			return picks, nil
		}
		rest = rest[m[1]:]
	}
}
