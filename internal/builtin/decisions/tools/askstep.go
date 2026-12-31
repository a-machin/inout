package tools

import (
	"fmt"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// askStepRefusal is why a session can't ask for the step in askStep, "" when it
// can or doesn't. Only the person's yes in the pane gives it one, so it has to
// be a yes or no, and theirs to answer.
func askStepRefusal(in input, now threshold.Step) string {
	if !in.has("askStep") {
		return ""
	}
	step, ok := whole(in["askStep"])
	switch {
	case !ok || step < 2 || step > 4:
		return "decisions_add refused: askStep is the step you ask for: 2, 3 or 4."
	case step <= int(now):
		return fmt.Sprintf("decisions_add refused: this session is already on step %d (%s), so ask for a higher one.", int(now), threshold.Name(now))
	case in["kind"] != "go-ahead" || in["isTask"] == true:
		return "decisions_add refused: asking for a higher step is a go-ahead: yes first, no second."
	case in.has("section") && in["section"] != "needs-you":
		return "decisions_add refused: only the person can raise your step, so it stays in needs-you."
	}
	return ""
}

// AskStepYes is the option that raises the step, in the plugin's words, so the
// person sees what their yes does whatever the session wrote.
func AskStepYes(s threshold.Step) string {
	return fmt.Sprintf("Yes, put this session on step %d, %s", int(s), threshold.Name(s))
}

// nameAskStep gives d's two options the plugin's words.
func nameAskStep(d *store.Decision, now threshold.Step) {
	if d.AskStep == 0 {
		return
	}
	step := threshold.Step(d.AskStep)
	d.Options[0].Label = AskStepYes(step)
	d.Options[0].Changes = threshold.Allows(step) + " " + d.Options[0].Changes
	d.Options[1].Label = fmt.Sprintf("No, stay on step %d, %s", int(now), threshold.Name(now))
}

// asksForStep is why Claude can't settle d itself, as it asks for a higher
// step, "" when it doesn't.
func asksForStep(d *store.Decision, tool string) string {
	if d.AskStep == 0 {
		return ""
	}
	return fmt.Sprintf("%s refused: %s asks for a higher step, so only the person's answer in the pane settles it. Wait for that.", tool, d.ID)
}
