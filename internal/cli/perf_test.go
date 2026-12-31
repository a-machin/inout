package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/perflog"
)

func TestParseWhen(t *testing.T) {
	now := time.Date(2026, 12, 23, 16, 30, 0, 0, time.FixedZone("", 13*3600))
	for s, want := range map[string]string{
		"15:00": "2026-12-23 15:00", "3pm": "2026-12-23 15:00", "3:05 PM": "2026-12-23 15:05", "17:00": "2026-12-22 17:00",
		"yesterday 09:10": "2026-12-22 09:10", "yesterday 18:00": "2026-12-22 18:00", "2026-12-20 08:00": "2026-12-20 08:00",
	} {
		if got, ok := parseWhen(s, now); !ok || got.Format("2006-01-02 15:04") != want || got.Location() != now.Location() {
			t.Errorf("%s is %v, %v", s, got, ok)
		}
	}
	for _, s := range []string{"", "lunch", "25:00"} {
		if got, ok := parseWhen(s, now); ok {
			t.Errorf("%q is %v", s, got)
		}
	}
}

func TestPerfSaysWhatWasSlowAndWhy(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 15, 2, 0, 0, time.UTC)
	mac := machine.Reading{Load: 4, Cores: 10, Pressure: machine.OK}
	l := perflog.New(perflog.Options{Dir: dir, Who: perflog.Window, Now: func() time.Time { return now },
		Usage: func() (time.Duration, int64) { return 0, 0 },
		Read:  func() (machine.Reading, error) { mac.At = now; return mac, nil }})
	defer perflog.Use(l)()
	l.Flush()
	from := perflog.Begin()
	now, mac.SwappedIn = now.Add(180*time.Millisecond), 20e6
	perflog.Felt(perflog.Key, from, perflog.Entry{Handle: 180})
	l.Flush()

	run := func(args ...string) string {
		var out, errs bytes.Buffer
		if code := perf(args, &out, &errs, dir, now.Add(90*time.Minute)); code != 0 {
			t.Fatalf("%v: %d, %s", args, code, errs.String())
		}
		return out.String()
	}
	if got := run("15:00"); !strings.Contains(got, "15:02: A key took 180 ms. InOut was kept waiting while the computer was swapping") || !strings.Contains(got, "From today 14:45 to today 15:15") {
		t.Error(got)
	}
	if got := run(); !strings.Contains(got, "Nothing slow was noted") {
		t.Error(got)
	}
	if got := run("--for=3h"); !strings.Contains(got, "A key took 180 ms") {
		t.Error(got)
	}
	var r perflog.Report
	if err := json.Unmarshal([]byte(run("--days", "2", "--json")), &r); err != nil || len(r.Episodes) != 1 || r.Episodes[0].Cause != perflog.Memory {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestPerfSaysWhatItCountsApart(t *testing.T) {
	now := time.Date(2026, 12, 23, 15, 2, 0, 0, time.UTC)
	report := func(n int) string {
		var out bytes.Buffer
		r := perflog.Report{From: now, To: now, Window: true}
		for i := range n {
			r.Nothing = append(r.Nothing, perflog.Moment{Entry: perflog.Entry{At: now.Add(time.Duration(i) * time.Minute), Answer: float64(i+1) * 1500}})
		}
		printPerf(&out, r, now)
		return out.String()
	}
	for n, want := range map[int]string{
		1: "Counted apart: at least once the program showed nothing new for a second or more after a click or scrolling, the longest 1.5 s at 15:02.",
		3: "Counted apart: at least 3 times the program showed nothing new for a second or more after a click or scrolling, the longest 4.5 s at 15:04.",
	} {
		if got := report(n); !strings.Contains(got, want) || !strings.Contains(got, "Nothing was slow.") {
			t.Errorf("%d: %s", n, got)
		}
	}
	if got := report(0); strings.Contains(got, "Counted apart") {
		t.Error(got)
	}
}

func TestPerfRefusesWhatItCantRead(t *testing.T) {
	for _, args := range [][]string{{"lunch"}, {"--for", "x"}, {"--for"}, {"--days", "0"}, {"--days", "2", "15:00"}, {"--what"}, {"--json=1"}} {
		var out, errs bytes.Buffer
		if code := perf(args, &out, &errs, t.TempDir(), time.Now()); code != 2 || !strings.Contains(errs.String(), "usage: inout perf") {
			t.Errorf("%v: %d, %s", args, code, errs.String())
		}
	}
}
