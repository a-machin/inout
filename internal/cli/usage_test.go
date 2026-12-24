package cli

import (
	"strings"
	"testing"
)

// With nothing to pass on it asks the server nothing, and never fails the
// status line it's run from.
func TestUsageWithNothingToPassOn(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir()) // so there's no server to reach
	for _, in := range []string{"", "soup", "[]", `{}`, `{"rate_limits":null}`, `{"rate_limits":{"five_hour":{"used_percentage":12}}}`,
		`{"rate_limits":{"seven_day":{"used_percentage":85}}}`, `{"rate_limits":{"seven_day":{"used_percentage":85,"resets_at":1798570800}}}`} {
		if code := Usage(strings.NewReader(in)); code != 0 {
			t.Errorf("%q gave %d", in, code)
		}
	}
}
