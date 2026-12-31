package notesview

import "testing"

// A character in the notes that doesn't show has a mark, in a place of its own, and
// the emoji and words written with one are as they were.
func TestHiddenCharactersAreMarked(t *testing.T) {
	line := []rune("hi\U000e0072\U000e0075!")
	gs := layout(line, 40)
	var drawn string
	for _, g := range gs {
		drawn += g.text
	}
	if drawn != "hi\ufffd\ufffd!" || len(gs) != 5 || gs[4].from != 4 {
		t.Errorf("drawn as %+q, in %d", drawn, len(gs))
	}
	for _, s := range []string{"\U0001f468\u200d\U0001f373", "\U0001f600\ufe0f", "\u0645\u06cc\u200c\u0634"} {
		drawn = ""
		for _, g := range layout([]rune(s), 40) {
			drawn += g.text
		}
		if drawn != s {
			t.Errorf("%+q is drawn as %+q", s, drawn)
		}
	}
	// One that needn't be there doesn't stop the rest being marked.
	if got := layout([]rune("\U0001f600\ufe0fa\U000e0072"), 40); got[len(got)-1].text != "\ufffd" {
		t.Errorf("the last is %+q", got[len(got)-1].text)
	}
}
