package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandsSendsWhatWasAsked(t *testing.T) {
	calls := answering(t, "Saved", nil)
	var out, errOut bytes.Buffer
	if code := Commands([]string{"save", "--replace", "--name", "Release an episode", "npm run publish -- --episode {number}"}, &out, &errOut, inTab); code != 0 || out.String() != "Saved\n" {
		t.Fatalf("exit %d, %q, %q", code, out.String(), errOut.String())
	}
	var got commandsArgs
	if err := json.Unmarshal((*calls)[0].args, &got); err != nil {
		t.Fatal(err)
	}
	if got != (commandsArgs{Do: "save", Name: "Release an episode", Text: "npm run publish -- --episode {number}", Replace: true}) {
		t.Errorf("sent %+v", got)
	}
}

func TestCommandsRefuses(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "say list or save"},
		{[]string{"remove", "x"}, "it's list or save"},
		{[]string{"list", "x"}, "takes nothing"},
		{[]string{"save", "make demo"}, "needs a --name"},
		{[]string{"save", "--name"}, "needs something after it"},
		{[]string{"save", "--name", "Demo"}, "needs the command"},
		{[]string{"save", "--name", "Demo", "make", "demo"}, "in quotes"},
		{[]string{"save", "--force", "make demo"}, "don't know --force"},
		{[]string{"save", "--name", "Demo", "make\ndemo"}, "one line"},
	} {
		calls := answering(t, "", nil)
		var out, errOut bytes.Buffer
		if code := Commands(c.args, &out, &errOut, inTab); code != 2 || !strings.Contains(errOut.String(), c.want) || len(*calls) != 0 {
			t.Errorf("%q: exit %d, %q", c.args, code, errOut.String())
		}
	}
}
