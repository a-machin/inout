package wheelstep

import "testing"

func TestLines(t *testing.T) {
	t.Cleanup(func() { Use(nil) })
	if Lines() != 3 {
		t.Errorf("%d until it's set", Lines())
	}
	n := 7
	Use(func() int { return n })
	if Lines() != 7 {
		t.Errorf("%d", Lines())
	}
	if n = 0; Lines() != 3 {
		t.Errorf("%d for none", Lines())
	}
}
