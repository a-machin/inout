package tools

import (
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

func groupOf(d *store.Decision) string {
	if d.Group == "" {
		return "Other"
	}
	return d.Group
}

// line is one decision as decisions_list shows it.
func line(d *store.Decision) string {
	group := "[" + groupOf(d) + "]"
	switch d.State {
	case "ready":
		return fmt.Sprintf("%s %s answered, read it with decisions_get: %s.", d.ID, group, d.Title)
	case "parked":
		reason := d.ParkedReason
		if reason == "" {
			reason = "no reason given"
		}
		return fmt.Sprintf("%s %s parked (%s): %s.", d.ID, group, reason, d.Title)
	}
	options := ""
	if len(d.Options) > 0 {
		numbered := make([]string, len(d.Options))
		for i, o := range d.Options {
			numbered[i] = fmt.Sprintf("%d %s", o.ID, o.Label)
		}
		options = " Options: " + strings.Join(numbered, ", ") + "."
	}
	recommended := ""
	if d.Recommendation != nil {
		recommended = fmt.Sprintf(" Recommended: %d.", d.Recommendation.Option)
	}
	reopened := ""
	if d.ReopenedBy != nil {
		reopened = " Reopened because " + d.ReopenedBy.ID + " changed."
	}
	kind := " " + d.Kind
	if d.IsTask {
		kind = " for the person to do"
	} else if d.Kind == "choice" {
		kind = ""
	}
	return fmt.Sprintf("%s %s %s%s: %s.%s%s%s", d.ID, group, d.State, kind, d.Title, options, recommended, reopened)
}

// stepLine tells Claude its step, and whose it is.
func (c *call) stepLine() string {
	who, s := "project", c.step()
	if c.env.Steps != nil && c.env.Steps.Own(c.req.Tab) {
		who = "session"
	}
	return fmt.Sprintf("This %s is on step %d, %s. %s", who, int(s), threshold.Name(s), threshold.AllowsYou(s))
}

// list is the session's decisions still open, answered but not read, or
// parked, after the project's step.
func (c *call) list() (string, bool) {
	decisions, err := c.mine()
	if err != nil {
		return c.failed(err)
	}
	text := listText(decisions)
	if !c.env.NoStep {
		text = c.stepLine() + "\n" + text
	}
	return text, false
}

func listText(decisions []*store.Decision) string {
	var needsYou, ready, parked []*store.Decision
	folded := []struct {
		section, name string
		ids           []string
	}{
		{"claudes-call", "Claude's call", nil},
		{"already-decided", "Already decided", nil},
	}
	count := 0
	for _, d := range decisions {
		switch {
		case contains(waiting, d.State) && d.Section == "needs-you":
			needsYou = append(needsYou, d)
		case contains(waiting, d.State):
			for i := range folded {
				if d.Section == folded[i].section {
					folded[i].ids = append(folded[i].ids, d.ID)
					count++
				}
			}
			continue
		case d.State == "ready" && d.HeldFor == nil && d.ToldAt == "":
			ready = append(ready, d)
		case d.State == "parked":
			parked = append(parked, d)
		default:
			continue
		}
		count++
	}
	if count == 0 {
		return "No open decisions in the pane."
	}
	var parts []string
	if len(needsYou) > 0 {
		parts = append(parts, fmt.Sprintf("%d waiting for the person", len(needsYou)))
	}
	if len(ready) > 0 {
		parts = append(parts, fmt.Sprintf("%d answered but not sent", len(ready)))
	}
	if len(parked) > 0 {
		parts = append(parts, fmt.Sprintf("%d parked", len(parked)))
	}
	head := "Nothing is waiting for the person."
	if len(parts) > 0 {
		head = "Decisions in the pane: " + strings.Join(parts, ", ") + "."
	}
	out := []string{head}
	for _, group := range [][]*store.Decision{needsYou, ready, parked} {
		for _, d := range group {
			out = append(out, line(d))
		}
	}
	for _, f := range folded {
		if len(f.ids) > 0 {
			out = append(out, fmt.Sprintf("%s (%d, not waiting for the person, they can overrule): %s.", f.name, len(f.ids), strings.Join(f.ids, ", ")))
		}
	}
	return strings.Join(out, "\n")
}
