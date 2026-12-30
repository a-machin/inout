package timetext

import (
	"testing"
	"time"
)

func TestTimes(t *testing.T) {
	t.Cleanup(func() { Use("24h") })
	at := func(d, h, m int) time.Time { return time.Date(2026, 1, d, h, m, 0, 0, time.UTC) }
	for _, c := range []struct {
		setting                       string
		at                            time.Time
		time, dayTime, col, dayColumn string
	}{
		{"24h", at(2, 15, 4), "15:04", "2 Jan 15:04", "15:04", " 2 Jan 15:04"},
		{"24h", at(12, 0, 5), "00:05", "12 Jan 00:05", "00:05", "12 Jan 00:05"},
		{"12h", at(2, 15, 4), "3:04pm", "2 Jan 3:04pm", " 3:04pm", " 2 Jan  3:04pm"},
		{"12h", at(12, 0, 5), "12:05am", "12 Jan 12:05am", "12:05am", "12 Jan 12:05am"},
	} {
		Use(c.setting)
		if Time(c.at) != c.time || DayTime(c.at) != c.dayTime || Column(c.at) != c.col || DayColumn(c.at) != c.dayColumn {
			t.Errorf("%s: %q, %q, %q, %q", c.setting, Time(c.at), DayTime(c.at), Column(c.at), DayColumn(c.at))
		}
	}
	if Pad("--:--") != "  --:--" {
		t.Errorf("%q", Pad("--:--"))
	}
}

func TestUseSaysWhenItChanges(t *testing.T) {
	t.Cleanup(func() { Use("24h") })
	Use("24h")
	if Use("24h") || !Use("12h") || Use("12h") || !Use("") {
		t.Error("wrong about a change")
	}
}

func TestSoon(t *testing.T) {
	now := time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)
	for want, at := range map[string]time.Time{"18:00": now.Add(4 * time.Hour), "tomorrow 09:00": now.Add(19 * time.Hour), "Tue 5 Jan 19:00": now.Add(5*24*time.Hour + 5*time.Hour)} {
		if got := Soon(at, now); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestNext(t *testing.T) {
	now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	for text, want := range map[string]string{"18:00": "30 18:00", "6pm": "30 18:00", "at 6:30 PM": "30 18:30", "18.15": "30 18:15",
		"9:00": "31 09:00", "14:00": "31 14:00", "6": "", "soup": "", "25:00": "", "": ""} {
		got := ""
		if at, ok := Next(text, now); ok {
			got = at.Format("2 15:04")
		}
		if got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
}
