package side

import (
	"testing"
	"time"
)

// It's said in a paragraph of its own, so it doesn't end up in a block of code.
func TestAViewSaysWhatWasHidden(t *testing.T) {
	v, err := New("Plan\u200b", "hello\U000e0072\n```\nx\n```", Markdown, time.Now())
	if err != nil || v.Title != "Plan (1 hidden character taken out)" || v.Text != "hello\n```\nx\n```\n\n(1 hidden character taken out)" {
		t.Errorf("%+q, %+q, %v", v.Title, v.Text, err)
	}
}
