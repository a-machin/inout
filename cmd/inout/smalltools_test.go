package main

import (
	"testing"

	"github.com/AaronMachin/inout/internal/toolrelay"
)

// The small program passes calls to the InOut whose tab it's in and looks no further,
// so a session set up for another InOut has the whole one, which refuses.
func TestWhichSessionsHaveTheSmallTools(t *testing.T) {
	for name, c := range map[string]struct {
		set  map[string]string
		want bool
	}{
		"in a tab":                 {nil, true},
		"in no tab":                {map[string]string{"INOUT_TAB_ID": ""}, false},
		"started by the small one": {map[string]string{toolrelay.WholeEnv: "1"}, false},
		"set up for another InOut": {map[string]string{"INOUT_CONFIG_DIR": "elsewhere"}, false},
		"with a home of its own":   {map[string]string{"HOME": "elsewhere", "INOUT_CONFIG_DIR": ""}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for k, v := range map[string]string{"INOUT_TAB_ID": "t1", "FLOATTERM_TAB_ID": "", toolrelay.WholeEnv: "",
				"INOUT_CONFIG_DIR": dir, "INOUT_STATE_DIR": "", "INOUT_SOCKET": dir + "/inout.sock"} {
				t.Setenv(k, v)
			}
			for k, v := range c.set {
				if v == "elsewhere" {
					v = t.TempDir()
				}
				t.Setenv(k, v)
			}
			if got := smallToolsDo(); got != c.want {
				t.Errorf("it's %v", got)
			}
		})
	}
}
