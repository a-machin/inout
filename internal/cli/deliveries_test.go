package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

func TestDeliveriesAckWent(t *testing.T) {
	calls := answering(t, "", nil)
	var out, errOut bytes.Buffer
	if code := Deliveries([]string{"ack", "--plugin", "decisions", "--went", "a"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if len(*calls) != 1 || (*calls)[0].op != "deliveries-ack" || (*calls)[0].caller != "3" ||
		string((*calls)[0].args) != `{"id":"a","plugin":"decisions","went":true}` {
		t.Fatalf("calls %+v", *calls)
	}
}

func TestDeliveriesAckBack(t *testing.T) {
	calls := answering(t, "", nil)
	var out, errOut bytes.Buffer
	if code := Deliveries([]string{"ack", "--plugin", "decisions", "--back", "a"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if len(*calls) != 1 || string((*calls)[0].args) != `{"id":"a","plugin":"decisions","went":false}` {
		t.Fatalf("calls %+v", *calls)
	}
}

func TestDeliveriesAckNeedsEverything(t *testing.T) {
	calls := answering(t, "", nil)
	for _, args := range [][]string{
		{"ack", "--went", "a"},
		{"ack", "--plugin", "decisions", "a"},
		{"ack", "--plugin", "decisions", "--went", "--back", "a"},
		{"ack", "--plugin", "decisions", "--went"},
	} {
		var out, errOut bytes.Buffer
		if code := Deliveries(args, &out, &errOut, inTab); code != 2 {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("calls %+v", *calls)
	}
}

func TestDeliveriesAckRefused(t *testing.T) {
	answering(t, "", errors.New("no delivery a from decisions is waiting for 3"))
	var out, errOut bytes.Buffer
	if code := Deliveries([]string{"ack", "--plugin", "decisions", "--went", "a"}, &out, &errOut, inTab); code != 1 ||
		!strings.Contains(errOut.String(), "no delivery a") {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
}

func TestDeliveriesNeedsATab(t *testing.T) {
	calls := answering(t, "", nil)
	for _, args := range [][]string{
		{"ack", "--plugin", "decisions", "--went", "a"},
		{"watch", "--session", "s"},
	} {
		var out, errOut bytes.Buffer
		if code := Deliveries(args, &out, &errOut, envOf(nil)); code != 1 || !strings.Contains(errOut.String(), "InOut tab") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("calls %+v", *calls)
	}
}

// watching swaps in a watch that sends msgs to each, then returns err.
func watching(t *testing.T, msgs []protocol.Message, err error) *[]called {
	t.Helper()
	var calls []called
	old := watch
	watch = func(ctx context.Context, caller, op string, args any, each func(protocol.Message) error) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		for _, m := range msgs {
			if e := each(m); e != nil {
				return e
			}
		}
		return err
	}
	t.Cleanup(func() { watch = old })
	return &calls
}

func TestDeliveriesWatchPrintsLines(t *testing.T) {
	calls := watching(t, []protocol.Message{
		{Type: "watching"},
		{Type: "delivery", Data: json.RawMessage(`{"id":"a","plugin":"decisions","text":"x"}`)},
	}, nil)
	var out, errOut bytes.Buffer
	if code := Deliveries([]string{"watch", "--session", "s1"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != `{"id":"a","plugin":"decisions","text":"x"}`+"\n" || errOut.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	if len(*calls) != 1 || (*calls)[0].op != "deliveries-watch" || (*calls)[0].caller != "3" ||
		string((*calls)[0].args) != `{"session":"s1"}` {
		t.Fatalf("calls %+v", *calls)
	}
}

func TestDeliveriesWatchExitCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
		said string
	}{
		"going away":  {nil, 0, ""},
		"replaced":    {&client.WatchError{Text: "replaced by a newer watcher"}, 3, "replaced by a newer watcher"},
		"not current": {&client.WatchError{Text: "not current: session s isn't the one running in 3"}, 4, "not current: session s"},
		"refused":     {&client.WatchError{Text: "give a session"}, 1, "give a session"},
		"no server":   {client.ErrNoServer, 1, "no InOut server"},
	} {
		watching(t, nil, tc.err)
		var out, errOut bytes.Buffer
		if code := Deliveries([]string{"watch", "--session", "s"}, &out, &errOut, inTab); code != tc.code ||
			!strings.Contains(errOut.String(), tc.said) || out.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out.String(), errOut.String())
		}
	}
}

func TestDeliveriesWatchNeedsASession(t *testing.T) {
	calls := watching(t, nil, nil)
	var out, errOut bytes.Buffer
	if code := Deliveries([]string{"watch"}, &out, &errOut, inTab); code != 2 || len(*calls) != 0 {
		t.Fatalf("exit %d, stderr %q, calls %v", code, errOut.String(), *calls)
	}
}

func TestDeliveriesHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"watch", "--help"}, {"ack", "-h"}} {
		var out, errOut bytes.Buffer
		if code := Deliveries(args, &out, &errOut, envOf(nil)); code != 0 || !strings.HasPrefix(out.String(), "usage: inout deliveries") {
			t.Errorf("%v: exit %d, %q", args, code, out.String())
		}
	}
	var out, errOut bytes.Buffer
	Deliveries([]string{"watch", "--help"}, &out, &errOut, envOf(nil))
	for _, want := range []string{"exit 0", "exit 3", "exit 4", "exit 1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("watch help lacks %q", want)
		}
	}
}

func TestDeliveriesClaim(t *testing.T) {
	args := []string{"claim", "--session", "s1", "--plugin", "decisions", "--token", "k", "a"}
	for reply, want := range map[string]struct {
		code int
		out  string
	}{
		`{"claimed":true,"text":"x"}`:                {0, `{"claimed":true,"text":"x"}` + "\n"},
		`{"claimed":true,"text":"x","changed":true}`: {0, `{"claimed":true,"text":"x","changed":true}` + "\n"},
		`{"claimed":false}`:                          {3, ""},
	} {
		calls := answeringJSON(t, reply)
		var out, errOut bytes.Buffer
		if code := Deliveries(args, &out, &errOut, inTab); code != want.code || out.String() != want.out {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", reply, code, out.String(), errOut.String())
		}
		if len(*calls) != 1 || (*calls)[0].op != "deliveries-claim" || string((*calls)[0].args) != `{"session":"s1","plugin":"decisions","id":"a","token":"k"}` {
			t.Errorf("calls %+v", *calls)
		}
	}
	answering(t, "", errors.New("InOut didn't answer"))
	var out, errOut bytes.Buffer
	if code := Deliveries(args, &out, &errOut, inTab); code != 1 {
		t.Errorf("no answer: exit %d", code)
	}
	for _, args := range [][]string{args[:7], args[2:], {"claim", "--session", "s1", "--plugin", "decisions", "a"}, append(slices.Clone(args), "b")} {
		args[0] = "claim"
		if code := Deliveries(args, &out, &errOut, inTab); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestDeliveriesWatchSaysItClaims(t *testing.T) {
	calls := watching(t, nil, nil)
	var out, errOut bytes.Buffer
	Deliveries([]string{"watch", "--session", "s1", "--claims"}, &out, &errOut, inTab)
	if len(*calls) != 1 || string((*calls)[0].args) != `{"session":"s1","claims":true}` {
		t.Fatalf("calls %+v, stderr %q", *calls, errOut.String())
	}
}

func TestDeliveriesAckNamesItsClaim(t *testing.T) {
	calls := answering(t, "", nil)
	var out, errOut bytes.Buffer
	Deliveries([]string{"ack", "--plugin", "decisions", "--token", "k", "--went", "a"}, &out, &errOut, inTab)
	if len(*calls) != 1 || string((*calls)[0].args) != `{"id":"a","plugin":"decisions","went":true,"token":"k"}` {
		t.Fatalf("calls %+v, stderr %q", *calls, errOut.String())
	}
}
