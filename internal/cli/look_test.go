package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/client"
)

// answering swaps in a server that answers each call with reply and err,
// and records the calls.
func answering(t *testing.T, reply string, err error) *[]called {
	t.Helper()
	var calls []called
	old := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		if err != nil {
			return err
		}
		if p, ok := out.(*string); ok {
			*p = reply
		}
		return nil
	}
	t.Cleanup(func() { call = old })
	return &calls
}

var inTab = envOf(map[string]string{"INOUT_TAB_ID": "3"})

func TestLookPrintsTheAnswer(t *testing.T) {
	calls := answering(t, "flagged", nil)
	var out, errOut bytes.Buffer
	if code := Look([]string{"Needs", "your OK", `"to push"`}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != "flagged\n" || errOut.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	if len(*calls) != 1 || (*calls)[0].op != "look" || (*calls)[0].caller != "3" ||
		string((*calls)[0].args) != `{"text":"Needs your OK \"to push\""}` {
		t.Fatalf("calls %+v", *calls)
	}
}

func TestLookUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{"no text": nil, "blank": {" ", "\n"}, "controls": {"\x1b", "\x00\u200b"}} {
		var out, errOut bytes.Buffer
		if code := Look(args, &out, &errOut, inTab); code != 2 || out.Len() != 0 ||
			!strings.HasPrefix(errOut.String(), "inout look: give a line: inout look \"<what it is>\"\nusage: inout look ") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
}

func TestLookFails(t *testing.T) {
	const (
		notInTab = "inout look: not running in an InOut tab, so there's no tab to light up: say it in your reply\n"
		notTaken = "inout look: InOut didn't take it: say it in your reply\n"
	)
	for name, tc := range map[string]struct {
		args []string
		env  map[string]string
		err  error
		want string
	}{
		"no tab":         {[]string{"hi"}, map[string]string{}, nil, notInTab},
		"floatterm tab":  {[]string{"hi"}, map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, notInTab},
		"no server":      {[]string{"hi"}, map[string]string{"INOUT_TAB_ID": "3"}, fmt.Errorf("%w (dial)", client.ErrNoServer), notTaken},
		"server refused": {[]string{"hi"}, map[string]string{"INOUT_TAB_ID": "3"}, errors.New("no such tab"), notTaken},
		"two InOuts":     {[]string{"hi"}, map[string]string{"INOUT_TAB_ID": "3"}, fmt.Errorf("%w. HOME is for another", client.ErrTwoInOuts), "inout look: " + client.ErrTwoInOuts.Error() + ". HOME is for another\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "", tc.err)
			var out, errOut bytes.Buffer
			if code := Look(tc.args, &out, &errOut, envOf(tc.env)); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if errOut.String() != tc.want || out.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q, want %q", out.String(), errOut.String(), tc.want)
			}
			if tc.err == nil && len(*calls) != 0 {
				t.Fatalf("called the server: %+v", *calls)
			}
		})
	}
}

// A server that doesn't answer is given up on after lookWait.
func TestLookGivesUp(t *testing.T) {
	old, oldWait := call, lookWait
	lookWait = 100 * time.Millisecond
	var waited time.Duration
	call = func(ctx context.Context, op, caller string, args, out any) error {
		start := time.Now()
		<-ctx.Done()
		waited = time.Since(start)
		return ctx.Err()
	}
	t.Cleanup(func() { call, lookWait = old, oldWait })
	var out, errOut bytes.Buffer
	if code := Look([]string{"hi"}, &out, &errOut, inTab); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if errOut.String() != "inout look: InOut didn't take it: say it in your reply\n" || waited > 2*time.Second {
		t.Fatalf("stderr %q after %v", errOut.String(), waited)
	}
	if oldWait != 3*time.Second {
		t.Fatalf("look waits %v for the server, want 3s", oldWait)
	}
}

// inout look --clear puts the tab's flag out; an empty line still doesn't,
// as that is more likely a mistake in the command.
func TestLookClear(t *testing.T) {
	calls := answering(t, "cleared", nil)
	var out, errOut bytes.Buffer
	if code := Look([]string{"--clear"}, &out, &errOut, inTab); code != 0 || out.String() != "cleared\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
	if len(*calls) != 1 || string((*calls)[0].args) != `{"text":""}` {
		t.Fatalf("calls %+v", *calls)
	}
}

// What the server says against a clear is passed on: the session has to know
// that the flag isn't its own.
func TestLookClearRefused(t *testing.T) {
	answering(t, "", errors.New("a main agent raised this flag"))
	var out, errOut bytes.Buffer
	if code := Look([]string{"--clear"}, &out, &errOut, inTab); code != 1 || errOut.String() != "inout look: the flag isn't cleared: a main agent raised this flag\n" {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	errOut.Reset()
	calls := answering(t, "flagged", nil)
	for _, args := range [][]string{{"--clear", "settled"}, {"settled", "--clear"}, {"--clear settled"}} {
		if code := Look(args, &out, &errOut, inTab); code != 2 || len(*calls) != 0 {
			t.Fatalf("%q: exit %d, calls %+v", args, code, *calls)
		}
	}
}
