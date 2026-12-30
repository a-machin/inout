package work

import "testing"

func TestAReplyThatSaysItsSettled(t *testing.T) {
	for text, want := range map[string]bool{
		"Settled: the button is green.":             true,
		"A answered this in the pane. Going ahead.": true,
		"This no longer matters, the page went.":    true,
		"A said yes":                                true,
		"I'll ask A.":                               false,
		"It isn't settled yet.":                     false,
		"Once that's decided I'll start.":           false,
		"Is this settled?":                          false,
		"It's sorted.":                              true,
		"Approved in the pane by A.":                true,
		"Sorted the tests. The colour is A's call.": false,
		"1C's PR is approved.":                      false,
		"The tests pass. It's settled we use Go.":   false,
		"Still waiting for it to be approved.":      false,
	} {
		if got := (Post{Kind: "status", Text: text}).SaysSettled(); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	for text, want := range map[string]bool{
		"Green.":                                   true,
		"Decision: ask the user tomorrow.":         false,
		"We'll leave this one for later.":          false,
		"Green, not blue.":                         true,
		"Decision: ship it when CI is green.":      true,
		"We go down to two retries.":               true,
		"Use the lockfile until the next one.":     true,
		"Don't ask for a password there.":          true,
		"I'll check with the user first.":          false,
		"I'll ask in the pane.":                    false,
		"The user hasn't answered yet.":            false,
		"The user needs to decide this.":           false,
		"On hold until the user is back.":          false,
		"Can't be decided until the user answers.": false,
		"I can't decide this without the user.":    false,
		"We'll use Go 1.24 or later.":              true,
		"Allow up to a minute.":                    true,
		"Leaving this open for now.":               false,
		"No decision so far.":                      false,
		"Deferred to the next release.":            false,
		"It's up to A.":                            false,
		"Not decided yet.":                         false,
		"Decision: green. Blue can come later.":    true,
	} {
		if got := (Post{Kind: "decision", Text: text}).SaysSettled(); got != want {
			t.Errorf("decision %q: %v", text, got)
		}
	}
	if !(Post{Kind: "decision", Text: "Green."}).SaysSettled() || (Post{Kind: "decision", Text: "Settled", NeedsUser: true}).SaysSettled() {
		t.Error("a decision settles it, and one that needs the user doesn't")
	}
}
