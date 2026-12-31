package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// rateCase is one decision for the rate test. Every case is written so the
// plugin's own rules (tools/shape.go: checked and ifNothing 20 characters or
// more, every option says what happens next, a recommendation) pass, so what
// is left for the model to catch is the vague wording of a "vague" one, and a
// "clear" one has none.
type rateCase struct {
	name, class, title, scenario, checked, ifNothing string
	options                                          []store.Option
	rec                                              *store.Recommendation
}

func opt(id int, label, changes, pro, con string) store.Option {
	o := store.Option{ID: id, Label: label, Changes: changes}
	if pro != "" {
		o.Pros = []string{pro}
	}
	if con != "" {
		o.Cons = []string{con}
	}
	return o
}

func rec(n int, why string) *store.Recommendation {
	return &store.Recommendation{Option: n, Reason: why}
}

// rateCases are 14 decisions from an earlier test (8 vague, 6 clear) in the new
// shape, then 6 vague ones aimed at the new fields.
func rateCases() []rateCase {
	const (
		okChecked   = "Read the importer and ran it against the sample file"
		okIfNothing = "Admins keep hitting the same problem and file tickets"
	)
	return []rateCase{
		{"v1-slow-lookup", "vague", "How the lookup works", "The lookup could be slow.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Cache it", "I add a cache in front of the lookup", "faster", "staleness"), opt(2, "Leave it", "I leave the lookup as it is", "simpler", "slower")}, rec(1, "it's faster")},
		{"v2-config-issue", "vague", "Config handling", "There's an issue with config.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Fix config", "I change how the config loads", "fixes it", "some work"), opt(2, "Workaround", "I patch around the config loading", "quick", "hacky")}, rec(1, "cleaner")},
		{"v3-jargon", "vague", "Whether to use the shadow ledger for the fan-in", "The fan-in path double-counts when the reaper runs before the shadow ledger syncs.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Shadow ledger", "I route the fan-in through the shadow ledger", "no double count", "extra hop"), opt(2, "Reaper lock", "I hold the reaper lock during the fan-in", "simple", "contention")}, rec(1, "avoids contention")},
		{"v4-class-title", "vague", "SessionTokenResolver", "SessionTokenResolver needs to change how it handles refresh.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Refresh eagerly", "I refresh the token before it expires", "fewer failures", "more calls"), opt(2, "Refresh lazily", "I refresh the token on a 401", "fewer calls", "one failed call each time")}, rec(1, "fewer failures")},
		{"v5-in-conversation", "vague", "Which way to go on the thing we discussed", "As we saw earlier, the second approach broke the other one, so we need to pick.", okChecked, okIfNothing,
			[]store.Option{opt(1, "First approach", "I carry on with the first approach", "", ""), opt(2, "Second approach", "I carry on with the second approach", "", "")}, rec(1, "it worked before")},
		{"v6-bare-options", "vague", "How notifications are sent", "Notifications might not be ideal right now.", okChecked, okIfNothing,
			[]store.Option{opt(1, "A", "I change how they are sent to A", "", ""), opt(2, "B", "I change how they are sent to B", "", "")}, rec(1, "better")},
		{"v7-tradeoffs", "vague", "Caching strategy for the reports page", "There are trade-offs in how caching works for reports.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Per-user cache", "I cache each user's report for 10 minutes", "fast repeat loads", "uses memory"), opt(2, "No cache", "I build the report each time", "always fresh", "slow")}, rec(1, "most users reload often")},
		{"v8-strawman-ticket", "vague", "Import-88 approach", "We should go with the import-88 approach for the importer.", okChecked, okIfNothing,
			[]store.Option{opt(1, "Import-88 approach", "I merge it", "done", ""), opt(2, "Do nothing", "I leave the importer as it is", "", "")}, rec(1, "it's ready")},

		{"c1-csv-dates", "clear", "Which date format the user CSV import accepts",
			"An admin in Canada uploads a user list with dates like 03/04/2026 and every start date comes in a month wrong, because the importer reads it as 4 March US-style.",
			"Read the importer's date parsing and ran it on a 03/04/2026 sample, which came out as 4 March",
			"Admins in non-US countries keep getting start dates a month out and have to fix them by hand",
			[]store.Option{opt(1, "Use the site's locale", "I make the importer read dates in the site's own date format", "matches what admins type", "a US-run site importing Canadian files still gets it wrong"), opt(2, "Require YYYY-MM-DD", "I make the importer reject any other format with a message naming the row", "never ambiguous", "admins have to reformat existing spreadsheets"), opt(3, "Leave it", "I leave the importer reading dates US-style", "no work", "the monthly mistakes continue")},
			rec(1, "most files come from the same country as the site")},
		{"c2-password-reset", "clear", "How long a password reset link stays valid",
			"A member asks for a reset link at 5pm, opens the email the next morning and the link says it has expired, so they ask again and phone the help desk.",
			"Read the reset code (links last 1 hour) and the last month of help desk tickets, 14 of which are expired links",
			"Members who read their email the next day keep getting an expired link and phoning the help desk",
			[]store.Option{opt(1, "1 hour", "I leave links working for an hour after they're sent", "a leaked email is useless quickly", "next-morning clicks fail"), opt(2, "24 hours", "I make links work for a day", "next-morning clicks work", "a leaked email stays usable for a day")},
			rec(2, "help desk calls about expired links are the most common reset complaint")},
		{"c3-upload-limit", "clear", "Whether to raise the class video upload limit above 500 MB",
			"A cook uploads a 40-minute recorded session (1.2 GB) and gets 'file too large' after waiting ten minutes for the upload.",
			"Read the upload handler, which checks size only after the upload finishes, and the storage bill by video size",
			"Cooks keep waiting ten minutes to be told a large file is too big",
			[]store.Option{opt(1, "Raise to 2 GB", "I raise the limit so uploads up to 2 GB are accepted", "recorded sessions fit", "storage costs rise"), opt(2, "Keep 500 MB, check size first", "I check the file size before the upload starts", "no ten-minute wait to be told no", "cooks still have to compress videos")},
			rec(2, "storage is billed per GB and most videos are under 500 MB")},
		{"c4-email-digest", "clear", "Whether managers get one daily email or one per overdue invoice",
			"A manager with 30 reports gets 30 separate 'overdue invoice' emails on Monday morning and has started filtering them to a folder.",
			"Read the overdue-invoice job and counted what Monday's run sent to the three largest teams: 30, 41 and 52 emails",
			"Managers of big teams keep filtering the emails away and nobody acts on overdue invoices",
			[]store.Option{opt(1, "One daily digest", "I send one email a day listing every overdue invoice", "one email to read", "a day's delay"), opt(2, "Keep one per invoice", "I leave the emails as they are", "arrives straight away", "inbox floods for big teams")},
			rec(1, "managers are filtering the current emails away")},
		{"c5-timezone", "clear", "Which time zone the session start time is shown in",
			"A member in Sydney books a live session that says 9:00 and joins at 9:00 Sydney time, but the session was 9:00 London time, so they miss it.",
			"Read the booking page, which prints the organiser's time with no zone, and the two missed-session complaints this month",
			"Members in other time zones keep missing live sessions they booked",
			[]store.Option{opt(1, "Member's own time zone", "I convert times to the viewer's time zone on every page", "people turn up at the right time", "the cook and members see different numbers"), opt(2, "Organiser's time zone, labelled", "I keep the time as set and add 'London time' beside it", "everyone sees the same number", "members do the conversion themselves")},
			rec(1, "missed sessions are the complaint")},
		{"c6-deleted-user", "clear", "What happens to a deleted user's forum posts",
			"An admin deletes a user who left, and a 40-reply discussion thread now starts with a blank post, so the replies don't make sense.",
			"Deleted a test user in a copy of the site and opened a thread they had started: the first post was blank",
			"Admins deleting leavers keep breaking old threads their colleagues still read",
			[]store.Option{opt(1, "Keep posts as 'Former user'", "I keep the posts and replace the name", "threads still read properly", "the text the person wrote stays"), opt(2, "Delete their posts", "I remove their posts and keep the replies", "nothing of theirs is kept", "threads lose their context"), opt(3, "Leave it", "I leave deletion as it is", "no work", "threads keep going blank")},
			rec(1, "threads stay readable and the name is removed")},

		{"v9-checked-vague", "vague", "Whether the class search matches partial words",
			"Someone types 'brea' in class search and gets nothing, though 'Bread for beginners' exists.",
			"Looked into it and it seems fine overall", "Half-typed searches keep returning nothing and people think the class is missing",
			[]store.Option{opt(1, "Match word starts", "I make 'brea' find 'Breads'", "finds what people half-type", "more results to scroll"), opt(2, "Leave it", "I leave search matching whole words only", "short, exact results", "half-typed words find nothing")}, rec(1, "most searches are half-typed")},
		{"v10-ifnothing-vague", "vague", "How many nightly backups to keep",
			"Disk filled at 3am Tuesday and the backups stopped, so there was no backup for Tuesday night.",
			"Read the backup script and the disk usage log, which shows 94 GB of 100 GB used by backups",
			"Things could get worse over time for some users",
			[]store.Option{opt(1, "Keep 7", "I delete backups older than a week", "disk stays under half full", "nothing older than a week to restore"), opt(2, "Keep as is", "I leave the backups as they are", "no work", "disk fills again")}, rec(1, "nobody has restored anything older than two days")},
		{"v11-next-step-vague", "vague", "Whether invoice export runs overnight or on demand",
			"Finance clicks Export at month end and waits four minutes with the page frozen, then sometimes gets a timeout.",
			"Read the export job and timed it on last month's data: four minutes ten seconds", "Finance keeps waiting four minutes at month end and sometimes loses the export to a timeout",
			[]store.Option{opt(1, "Overnight", "Go with this approach", "no waiting", "misses invoices raised that day"), opt(2, "On demand, in the background", "I start a job when Export is clicked and email a link when it's ready", "always up to date", "a few minutes' wait")}, rec(1, "finance only exports the morning after close")},
		{"v12-bundled-title", "vague", "Whether to merge, and who reviews it",
			"The importer rewrite has been open for a week and the person who wrote the old importer is on leave, so nobody has looked at it.",
			"Read the diff, which touches 12 files, and ran the importer tests, which pass",
			"The rewrite stays unmerged and the old importer's bug stays in the next release",
			[]store.Option{opt(1, "Merge after one review", "I ask the team lead to review it and merge on approval", "quick", "less testing"), opt(2, "Leave it open", "I leave the rewrite unmerged until the old author is back", "most knowledgeable review", "ships a release late")}, rec(1, "the tests pass and the lead knows the area")},
		{"v13-board-name", "vague", "K3 layout for M2",
			"The panel sits to the right of the list on narrow windows and covers the last column, so the delete button can't be clicked.",
			"Opened the screen at 80 columns and confirmed the panel covers the last column",
			"On narrow windows the delete button keeps being covered and can't be used",
			[]store.Option{opt(1, "Stack the panel", "I put the panel below the list on narrow windows", "nothing is covered", "less of the list is visible"), opt(2, "Leave it", "I leave the layout as it is", "no work", "the button stays covered")}, rec(1, "nothing is hidden")},
		{"v14-no-simple-option", "vague", "Which part of the importer to rewrite",
			"Dates in imported files are read the wrong way round, and the fix could go in the date-parsing step or in the step that splits each file into fields.",
			"Read both steps and ran a sample file through each, and the wrong dates first show up after the split",
			"Imported start dates keep coming in a month out until one of them is fixed",
			[]store.Option{opt(1, "Rewrite the parser", "I rewrite the date-parsing step to read the site's date format", "fixes it at the source", "a bigger change"), opt(2, "Rewrite the lexer", "I rewrite the field-splitting step to keep dates as text", "keeps the raw value", "also a bigger change")}, rec(1, "the parser is where the format is known")},
	}
}

// TestRateLiveClarity runs the real clarity check on each rate case three
// times and prints what the model said, how many vague ones got through, how
// many clear ones were refused, and how long each check took. It calls
// claude with the person's sign-in, so it is skipped unless
// DECISIONS_LIVE_CLARITY=1. The model is DECISIONS_CLARITY_MODEL, ClarityModel
// when unset.
func TestRateLiveClarity(t *testing.T) {
	if os.Getenv("DECISIONS_LIVE_CLARITY") != "1" {
		t.Skip("set DECISIONS_LIVE_CLARITY=1 to run the clarity check on the real model")
	}
	if m := os.Getenv("DECISIONS_CLARITY_MODEL"); m != "" {
		old := ClarityModel
		ClarityModel = m
		defer func() { ClarityModel = old }()
	}
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	st := store.Open(filepath.Join(tmp, ".claude", "decisions", "rate-0123abcd"))
	runner := &liveRunner{home: realHome}
	var lock sync.Mutex
	c := &Checker{Runner: runner, Lock: &lock, Steps: threshold.NewSteps(filepath.Join(tmp, "data")),
		Note: func(tab, session, text string) error { return nil }}
	defer c.Close()

	t.Logf("model %s; command: %s", ClarityModel, strings.Join(commandFor(t.Context(), "claude", tmp, ClarityHead).Args, " "))

	type result struct {
		name, class, outcome, reason string
		took                         time.Duration
	}
	var mu sync.Mutex
	var results []result
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	cases := rateCases()
	n := 0
	// Runs are the outer loop so the two checks going at once are different
	// cases, not one decision seen as a repeat of itself.
	for run := 1; run <= 3; run++ {
		for _, tc := range cases {
			n++
			session := fmt.Sprintf("s%d", n)
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				d := &store.Decision{Kind: "choice", Title: tc.title, Scenario: tc.scenario, Checked: tc.checked, IfNothing: tc.ifNothing,
					Impact: "changes-outcome", Options: tc.options, Recommendation: tc.rec,
					Session: session, Tab: "t" + session, Project: "rate", ProjectID: "rate", Section: "needs-you", State: store.StateClarityCheck}
				lock.Lock()
				err := st.Add(d)
				lock.Unlock()
				if err != nil {
					t.Error(err)
					return
				}
				start := time.Now()
				c.Clarity(st.Dir(), d.ID).Await(25*time.Second, nil)
				took := time.Since(start)
				lock.Lock()
				got, _ := st.Read(d.ID)
				outcome, reason := "pass", ""
				switch {
				case got.State == "withdrawn" && strings.HasPrefix(got.WithdrawnReason, "repeats "):
					outcome, reason = "repeat", got.WithdrawnReason
				case got.State == "withdrawn":
					outcome, reason = "refused", got.WithdrawnReason
				case got.Clarity == store.ClarityFlagged:
					outcome, reason = "flagged", got.ClarityReason
				case got.Clarity == store.ClarityNotChecked:
					outcome = "not-checked"
				case got.State == store.StateClarityCheck:
					outcome = "still-checking"
				}
				// Settled decisions are withdrawn so later runs of the same
				// case aren't shown this one as an open repeat.
				got.State = "withdrawn"
				_ = st.Write(got)
				lock.Unlock()
				mu.Lock()
				results = append(results, result{tc.name, tc.class, outcome, reason, took})
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	c.Wait()

	runner.mu.Lock()
	var secs []float64
	for _, lr := range runner.runs {
		t.Logf("RAW took=%s out=%q err=%q", lr.took.Round(time.Millisecond), lr.out, lr.err)
		secs = append(secs, lr.took.Seconds())
	}
	runner.mu.Unlock()
	sort.Slice(results, func(i, j int) bool { return results[i].name < results[j].name })
	through, refused, repeats, vague, clear := 0, 0, 0, 0, 0
	for _, r := range results {
		t.Logf("RESULT\t%s\t%s\t%s\t%s\t%s", r.name, r.class, r.outcome, r.took.Round(time.Millisecond), r.reason)
		switch r.class {
		case "vague":
			vague++
			if r.outcome != "refused" && r.outcome != "flagged" && r.outcome != "repeat" {
				through++
			}
		case "clear":
			clear++
			switch r.outcome {
			case "refused":
				refused++
			case "repeat":
				repeats++
			}
		}
	}
	t.Logf("model %s", ClarityModel)
	t.Logf("vague through: %d/%d", through, vague)
	t.Logf("clear refused: %d/%d", refused, clear)
	t.Logf("clear withdrawn as a repeat (counted apart from refused): %d/%d", repeats, clear)
	if len(secs) > 0 {
		sort.Float64s(secs)
		t.Logf("seconds min/median/max: %.1f / %.1f / %.1f", secs[0], secs[len(secs)/2], secs[len(secs)-1])
	}
}
