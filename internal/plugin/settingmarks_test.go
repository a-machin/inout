package plugin

import (
	"strings"
	"testing"
)

func TestShownAndRunsAreForAText(t *testing.T) {
	for _, mark := range []string{"shown", "runs"} {
		for kind, want := range map[string]string{"text": "", "bool": mark + " is only for a text", "number": mark + " is only for a text"} {
			s := Setting{Key: "x", Title: "X", Type: kind, Shown: mark == "shown", Runs: mark == "runs"}
			if kind == "number" {
				s.Min, s.Max = 1, 5
			}
			err := s.checkType()
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s on a %s: %v", mark, kind, err)
			}
		}
	}
}
