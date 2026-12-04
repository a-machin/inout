package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/client"
)

// offerFile makes a file to offer, reached through a symlink, and returns
// the path to give and the path it really is.
func offerFile(t *testing.T) (given, real string) {
	t.Helper()
	dir := t.TempDir()
	real = filepath.Join(dir, "plan.md")
	if err := os.WriteFile(real, []byte("# plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, _ = filepath.EvalSymlinks(real)
	given = filepath.Join(dir, "link.md")
	if err := os.Symlink(real, given); err != nil {
		t.Fatal(err)
	}
	return given, real
}

// offering swaps in a server that takes the offer as "o1" and answers
// offer-result with each of results in turn (the last one again after),
// recording the calls.
func offering(t *testing.T, results ...string) *[]called {
	t.Helper()
	var calls []called
	old := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		p := out.(*string)
		switch op {
		case "offer":
			*p = "o1"
		case "offer-result":
			*p = results[0]
			if len(results) > 1 {
				results = results[1:]
			}
		}
		return nil
	}
	t.Cleanup(func() { call = old })
	return &calls
}

func TestOfferPrintsThePick(t *testing.T) {
	given, real := offerFile(t)
	calls := offering(t, "", "", "viewed")
	var out, errOut bytes.Buffer
	start := time.Now()
	if code := Offer([]string{given, "--line", "12"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != "viewed\n" || errOut.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	if d := time.Since(start); d < 400*time.Millisecond || d > 2*time.Second {
		t.Fatalf("two checks of nothing then the pick took %v: want a check every 250 ms", d)
	}
	c := *calls
	if len(c) != 4 || c[0].op != "offer" || c[0].caller != "3" {
		t.Fatalf("calls %+v", c)
	}
	var args struct {
		Path string `json:"path"`
		Line int    `json:"line"`
	}
	json.Unmarshal(c[0].args, &args)
	if args.Path != real || args.Line != 12 {
		t.Fatalf("offered %+v, want %s at 12", args, real)
	}
	if string(c[1].args) != `{"id":"o1"}` || c[1].op != "offer-result" {
		t.Fatalf("the check %+v", c[1])
	}
}

func TestOfferLineFlagForms(t *testing.T) {
	given, _ := offerFile(t)
	for _, args := range [][]string{{"--line", "7", given}, {given, "--line=7"}, {"-line", "7", given}} {
		calls := offering(t, "copied")
		var out, errOut bytes.Buffer
		if code := Offer(args, &out, &errOut, inTab); code != 0 {
			t.Fatalf("%q: exit %d, stderr %q", args, code, errOut.String())
		}
		if !bytes.Contains((*calls)[0].args, []byte(`"line":7`)) {
			t.Fatalf("%q offered %s", args, (*calls)[0].args)
		}
	}
}

func TestOfferStillWaiting(t *testing.T) {
	given, _ := offerFile(t)
	offering(t, "")
	env := envOf(map[string]string{"INOUT_TAB_ID": "3", "INOUT_OFFER_WAIT": "1"})
	var out, errOut bytes.Buffer
	start := time.Now()
	if code := Offer([]string{given}, &out, &errOut, env); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != "still waiting\n" || errOut.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	if d := time.Since(start); d < time.Second || d > 2*time.Second {
		t.Fatalf("waited %v, want 1 s", d)
	}
}

func TestOfferUsageErrors(t *testing.T) {
	given, _ := offerFile(t)
	for name, args := range map[string][]string{
		"no file": nil, "two files": {given, given}, "bad line": {given, "--line", "x"},
		"line no value": {given, "--line"}, "unknown flag": {given, "--float"},
	} {
		var out, errOut bytes.Buffer
		if code := Offer(args, &out, &errOut, inTab); code != 2 || out.Len() != 0 ||
			!strings.HasPrefix(errOut.String(), "inout offer: give one file: inout offer <file> [--line N]\nusage: inout offer <file> [--line N]\n") ||
			!strings.Contains(errOut.String(), "--line N") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
}

func TestOfferFails(t *testing.T) {
	given, real := offerFile(t)
	missing := filepath.Join(filepath.Dir(given), "nope.md")
	for name, tc := range map[string]struct {
		args             []string
		env              map[string]string
		err              error
		wantOut, wantErr string
	}{
		"missing":  {[]string{missing}, map[string]string{"INOUT_TAB_ID": "3"}, nil, "", "inout offer: no file at " + missing + "\n"},
		"a folder": {[]string{filepath.Dir(given)}, map[string]string{"INOUT_TAB_ID": "3"}, nil, "", "inout offer: no file at " + filepath.Dir(given) + "\n"},
		"no tab": {[]string{given}, map[string]string{}, nil, real + "\n",
			"inout offer: not running in an InOut tab, so it couldn't be offered: give the user the path above\n"},
		"floatterm tab": {[]string{given}, map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, real + "\n",
			"inout offer: not running in an InOut tab, so it couldn't be offered: give the user the path above\n"},
		"no server": {[]string{given}, map[string]string{"INOUT_TAB_ID": "3"}, fmt.Errorf("%w (dial)", client.ErrNoServer), real + "\n",
			"inout offer: InOut didn't take the offer: give the user the path above\n"},
		"server refused": {[]string{given}, map[string]string{"INOUT_TAB_ID": "3"}, errors.New("no such tab"), real + "\n",
			"inout offer: InOut didn't take the offer: give the user the path above\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "", tc.err)
			var out, errOut bytes.Buffer
			if code := Offer(tc.args, &out, &errOut, envOf(tc.env)); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if out.String() != tc.wantOut || errOut.String() != tc.wantErr {
				t.Fatalf("stdout %q, stderr %q; want %q, %q", out.String(), errOut.String(), tc.wantOut, tc.wantErr)
			}
			if tc.err == nil && len(*calls) != 0 {
				t.Fatalf("called the server: %+v", *calls)
			}
		})
	}
}
