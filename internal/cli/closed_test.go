package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/timetext"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// answeringJSON stands in for the server, answering every call with reply
// (JSON) and recording what was asked.
func answeringJSON(t *testing.T, reply string) *[]called {
	t.Helper()
	var calls []called
	old := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		return json.Unmarshal([]byte(reply), out)
	}
	t.Cleanup(func() { call = old })
	return &calls
}

func TestTabReopen(t *testing.T) {
	for name, tc := range map[string]struct {
		args             []string
		reply            string
		wantArgs, stdout string
		stderr           string
	}{
		"newest": {[]string{"reopen"}, `{"id":"9c1e","existing":false}`, `{"index":0}`, "9c1e\n", ""},
		"by id":  {[]string{"reopen", "53da8ac9b83397df"}, `{"id":"9c1e","existing":false}`, `{"index":-1,"id":"53da8ac9b83397df"}`, "9c1e\n", ""},
		"by an id with no letters": {[]string{"reopen", "1234567890123456"}, `{"id":"9c1e","existing":false}`,
			`{"index":-1,"id":"1234567890123456"}`, "9c1e\n", ""},
		"numbered": {[]string{"reopen", "3"}, `{"id":"9c1e","existing":false}`, `{"index":3}`, "9c1e\n", ""},
		"already open": {[]string{"reopen"}, `{"id":"77aa","existing":true}`, `{"index":0}`, "77aa\n",
			"inout tab reopen: it is already open in another tab (its id is above), so nothing was reopened\n"},
		"folder gone": {[]string{"reopen"}, `{"id":"9c1e","existing":false,"moved":"/gone/dir"}`, `{"index":0}`, "9c1e\n",
			"inout tab reopen: /gone/dir has gone, so it opened in the home folder\n"},
		"folder gone, and which instead": {[]string{"reopen"}, `{"id":"9c1e","moved":"/gone/dir","folder":"/src/kiln"}`, `{"index":0}`, "9c1e\n",
			"inout tab reopen: /gone/dir has gone, so it opened in /src/kiln\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answeringJSON(t, tc.reply)
			var out, errOut bytes.Buffer
			if code := Tab(tc.args, &out, &errOut, inTab); code != 0 {
				t.Fatalf("exit %d, stderr %q", code, errOut.String())
			}
			if out.String() != tc.stdout || errOut.String() != tc.stderr {
				t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
			}
			if len(*calls) != 1 || (*calls)[0].op != "reopen-tab" || (*calls)[0].caller != "3" || string((*calls)[0].args) != tc.wantArgs {
				t.Fatalf("calls %+v", *calls)
			}
		})
	}
}

func TestTabReopenUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"not a number": {"reopen", "last"},
		"negative":     {"reopen", "-1"},
		"two numbers":  {"reopen", "1", "2"},
	} {
		calls := answeringJSON(t, `{}`)
		var out, errOut bytes.Buffer
		if code := Tab(args, &out, &errOut, inTab); code != 2 || len(*calls) != 0 ||
			!strings.Contains(errOut.String(), "usage: inout tab reopen [<n>|<id>]") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
}

// tab reopen --help and tab closed --help exit 0 with their usage, without
// calling the server, even outside an InOut tab.
func TestTabReopenAndClosedHelp(t *testing.T) {
	for _, args := range [][]string{{"reopen", "--help"}, {"reopen", "-h"}, {"reopen", "2", "--help"}, {"closed", "--help"}} {
		calls := answeringJSON(t, `{}`)
		var out, errOut bytes.Buffer
		if code := Tab(args, &out, &errOut, envOf(nil)); code != 0 || errOut.Len() != 0 || len(*calls) != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
		want := "usage: inout tab " + args[0]
		if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "inout tab closed") {
			t.Errorf("%v: help:\n%s", args, out.String())
		}
		for _, f := range tabUsages[args[0]].flags {
			if !strings.Contains(out.String(), f.label()) {
				t.Errorf("%v: help has no %q", args, f.label())
			}
		}
	}
	var out, errOut bytes.Buffer
	if code := Tab([]string{"--help"}, &out, &errOut, envOf(nil)); code != 0 ||
		!strings.Contains(out.String(), "inout tab reopen") || !strings.Contains(out.String(), "inout tab closed") {
		t.Fatalf("tab --help: exit %d, %q", code, out.String())
	}
}

func TestTabClosedLists(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	now := time.Now()
	today := now.Add(-time.Minute)
	if today.Day() != now.Day() {
		today = now
	}
	reply := `[{"id":"a","name":"deploy","emoji":"🔧","kind":"shell","cwd":"` + homeDir(t) + `/inout","at":` +
		itoa(today.UnixMilli()) + `,"reason":"closed from the window"},{"id":"b","name":"logs","kind":"shell","cwd":"/var/log","at":` +
		itoa(time.Date(2026, 1, 2, 8, 0, 0, 0, time.Local).UnixMilli()) + `}]`
	calls := answeringJSON(t, reply)
	var out, errOut bytes.Buffer
	if code := Tab([]string{"closed"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	want := "0  " + today.Format("15:04") + "  🔧 deploy  ~/inout  closed from the window\n" +
		"1  2 Jan 08:00  logs  /var/log\n"
	if out.String() != want {
		t.Fatalf("stdout\n%s\nwant\n%s", out.String(), want)
	}
	if len(*calls) != 1 || (*calls)[0].op != "closed-tabs" || string((*calls)[0].args) != "{}" {
		t.Fatalf("calls %+v", *calls)
	}

	// The clock is the one the settings give.
	t.Cleanup(func() { timetext.Use("24h") })
	if err := os.WriteFile(paths.Settings(), []byte(`{"clock": "12h"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Tab([]string{"closed"}, &out, &errOut, inTab); code != 0 || !strings.Contains(out.String(), "2 Jan 8:00am  logs") {
		t.Fatalf("exit %d, with a 12-hour clock\n%s", code, out.String())
	}
	if err := os.Remove(paths.Settings()); err != nil {
		t.Fatal(err)
	}

	// With --all, the ids to reopen by.
	calls = answeringJSON(t, reply)
	out.Reset()
	if code := Tab([]string{"closed", "--all"}, &out, &errOut, inTab); code != 0 ||
		!strings.HasPrefix(out.String(), "a  ") || !strings.Contains(out.String(), "\nb  2 Jan 08:00  logs") {
		t.Fatalf("--all: exit %d, %q", code, out.String())
	}
	if string((*calls)[0].args) != `{"all":true}` {
		t.Fatalf("calls %+v", *calls)
	}

	answeringJSON(t, `[]`)
	out.Reset()
	if code := Tab([]string{"closed"}, &out, &errOut, inTab); code != 0 || out.String() != "No closed tabs\n" {
		t.Fatalf("empty: exit %d, %q", code, out.String())
	}
}

func homeDir(t *testing.T) string {
	t.Helper()
	h, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
