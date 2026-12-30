package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// devAnswering swaps in a server that answers the dev calls with replies in
// turn, the last again after that.
func devAnswering(t *testing.T, err error, replies ...devReply) *[]called {
	t.Helper()
	var calls []called
	old, every := call, devPollEvery
	devPollEvery = time.Millisecond
	call = func(_ context.Context, op, caller string, args, out any) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		if err != nil {
			return err
		}
		*out.(*devReply) = replies[min(len(calls), len(replies))-1]
		return nil
	}
	t.Cleanup(func() { call, devPollEvery = old, every })
	return &calls
}

func TestDevStartWaitsUntilItsUp(t *testing.T) {
	calls := devAnswering(t, nil, devReply{"starting", "web is starting"}, devReply{"starting", "web is starting"}, devReply{"up", "web is up"})
	var out, errOut bytes.Buffer
	if code := Dev([]string{"start", "web"}, &out, &errOut, inTab); code != 0 || out.String() != "web is up\n" {
		t.Fatalf("exit %d, %q, %q", code, out.String(), errOut.String())
	}
	if len(*calls) != 3 || (*calls)[0].op != "dev-start" || (*calls)[1].op != "dev-get" || !strings.Contains(string((*calls)[0].args), `"cwd":"/`) {
		t.Errorf("calls %+v", *calls)
	}
}

func TestDevStartSaysWhenItDidntComeUp(t *testing.T) {
	devAnswering(t, nil, devReply{"starting", "web is starting"}, devReply{"stopped", "web has stopped: exit 1"})
	var out, errOut bytes.Buffer
	if code := Dev([]string{"start", "web"}, &out, &errOut, inTab); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "exit 1") {
		t.Errorf("stopped: exit %d, %q, %q", code, out.String(), errOut.String())
	}
	old := devUpWait
	devUpWait = 20 * time.Millisecond
	defer func() { devUpWait = old }()
	devAnswering(t, nil, devReply{"starting", "web is starting"})
	errOut.Reset()
	if code := Dev([]string{"start", "web"}, &out, &errOut, inTab); code != 1 || !strings.Contains(errOut.String(), "hasn't answered") {
		t.Errorf("still starting: exit %d, %q", code, errOut.String())
	}
}

func TestDevAddSendsTheServer(t *testing.T) {
	calls := devAnswering(t, nil, devReply{Text: "web is on the list"})
	var out, errOut bytes.Buffer
	if code := Dev([]string{"add", "web", "--port", "5173", "--folder=site", "--", "npm", "run", "dev", "--", "--open"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, %q", code, errOut.String())
	}
	if got := string((*calls)[0].args); !strings.Contains(got, `"entry":{"name":"web","command":["npm","run","dev","--","--open"],"folder":"site","port":5173}`) {
		t.Errorf("sent %s", got)
	}
}

func TestDevAddForEachWorktree(t *testing.T) {
	calls := devAnswering(t, nil, devReply{Text: "web is on the list"})
	var out, errOut bytes.Buffer
	if code := Dev([]string{"add", "web", "--per-worktree", "--port", "5173", "--", "npm", "run", "dev", "--", "--port", "{port}"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, %q", code, errOut.String())
	}
	if got := string((*calls)[0].args); !strings.Contains(got, `"port":5173,"perWorktree":true}`) || !strings.Contains(got, `"{port}"`) {
		t.Errorf("sent %s", got)
	}
}

func TestDevRefuses(t *testing.T) {
	for _, args := range [][]string{{"start"}, {"start", "web", "api"}, {"list", "web"}, {"run", "web"}, {"add", "web"}, {"add", "web", "npm", "run"},
		{"add", "web", "--port", "x", "--", "a"}, {"add", "web", "--port", "--", "a"}, {"add", "Web Site", "--", "a"},
		{"add", "web", "--per-worktree", "--", "a"}, {"add", "web", "--port", "5173", "--", "a", "{port}"}} {
		calls := devAnswering(t, nil, devReply{})
		var out, errOut bytes.Buffer
		if code := Dev(args, &out, &errOut, inTab); code != 2 || len(*calls) != 0 {
			t.Errorf("%q: exit %d, %d calls, %q", args, code, len(*calls), errOut.String())
		}
	}
	devAnswering(t, errors.New("the user said no, so nothing was changed"))
	var out, errOut bytes.Buffer
	if code := Dev([]string{"stop", "web"}, &out, &errOut, inTab); code != 1 || !strings.Contains(errOut.String(), "the user said no") {
		t.Errorf("exit %d, %q", code, errOut.String())
	}
	if code := Dev(nil, &out, &errOut, envOf(nil)); code != 1 {
		t.Errorf("outside a tab: exit %d", code)
	}
}
