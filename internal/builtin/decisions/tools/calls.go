package tools

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

const callsRefused = "decisions_calls refused: "

// isoTime reads an ISO time, with or without a zone (without one it is UTC).
func isoTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// shown is a time as the user sees it, in local time: "4 Dec 14:02".
func shown(t time.Time) string { return t.Local().Format("2 Jan 15:04") }

// callLine is one call: the decision, where it came from, the option taken
// and why, and whether the user has agreed or overruled. namesRepo is whether its number
// alone doesn't say which it is.
func callLine(l store.Located, namesRepo bool) string {
	d := l.Decision
	var where []string
	if d.Project != "" {
		where = append(where, d.Project)
	}
	if d.Tab != "" {
		where = append(where, "tab "+d.Tab)
	}
	out := d.ID
	if namesRepo {
		out += " in " + l.Repo
	}
	if d.Title != "" {
		out += fmt.Sprintf(" %q", d.Title)
	}
	if len(where) > 0 {
		out += " [" + strings.Join(where, " · ") + "]"
	}
	parts := []string{""}
	if d.Answer != nil && d.Answer.Option != nil {
		label := ""
		for _, o := range d.Options {
			if o.ID == *d.Answer.Option {
				label = o.Label
			}
		}
		parts[0] = fmt.Sprintf("option %d, %s", *d.Answer.Option, label)
	} else if d.Answer != nil {
		parts[0] = d.Answer.InBrief()
	}
	if d.Recommendation != nil && d.Recommendation.Reason != "" {
		parts = append(parts, "because "+d.Recommendation.Reason)
	}
	parts = append(parts, "impact "+d.Impact)
	if d.Step != nil {
		parts = append(parts, fmt.Sprintf("step %d", *d.Step))
	}
	switch {
	case d.Overruled:
		parts = append(parts, "overruled")
	case d.AgreedAt != "":
		parts = append(parts, "agreed")
	default:
		parts = append(parts, "not looked at")
	}
	parts = append(parts, shown(calls.TakenAt(d)))
	return out + " " + strings.Join(parts, " · ")
}

// calls lists the decisions taken as Claude's call since a time, across every
// repository, newest first.
func (c *call) calls() (string, bool) {
	since := time.Now().Add(-24 * time.Hour)
	if c.in.has("since") {
		s, _ := c.in["since"].(string)
		t, ok := isoTime(strings.TrimSpace(s))
		if !ok {
			return callsRefused + "since must be an ISO time, such as \"2026-12-04T09:00:00Z\".", true
		}
		since = t
	}
	project := ""
	if c.in.has("project") && c.in["project"] != nil {
		p, ok := c.in["project"].(string)
		if !ok {
			return callsRefused + "project must be text.", true
		}
		project = strings.TrimSpace(p)
	}
	limit := 50
	if c.in.has("limit") {
		n, ok := whole(c.in["limit"])
		if !ok {
			return callsRefused + "limit must be a whole number from 1 to 200.", true
		}
		limit = min(max(n, 1), 200)
	}
	var every []store.Located
	if c.env.Every != nil {
		var err error
		if every, err = c.env.Every(); err != nil {
			return c.failed(err)
		}
	}
	found := calls.Since(every, since, project)
	if len(found) == 0 {
		return "No calls since " + shown(since) + ".", false
	}
	if len(found) > limit {
		found = found[:limit]
	}
	repos := map[string]string{} // where each number is, "" for more than one
	for _, l := range found {
		if at, ok := repos[l.Decision.ID]; ok && at != l.Repo {
			repos[l.Decision.ID] = ""
		} else {
			repos[l.Decision.ID] = l.Repo
		}
	}
	lines := make([]string, len(found))
	for i, l := range found {
		lines[i] = callLine(l, repos[l.Decision.ID] != filepath.Base(c.st.Dir()) || c.st.Shares(l.Decision.ID, c.req.Session))
	}
	return strings.Join(lines, "\n"), false
}
