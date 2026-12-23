package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestReportSendsWhatItWasGiven(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"working"}, `{"state":"working","message":"","session":""}`},
		{[]string{"needs_you", "Run the", "tests?"}, `{"state":"needs_you","message":"Run the tests?","session":""}`},
		{[]string{"done", "--session", "s-1"}, `{"state":"done","message":"","session":"s-1"}`},
		{[]string{"--session=s-1", "error", "no network"}, `{"state":"error","message":"no network","session":"s-1"}`},
		{[]string{"--session", "s-1"}, `{"state":"","message":"","session":"s-1"}`},
		{[]string{"needs_you", "--", "--session is wrong"}, `{"state":"needs_you","message":"--session is wrong","session":""}`},
	} {
		calls := answering(t, "reported", nil)
		var out, errOut bytes.Buffer
		if code := Report(tc.args, &out, &errOut, inTab); code != 0 || out.String() != "reported\n" {
			t.Errorf("%q: exit %d, %q, %q", tc.args, code, out.String(), errOut.String())
			continue
		}
		if c := (*calls)[0]; c.op != "report" || c.caller != "3" || string(c.args) != tc.want {
			t.Errorf("%q sent %s %s %s", tc.args, c.op, c.caller, c.args)
		}
	}
}

func TestReportUsageErrors(t *testing.T) {
	calls := answering(t, "reported", nil)
	for _, args := range [][]string{nil, {"finished"}, {""}, {"--session"}, {"--session="}, {"done", "--sesion", "x"}} {
		var out, errOut bytes.Buffer
		if code := Report(args, &out, &errOut, inTab); code != 2 || !strings.Contains(errOut.String(), "usage: inout report ") {
			t.Errorf("%q: exit %d, %q", args, code, errOut.String())
		}
	}
	if len(*calls) != 0 {
		t.Errorf("the server was asked: %+v", *calls)
	}
}

func TestReportFailures(t *testing.T) {
	answering(t, "", errors.New("this is a Claude's tab"))
	var out, errOut bytes.Buffer
	if code := Report([]string{"done"}, &out, &errOut, inTab); code != 1 || errOut.String() != "inout report: this is a Claude's tab\n" {
		t.Errorf("exit %d, %q", code, errOut.String())
	}
	errOut.Reset()
	if code := Report([]string{"done"}, &out, &errOut, envOf(nil)); code != 1 || !strings.Contains(errOut.String(), "not running in an InOut tab") {
		t.Errorf("exit %d, %q", code, errOut.String())
	}
}
