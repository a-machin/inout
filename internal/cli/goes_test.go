package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestGoesSendsWhatWasAsked(t *testing.T) {
	calls := answering(t, "Started", nil)
	var out, errOut bytes.Buffer
	code := Goes([]string{"start", "--name", "Recipe filter", "--way", "A float", "--way=A page", "--size", "large", "--direction", "Not a search", "Filter", "the list"}, &out, &errOut, inTab)
	if code != 0 || out.String() != "Started\n" {
		t.Fatalf("exit %d, %q, %q", code, out.String(), errOut.String())
	}
	var got goesArgs
	if err := json.Unmarshal((*calls)[0].args, &got); err != nil {
		t.Fatal(err)
	}
	if got.Cwd == "" || got.Do != "start" || got.Name != "Recipe filter" || strings.Join(got.Ways, "|") != "A float|A page" || got.Size != "large" || got.Direction != "Not a search" || got.Job != "Filter the list" {
		t.Errorf("sent %+v", got)
	}
}

func TestGoesRefuses(t *testing.T) {
	for line, want := range map[string]string{
		"":                                   "say start or list",
		"pick 2":                             "it's start or list",
		"list x":                             "takes nothing",
		"start --name":                       "needs something after it",
		"start --name F --every 2":           "don't know --every",
		"start --name F --way a job":         "at least 2 ways",
		"start --name F --way a --way b":     "needs the job",
		"start --name F --way a --way b job": "say how big",
		"start --name F --way a --way b --size large job": "--direction",
	} {
		calls := answering(t, "", nil)
		var out, errOut bytes.Buffer
		if code := Goes(strings.Fields(line), &out, &errOut, inTab); code != 2 || !strings.Contains(errOut.String(), want) || len(*calls) != 0 {
			t.Errorf("%q: exit %d, %q", line, code, errOut.String())
		}
	}
}
