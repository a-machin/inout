package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func callAt(number int, at time.Time) *store.Decision {
	return &store.Decision{
		Version: 1, ID: "d" + string(rune('0'+number)), Number: number, Kind: "choice", Title: "Which thing",
		Section: "claudes-call", State: "sent", DecidedBy: "claude", Step: intp(2), Impact: "easy-to-undo",
		Options:        []store.Option{{ID: 1, Label: "Keep it"}, {ID: 2, Label: "Drop it"}},
		Recommendation: &store.Recommendation{Option: 1, Reason: "less to change"},
		Answer:         &store.Answer{Option: intp(1)},
		CreatedAt:      at.UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}

func TestCallsTool(t *testing.T) {
	h := newHarness(t)
	now := time.Now()
	a := callAt(1, now.Add(-2*time.Hour))
	a.Project, a.Tab = "garden", "3"
	b := callAt(2, now.Add(-time.Hour))
	b.AgreedAt = "2026-12-04T01:00:00.000Z"
	b.Tab = "4"
	c := callAt(3, now.Add(-30*time.Minute))
	c.Overruled, c.DecidedBy = true, ""
	c.Project = "garden"
	old := callAt(4, now.Add(-48*time.Hour))
	other := callAt(5, now.Add(-time.Minute))
	other.DecidedBy = ""
	h.write(a)
	h.write(b)
	h.write(c)
	h.write(old)
	h.write(other)
	when := func(d *store.Decision) string {
		ts, _ := time.Parse(time.RFC3339Nano, d.CreatedAt)
		return ts.Local().Format("2 Jan 15:04")
	}

	// Defaults: the last 24 hours, newest first, the overruled call included
	// (it is no longer marked Claude's, but stays listed as overruled).
	want := `d3 "Which thing" [garden]` + " option 1, Keep it · because less to change · impact easy-to-undo · step 2 · overruled · " + when(c) + "\n" +
		`d2 "Which thing" [tab 4]` + " option 1, Keep it · because less to change · impact easy-to-undo · step 2 · agreed · " + when(b) + "\n" +
		`d1 "Which thing" [garden · tab 3]` + " option 1, Keep it · because less to change · impact easy-to-undo · step 2 · not looked at · " + when(a)
	eq(t, "defaults", h.ok("decisions_calls", ""), want)
	eq(t, "one project", h.ok("decisions_calls", map[string]any{"project": "garden"}), strings.Split(want, "\n")[0]+"\n"+strings.Split(want, "\n")[2])
	eq(t, "limit", h.ok("decisions_calls", map[string]any{"limit": 1}), strings.Split(want, "\n")[0])
	eq(t, "limit clamps up", h.ok("decisions_calls", map[string]any{"limit": 0}), strings.Split(want, "\n")[0])
	eq(t, "limit clamps down", h.ok("decisions_calls", map[string]any{"limit": 9999}), want)
	long := h.ok("decisions_calls", map[string]any{"since": now.Add(-72 * time.Hour).UTC().Format(time.RFC3339)})
	eq(t, "an earlier since", strings.Count(long, "\n"), 3)

	// A decision with neither project nor tab has no brackets.
	c.Project, c.Tab = "", ""
	h.write(c)
	text := h.ok("decisions_calls", map[string]any{"since": now.Add(-40 * time.Minute).UTC().Format(time.RFC3339)})
	eq(t, "bare line", text, `d3 "Which thing"`+" option 1, Keep it · because less to change · impact easy-to-undo · step 2 · overruled · "+when(c))

	empty := now.Add(time.Hour).UTC().Format(time.RFC3339)
	text = h.ok("decisions_calls", map[string]any{"since": empty})
	st, _ := time.Parse(time.RFC3339, empty)
	eq(t, "empty", text, "No calls since "+st.Local().Format("2 Jan 15:04")+".")

	eq(t, "bad since", h.denied("decisions_calls", map[string]any{"since": "yesterday"}), "decisions_calls refused: since must be an ISO time, such as \"2026-12-04T09:00:00Z\".")
	eq(t, "since not text", h.denied("decisions_calls", map[string]any{"since": 5}), "decisions_calls refused: since must be an ISO time, such as \"2026-12-04T09:00:00Z\".")
	eq(t, "bad limit", h.denied("decisions_calls", map[string]any{"limit": "ten"}), "decisions_calls refused: limit must be a whole number from 1 to 200.")
	eq(t, "fraction limit", h.denied("decisions_calls", map[string]any{"limit": 1.5}), "decisions_calls refused: limit must be a whole number from 1 to 200.")
	eq(t, "bad project", h.denied("decisions_calls", map[string]any{"project": 3}), "decisions_calls refused: project must be text.")
}
