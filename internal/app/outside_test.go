package app

import (
	"errors"
	"testing"
)

// No test reaches what belongs to whoever runs it: their clipboard, or the
// system's opener. One that means to test either puts its own in.
func init() {
	systemCopy = func(string) error { return nil }
	systemPaste = func() (string, error) { return "", nil }
	openTarget = func(string, bool) error { return errors.New("tests open nothing") }
}

// A window with no clipboard of its own has the system's, as the mouse tests'
// windows did when one of them wrote over the clipboard of the person at the
// Mac.
func TestAWindowsClipboardIsntTheRealOne(t *testing.T) {
	real, copied := systemCopy, ""
	systemCopy = func(text string) error { copied = text; return nil }
	defer func() { systemCopy = real }()
	m := New(newFake(), Options{Settings: testSettings(t)})
	m.copyText("words", func(error) {})
	if m.copier.run(); copied != "words" {
		t.Fatalf("copied %q: the window went round systemCopy", copied)
	}
}
