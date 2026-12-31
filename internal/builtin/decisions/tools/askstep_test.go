package tools

import (
	"strings"
	"testing"
)

const askJSON = `{"kind":"go-ahead","impact":"easy-to-undo","title":"Let this session decide more by itself","scenario":"Each small choice waits for you, so the tidy-up stops six times an hour.","checked":"Counted the choices that waited today: eleven.","ifNothing":"The tidy-up keeps stopping until you come back.","askStep":3,
"options":[{"label":"Yes, step 3","changes":"I take my own calls on anything not hard to undo","pros":["Fewer stops"],"cons":["You see them after"]},{"label":"No","changes":"I carry on asking","pros":["You see each"],"cons":["It stops"],"whyNot":"It keeps stopping"}],
"recommendation":{"option":1,"reason":"They are all small"}}`

// A session can ask for a higher step. It is always the person's to answer, in
// the pane.
func TestASessionAsksForAHigherStep(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	if err := h.steps.SetTab("t1", 2); err != nil {
		t.Fatal(err)
	}
	eq(t, "added", h.ok("decisions_add", obj(t, askJSON)), "Added d1 to the pane. 1 open.")
	d := h.one("d1")
	eq(t, "asks for", d.AskStep, 3)
	eq(t, "section", d.Section, "needs-you")
	// The plugin says what a yes does, whatever the session wrote.
	eq(t, "yes", d.Options[0].Label, "Yes, put this session on step 3, All but what's hard to undo")
	eq(t, "no", d.Options[1].Label, "No, stay on step 2, The easy ones")
	eq(t, "what yes does", d.Options[0].Changes, "Claude takes its own calls on anything else. I take my own calls on anything not hard to undo")

	for tool, args := range map[string]map[string]any{
		"decisions_answer":  {"id": "d1", "option": 1, "quote": "yes"},
		"decisions_outcome": {"id": "d1", "did": "Moved to step 3"},
		"decisions_update":  {"id": "d1", "summary": "Mine", "section": "claudes-call"},
	} {
		h.denied(tool, args)
	}
	eq(t, "state", h.one("d1").State, "open")
	eq(t, "step", int(h.steps.For("t1", "pantry")), 2)
}

func TestAskingForAStepIsRefusedWhenItCantBeOne(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	for name, c := range map[string]struct {
		field string
		value any
		says  string
	}{
		"not higher":      {"askStep", 2, "already on step 2"},
		"no such step":    {"askStep", 5, "3 or 4"},
		"not a number":    {"askStep", "auto", "3 or 4"},
		"not a go-ahead":  {"kind", "choice", "go-ahead"},
		"its own to take": {"section", "claudes-call", "needs-you"},
	} {
		if got := h.denied("decisions_add", with(obj(t, askJSON), c.field, c.value)); !strings.Contains(got, c.says) {
			t.Errorf("%s: %s", name, got)
		}
	}
}
