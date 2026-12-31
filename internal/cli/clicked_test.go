package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A click asks the server to go to the session, then brings the terminal up: its
// pane when that has an address, and the app when it hasn't or that fails.
func TestNotificationClicked(t *testing.T) {
	const url = "warp://session/0123456789abcdef0123456789abcdef"
	for name, tc := range map[string]struct {
		at   protocol.Front
		fail bool // the address can't be opened
		want [][]string
	}{
		"a pane":         {protocol.Front{URL: url, App: "com.example.Term"}, false, [][]string{{url}}},
		"a pane gone":    {protocol.Front{URL: url, App: "com.example.Term"}, true, [][]string{{url}, {"-b", "com.example.Term"}}},
		"only an app":    {protocol.Front{App: "com.example.Term"}, false, [][]string{{"-b", "com.example.Term"}}},
		"nothing to say": {protocol.Front{}, false, nil},
	} {
		var asked string
		was, wasOpen := call, openWith
		call = func(_ context.Context, op, caller string, args, out any) error {
			b, _ := json.Marshal(args)
			asked = op + " " + caller + " " + string(b)
			*out.(*protocol.Front) = tc.at
			return nil
		}
		var opened [][]string
		openWith = func(args ...string) error {
			opened = append(opened, args)
			if tc.fail && len(opened) == 1 {
				return errors.New("no")
			}
			return nil
		}
		var errOut bytes.Buffer
		code := NotificationClicked([]string{"ab12"}, &errOut)
		call, openWith = was, wasOpen
		if code != 0 || asked != `notification-clicked  {"id":"ab12"}` || !slices.EqualFunc(opened, tc.want, slices.Equal[[]string]) {
			t.Errorf("%s: %d, asked %q, opened %q, %s", name, code, asked, opened, errOut.String())
		}
	}
	if code := NotificationClicked(nil, &bytes.Buffer{}); code != 1 {
		t.Errorf("with no tab it gave %d", code)
	}
}
