package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

var waitFlags = []flagDoc{
	{"--for", "<how long>", "How long to wait at most: 60m, 2h, 1h30m or 2d. Needed for all but a time"},
	{"--into", "<branch>", "For main: the branch to reach, when it isn't main"},
	{"--next", "", "For session: the next time it finishes, when it has finished already"},
	{"--says", "<word>", "For check: the word that means it has happened, in the case it's written in"},
	{"--unless", "<word>", "For check: the word that means it never will"},
}

var waitUsage = usage{
	what: "Has InOut wait for something, in place of a sleep or a loop that looks. Set it, then end your turn: InOut wakes you with one message when it happens, when the time runs out, or when it can't happen any more. It costs nothing meanwhile, and lasts through a restart of InOut. " +
		"main is a branch or commit reaching main on this computer. session is another session finishing or stopping part way, or the command in a shell tab ending, by its number, name or id. " +
		"check runs a gh command that only reads (pr view, pr checks, run view, issue view, release view) once a minute. When it's so already it says that, and nothing is waited for.",
	forms: []string{
		`inout wait main <branch or commit> --for <how long> [--into <branch>]`,
		`inout wait session <tab> --for <how long> [--next]`,
		`inout wait check --says <word> [--unless <word>] --for <how long> -- gh ...`,
		`inout wait time <15:00 or 20m>`,
		`inout wait list`,
		`inout wait end [<id>]`,
	},
	flags: waitFlags,
	examples: []string{
		`inout wait main offline-mode --for 60m`,
		`inout wait session 3 --for 2h`,
		`inout wait check --says MERGED --unless CLOSED --for 4h -- gh pr view 41 --json state`,
	},
}

// waitCallWait is all the time inout wait gives the server, which may run gh.
const waitCallWait = 30 * time.Second

// waitArgs is what the wait op is sent, as the server has it.
type waitArgs struct {
	Do     string   `json:"do"`
	ID     string   `json:"id,omitempty"`
	What   string   `json:"what,omitempty"`
	Into   string   `json:"into,omitempty"`
	Next   bool     `json:"next,omitempty"`
	Argv   []string `json:"argv,omitempty"`
	Says   string   `json:"says,omitempty"`
	Unless string   `json:"unless,omitempty"`
	Cwd    string   `json:"cwd,omitempty"`
	For    int64    `json:"for,omitempty"`
	At     int64    `json:"at,omitempty"`
}

// Wait is `inout wait`: it has InOut wake this tab's session when something
// happens. It returns 2 for arguments that make no sense, and 1 outside an
// InOut tab or when the server refuses or doesn't answer.
func Wait(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, waitUsage)
	}
	a, err := parseWait(args, time.Now())
	if err != nil {
		return refuse(stderr, "wait", err.Error(), waitUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout wait: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab, so there's no session to wake")
	}
	if a.Cwd, err = os.Getwd(); err != nil {
		return fail(err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), waitCallWait)
	defer cancel()
	var answer string
	if err := call(ctx, "wait", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}

// parseWait is args as the server is sent them.
func parseWait(args []string, now time.Time) (waitArgs, error) {
	var a waitArgs
	var words []string
	limit := ""
	texts := map[string]*string{"--for": &limit, "--into": &a.Into, "--says": &a.Says, "--unless": &a.Unless}
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		to := texts[name]
		switch {
		case args[i] == "--":
			a.Argv = args[i+1:]
			i = len(args)
		case args[i] == "--next":
			a.Next = true
		case to != nil && joined:
			*to = value
		case to != nil && i+1 < len(args):
			i++
			*to = args[i]
		case to != nil:
			return a, fmt.Errorf("%s needs something after it", name)
		case strings.HasPrefix(args[i], "-"):
			return a, fmt.Errorf("don't know %s", args[i])
		default:
			words = append(words, args[i])
		}
	}
	if len(words) == 0 {
		return a, fmt.Errorf("say what to wait for: main, session, check or time")
	}
	a.Do, words = words[0], words[1:]
	what := strings.Join(words, " ")
	switch a.Do {
	case "list":
		return a, nil
	case "end":
		a.ID = what
		return a, nil
	case "time":
		at, err := timeAt(what, now)
		a.At = at.Unix()
		return a, err
	case "main", "session":
		if a.What = what; what == "" {
			return a, fmt.Errorf("say which %s", map[string]string{"main": "branch or commit", "session": "session"}[a.Do])
		}
	case "check":
		if len(a.Argv) == 0 || a.Says == "" {
			return a, fmt.Errorf("a check needs --says <word>, and the gh command after --")
		}
	default:
		return a, fmt.Errorf("can't wait for %q: it's main, session, check or time", a.Do)
	}
	if limit == "" {
		return a, fmt.Errorf("say how long to wait at most, such as --for 60m, so a thing that never happens can't leave you waiting")
	}
	d, err := howLong(limit)
	a.For = int64(d / time.Second)
	return a, err
}

// howLong is a time as it's written: 60m, 1h30m or 2d.
func howLong(s string) (time.Duration, error) {
	var days int
	if rest, ok := strings.CutSuffix(s, "d"); ok {
		if _, err := fmt.Sscanf(rest, "%d", &days); err == nil && fmt.Sprint(days) == rest && days > 0 && days < 100 {
			return time.Duration(days) * 24 * time.Hour, nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d, nil
	}
	return 0, fmt.Errorf("%q isn't a length of time: write 60m, 2h or 2d", s)
}

// timeAt is when s is: the next 15:00, or 20m from now.
func timeAt(s string, now time.Time) (time.Time, error) {
	if t, err := time.Parse("15:04", s); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !at.After(now) {
			at = time.Date(now.Year(), now.Month(), now.Day()+1, t.Hour(), t.Minute(), 0, 0, now.Location())
		}
		return at, nil
	}
	d, err := howLong(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("say when: 15:00, or 20m from now")
	}
	return now.Add(d), nil
}
