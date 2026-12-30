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
		"Still waiting for it to be approved.":      false,
	} {
		if got := (Post{Kind: "status", Text: text}).SaysSettled(); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if !(Post{Kind: "decision", Text: "Green."}).SaysSettled() || (Post{Kind: "decision", Text: "Settled", NeedsUser: true}).SaysSettled() {
		t.Error("a decision settles it, and one that needs the user doesn't")
	}
}
