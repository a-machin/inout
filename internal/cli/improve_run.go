package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/timetext"
)

// runWait is how long inout improve run gives the server: committing hand
// edits and reading a week's transcripts can take a while on a busy machine.
const runWait = 5 * time.Minute

var improveRunFlags = []flagDoc{
	{"--force", "", "Start one even if none is due, or the last is waiting for you to review it"},
}

var improveRunUsage = usage{
	what: "Has the running InOut start this week's suggestions run now, and prints its id: it reads the week's Claude transcripts and starts a session " +
		"that proposes changes to your instruction files. InOut does this by itself once a week (improvements.day and improvements.time in settings.json).",
	forms:    []string{"inout improve run " + synopsis(improveRunFlags)},
	flags:    improveRunFlags,
	examples: []string{"inout improve run --force", "inout improve run"},
}

func improveRun(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "improve run"
	given, rest, err := improveArgs(args, improveRunFlags)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("takes no arguments but its flags, not %s", rest[0])
	}
	if err != nil {
		return refuse(stderr, name, err.Error(), improveRunUsage)
	}
	ctx, cancel := context.WithTimeout(ctx, runWait)
	defer cancel()
	var id string
	err = call(ctx, "improve-run", os.Getenv("INOUT_TAB_ID"), struct {
		Force bool `json:"force"`
	}{len(given["--force"]) > 0}, &id)
	switch {
	case errors.Is(err, client.ErrNoServer):
		err = errors.New("InOut isn't running, and it's what starts a run")
	case err != nil && ctx.Err() != nil:
		err = errors.New("InOut is taking a long time and may still start it: see inout improve status")
	}
	if err != nil {
		return failer(name, stderr)(err.Error())
	}
	fmt.Fprintln(stdout, id)
	return 0
}

var improveReadyUsage = usage{
	what: "A run's session runs this when its work is done. It checks that everything is committed and that summary.md has a reason for each change, " +
		"then marks the run ready for you to review. When something is missing it says what, and changes nothing.",
	forms:    []string{"inout improve ready <id>"},
	examples: []string{"inout improve ready 2026-W52"},
}

func improveReady(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "improve ready"
	id, _, err := runArgs(args, nil)
	if err != nil {
		return refuse(stderr, name, err.Error(), improveReadyUsage)
	}
	left, err := run.Ready(ctx, id, time.Now())
	if err != nil {
		return failer(name, stderr)(err.Error())
	}
	if left == 0 {
		fmt.Fprintf(stdout, "Run %s is finished, with nothing to review.\n", id)
	} else {
		fmt.Fprintf(stdout, "Run %s is ready: %s to review.\n", id, countOf(left, "change"))
	}
	return 0
}

var improveStatusFlags = []flagDoc{{"--json", "", "Print it as JSON"}}

var improveStatusUsage = usage{
	what:     "Says how the latest weekly suggestions run is getting on, and when the next is due.",
	forms:    []string{"inout improve status " + synopsis(improveStatusFlags)},
	flags:    improveStatusFlags,
	examples: []string{"inout improve status"},
}

func improveStatus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "improve status"
	fail := failer(name, stderr)
	given, rest, err := improveArgs(args, improveStatusFlags)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("takes no arguments but its flags, not %s", rest[0])
	}
	if err != nil {
		return refuse(stderr, name, err.Error(), improveStatusUsage)
	}
	set, err := settings.Load(paths.Settings())
	if err != nil {
		return fail(err.Error())
	}
	timetext.Use(set.Clock)
	s, err := run.ReadStatus(ctx, time.Now(), set.Improvements)
	if err != nil {
		return fail(err.Error())
	}
	wrong := set.WeeklyWrong()
	if wrong != nil {
		s.Next = nil // the server goes by what it had, which isn't known here
		fmt.Fprintf(stderr, "%s. Until that's put right the weekly run goes by what InOut had before.\n", wrong.Error())
	}
	if len(given["--json"]) > 0 {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(s); err != nil {
			return fail(err.Error())
		}
		return 0
	}
	switch {
	case s.ID == "":
		fmt.Fprintln(stdout, "No runs yet.")
	case s.Error != "":
		fmt.Fprintf(stdout, "%s: %s: %s\n", s.ID, improve.EndedAs(s.Error), s.Error)
	default:
		fmt.Fprintf(stdout, "%s: %s, %s in %s (%d accepted, %d rejected)\n", s.ID, s.State,
			countOf(s.Changes, "change"), countOf(s.Files, "file"), s.Accepted, s.Rejected)
	}
	switch {
	case wrong != nil: // said already
	case s.Next == nil:
		fmt.Fprintln(stdout, "The weekly run is off (improvements.enabled).")
	default:
		fmt.Fprintf(stdout, "The next is due %s.\n", s.Next.Format("Monday 2 January at ")+timetext.Time(*s.Next))
	}
	return 0
}

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
