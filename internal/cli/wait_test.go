package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWaitSendsWhatWasAsked(t *testing.T) {
	for line, want := range map[string]waitArgs{
		"main offline-mode --for 60m":           {Do: "main", What: "offline-mode", For: 3600},
		"main abc123 --into release --for=2d":   {Do: "main", What: "abc123", Into: "release", For: 172800},
		"session Login page --next --for 1h30m": {Do: "session", What: "Login page", Next: true, For: 5400},
		"check --says MERGED --unless CLOSED --for 4h -- gh pr view 41 --json state": {Do: "check", Says: "MERGED", Unless: "CLOSED",
			For: 14400, Argv: []string{"gh", "pr", "view", "41", "--json", "state"}},
		"list":   {Do: "list"},
		"end w2": {Do: "end", ID: "w2"},
	} {
		calls := answering(t, "Waiting", nil)
		var out, errOut bytes.Buffer
		if code := Wait(strings.Fields(line), &out, &errOut, inTab); code != 0 || out.String() != "Waiting\n" {
			t.Errorf("%s: exit %d, %q, %q", line, code, out.String(), errOut.String())
			continue
		}
		var got waitArgs
		if err := json.Unmarshal((*calls)[0].args, &got); err != nil {
			t.Fatal(err)
		}
		if got.Cwd == "" {
			t.Errorf("%s: no folder sent", line)
		}
		got.Cwd = ""
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Errorf("%s: sent %s, want %s", line, a, b)
		}
	}
}

func TestWaitRefuses(t *testing.T) {
	for line, want := range map[string]string{
		"":                            "say what to wait for",
		"main x":                      "how long",
		"main --for 60m":              "which branch",
		"session 3 --for soon":        "isn't a length of time",
		"check --for 1h -- gh pr":     "--says",
		"check --says A --for 1h":     "after --",
		"moon --for 1h":               "can't wait for",
		"time never":                  "say when",
		"main x --for":                "needs something after it",
		"main x --for 1h --every 10s": "don't know --every",
	} {
		calls := answering(t, "", nil)
		var out, errOut bytes.Buffer
		if code := Wait(strings.Fields(line), &out, &errOut, inTab); code != 2 || !strings.Contains(errOut.String(), want) || len(*calls) != 0 {
			t.Errorf("%q: exit %d, %q", line, code, errOut.String())
		}
	}
}

func TestWaitTimes(t *testing.T) {
	now := time.Date(2026, 12, 24, 14, 24, 0, 0, time.UTC)
	for s, want := range map[string]time.Time{
		"15:00": time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC),
		"09:00": time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC),
		"20m":   now.Add(20 * time.Minute),
	} {
		if got, err := timeAt(s, now); err != nil || !got.Equal(want) {
			t.Errorf("%s is %v, %v", s, got, err)
		}
	}
}
