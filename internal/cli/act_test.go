package cli

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestActArguments(t *testing.T) {
	for line, want := range map[string]actArgs{
		"":                                    {},
		"zoom":                                {Action: "zoom"},
		"split-pane 4":                        {Action: "split-pane", On: "4"},
		"split-pane 4 --beside b --side left": {Action: "split-pane", On: "4", Beside: "b", Side: "left"},
		"fold kitchen timer":                  {Action: "fold", On: "kitchen timer"},
		"rename-tab --name x a1":              {Action: "rename-tab", On: "a1", Name: "x"},
		"move-tab a1 --project p":             {Action: "move-tab", On: "a1", Project: "p"},
		"close-tab a1 --confirmed yes":        {Action: "close-tab", On: "a1", Confirmed: "yes"},
	} {
		got, why := readAct(strings.Fields(line))
		if why != "" || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, %q; want %+v", line, got, why, want)
		}
	}
	for _, line := range []string{"zoom --loud", "split-pane 4 --beside", "--beside b"} {
		if got, why := readAct(strings.Fields(line)); why == "" {
			t.Errorf("%q was taken: %+v", line, got)
		}
	}
}

func TestActOutsideInOut(t *testing.T) {
	var out, errs bytes.Buffer
	if code := Act([]string{"zoom"}, &out, &errs, func(string) string { return "" }); code != 1 || errs.Len() == 0 || out.Len() != 0 {
		t.Errorf("code %d, said %q and %q", code, out.String(), errs.String())
	}
	if code := Act([]string{"--help"}, &out, &errs, func(string) string { return "" }); code != 0 || !strings.Contains(out.String(), "inout act") {
		t.Errorf("help: code %d, %q", code, out.String())
	}
}
