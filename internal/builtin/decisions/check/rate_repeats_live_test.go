package check

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/spend"
)

// asOf is all as it was when d was added, as near as the records say: only what
// was added by then, and an answer given later taken off.
func asOf(all []*store.Decision, d *store.Decision, keep string) (then []*store.Decision, now time.Time) {
	now, _ = time.Parse(time.RFC3339Nano, d.CreatedAt)
	for _, x := range all {
		added, err := time.Parse(time.RFC3339Nano, x.CreatedAt)
		if err != nil || x.ID == d.ID || added.After(now) {
			continue
		}
		c := *x
		if c.Answer != nil {
			if at, err := time.Parse(time.RFC3339Nano, c.Answer.AnsweredAt); err == nil && at.After(now) {
				c.Answer, c.State = nil, "open"
				if c.DecidedBy == "" && c.Section == "" {
					c.Section = "needs-you"
				}
			}
		}
		if gone, err := time.Parse(time.RFC3339Nano, c.UpdatedAt); (c.State == "withdrawn" || c.State == "superseded") && (c.ID == keep || err == nil && gone.After(now)) {
			c.State = "open"
		}
		then = append(then, &c)
	}
	return then, now
}

// TestRateLiveRepeats asks the real model about decisions from the person's own
// records twice, listing every earlier decision and listing only the closest,
// and prints both answers: each one the check once withdrew as a repeat, and as
// many it let through. It only reads the records, and prints ids and no text. It
// calls claude with the person's sign-in, so it is skipped unless
// DECISIONS_LIVE_REPEATS is the decisions folder to read, such as
// ~/.claude/decisions. DECISIONS_LIVE_RUNS is how many times each is asked, 1
// when unset.
func TestRateLiveRepeats(t *testing.T) {
	root := os.Getenv("DECISIONS_LIVE_REPEATS")
	if root == "" {
		t.Skip("set DECISIONS_LIVE_REPEATS to a decisions folder to run the clarity check on the real model")
	}
	runs := 1
	if n, err := strconv.Atoi(os.Getenv("DECISIONS_LIVE_RUNS")); err == nil && n > 0 {
		runs = n
	}
	if _, err := findClaude(os.Getenv("HOME"), exec.LookPath); err != nil {
		t.Skip(err)
	}
	type one struct {
		repo, id, was string // was is the decision it repeated, "" for one let through
		full, near    string
		fullLen       int
		nearLen       int
		added         string
	}
	var repeats, passed []one
	repos, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range repos {
		if !repo.IsDir() || strings.HasPrefix(repo.Name(), "tmp-") || strings.HasPrefix(repo.Name(), "replay-") {
			continue
		}
		all, _, err := store.Open(filepath.Join(root, repo.Name())).All()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range all {
			was, repeat := strings.CutPrefix(d.WithdrawnReason, "repeats ")
			repeat = repeat && d.WithdrawnBy == store.WithdrawnByCheck
			// Those let through are ones the check read in its present shape.
			if !repeat && (d.Checked == "" || d.WithdrawnBy != "" || d.Clarity != "") {
				continue
			}
			if !repeat {
				was = ""
			}
			then, now := asOf(all, d, was)
			// The lists are made before any trimming, with d's own time as now.
			c := *d
			c.State = store.StateClarityCheck
			answered := AnsweredRecently(then, now)
			open := OpenNow(append(then, &c), d.ID)
			near, nearOpen := Closest(&c, then, answered, open)
			x := one{repo: repo.Name(), id: d.ID, was: was, added: d.CreatedAt, full: ClarityPrompt(&c, answered, open), near: ClarityPrompt(&c, near, nearOpen)}
			x.fullLen, x.nearLen = len(x.full), len(x.near)
			if repeat {
				repeats = append(repeats, x)
			} else {
				passed = append(passed, x)
			}
		}
	}
	// The newest of those let through, as many as there are repeats.
	sort.Slice(passed, func(i, j int) bool { return passed[i].added < passed[j].added })
	if n := len(passed) - len(repeats); n > 0 {
		passed = passed[n:]
	}
	ask := func(prompt string) Verdict {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		out, err := Claude{}.Run(ctx, leave(t, spend.New(spend.High)), prompt)
		v, ok := ParseClarity(out)
		if err != nil || !ok {
			return Verdict{Field: "unreadable"}
		}
		return v
	}
	count := map[string]int{}
	fullLen, nearLen := 0, 0
	for _, x := range append(repeats, passed...) {
		kind := "passed"
		if x.was != "" {
			kind = "repeat"
		}
		listedStill := x.was == "" || strings.Contains(x.near, "\n"+x.was+": ")
		for range runs {
			full, near := ask(x.full), ask(x.near)
			count[kind]++
			fullLen, nearLen = fullLen+x.fullLen, nearLen+x.nearLen
			if full.Repeat != "" {
				count[kind+" called a repeat, all listed"]++
			}
			if near.Repeat != "" {
				count[kind+" called a repeat, closest listed"]++
			}
			t.Logf("RESULT\t%s\t%s\t%s\twas %q\tlisted %v\tall %q %s\tclosest %q %s", kind, x.repo, x.id, x.was, listedStill, full.Repeat, full.Field, near.Repeat, near.Field)
		}
	}
	for what, n := range count {
		t.Logf("%s: %d", what, n)
	}
	if n := count["repeat"] + count["passed"]; n > 0 {
		t.Logf("prompt length: %d with all listed, %d with the closest", fullLen/n, nearLen/n)
	}
}
