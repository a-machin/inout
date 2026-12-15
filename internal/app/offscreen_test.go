package app

import "testing"

// offScreen skips a test of a surface the redesign took off the screen (the
// tab bar, Home, the top bar, the docked panel, the rail): its code stays
// until 3J deletes it, and 3J finds these tests by this helper.
func offScreen(t *testing.T, what string) {
	t.Helper()
	t.Skipf("%s is off the screen in the redesign; 3J deletes it", what)
}
