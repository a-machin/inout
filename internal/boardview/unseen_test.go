package boardview

import "testing"

func TestCleanSaysWhatWasHidden(t *testing.T) {
	if got := clean("hello\U000e0072\U000e0075"); got != "hello (2 hidden characters taken out)" {
		t.Errorf("%+q", got)
	}
}
