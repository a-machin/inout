package app

import "testing"

// Shrinking to the strip with the Session block asking to close a session
// gives the keys to the list, not to the terminal, where the y that answers
// would be typed into the program.
func TestShrinkingWhileAskedToCloseKeepsKeysFromTheTerminal(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	h.m.Focus(BlockList)
	h.m.shell.session.AskClose(h.m, "k")
	wantFocus(t, h, BlockSession, "the close question")
	h.resize(130, 50)
	wantFocus(t, h, BlockList, "shrinking to 130 columns")
}
