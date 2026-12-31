package settings

import (
	"slices"
	"testing"
)

func TestAtLine(t *testing.T) {
	for _, c := range []struct {
		program []string
		line    int
		want    []string
	}{
		{[]string{"/usr/bin/nvim", "-R"}, 12, []string{"/usr/bin/nvim", "-R", "+12"}},
		{[]string{"vi"}, 0, []string{"vi"}},
		{[]string{"code", "-w"}, 12, []string{"code", "-w"}},
		{[]string{"less"}, 12, []string{"less", "+12"}},
		{[]string{"hx"}, 12, []string{"hx"}},
	} {
		if got := AtLine(c.program, c.line); !slices.Equal(got, c.want) {
			t.Errorf("%v at %d is %v, want %v", c.program, c.line, got, c.want)
		}
	}
}
