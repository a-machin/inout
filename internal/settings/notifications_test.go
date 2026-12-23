package settings

import (
	"strings"
	"testing"
	"time"
)

// An old file, with notify on, off or left out, means what it did.
func TestNotificationsOfAnOldFile(t *testing.T) {
	want := Notifications{NeedsYou: true, Finished: true, Stopped: true, Sound: "off", Quiet: "off"}
	for file, on := range map[string]bool{`{}`: true, `{"notify": true}`: true, `{"notify": false}`: false} {
		s := load(t, file)
		if s.Notify != on || s.Notifications != want || len(s.Problems) != 0 {
			t.Errorf("%s gave %v, %+v, %v", file, s.Notify, s.Notifications, s.Problems)
		}
	}
}

func TestNotificationsAreRead(t *testing.T) {
	s := load(t, `{"notifications": {"finished": false, "sound": "glass", "quiet": "22:00-07:00"}}`)
	if want := (Notifications{NeedsYou: true, Stopped: true, Sound: "Glass", Quiet: "22:00-07:00"}); s.Notifications != want || len(s.Problems) != 0 {
		t.Errorf("got %+v, %v", s.Notifications, s.Problems)
	}
}

func TestQuietHasToBeTwoTimes(t *testing.T) {
	set, _ := Named("notifications.quiet")
	for _, ok := range []string{"off", "Off", "22:00-07:00", "9:30 - 10:15", "22:00–07:00", "00:00-23:59"} {
		if err := set.Check(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "on", "22:00", "22:00-", "22-7", "25:00-07:00", "22:00-07:00-08:00", "07:00-07:00"} {
		if set.Check(bad) == nil {
			t.Errorf("%q is taken", bad)
		}
		if (Notifications{Quiet: bad}).QuietAt(time.Now()) {
			t.Errorf("%q is quiet", bad)
		}
	}
	s, _ := Load(write(t, `{"notifications": {"quiet": "late"}}`))
	if s.Notifications.Quiet != "off" || len(s.Problems) != 1 || !strings.Contains(s.Problems[0].Text, `"22:00-07:00"`) {
		t.Errorf("got %+v, %v", s.Notifications, s.Problems)
	}
}

func TestQuietAt(t *testing.T) {
	for _, tc := range []struct {
		quiet, at string
		want      bool
	}{
		{"22:00-07:00", "21:59", false}, {"22:00-07:00", "22:00", true}, {"22:00-07:00", "00:00", true},
		{"22:00-07:00", "06:59", true}, {"22:00-07:00", "07:00", false}, {"22:00-07:00", "12:00", false},
		{"12:00-13:00", "11:59", false}, {"12:00-13:00", "12:00", true}, {"12:00-13:00", "13:00", false},
		{"22:00-00:00", "23:59", true}, {"22:00-00:00", "00:00", false},
		{"off", "03:00", false},
	} {
		at, _ := time.Parse("15:04", tc.at)
		if got := (Notifications{Quiet: tc.quiet}).QuietAt(at); got != tc.want {
			t.Errorf("%s at %s is %v", tc.quiet, tc.at, got)
		}
	}
}

// Quiet time goes by the clock on the wall, so the night the clocks change is
// an hour longer or shorter and still ends at the time it says.
func TestQuietAcrossAClockChange(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip(err)
	}
	night := Notifications{Quiet: "22:00-07:00"}
	for name, tc := range map[string]struct {
		from  time.Time
		hours int
	}{
		"clocks go forward": {time.Date(2027, 3, 27, 22, 0, 0, 0, london), 8},
		"clocks go back":    {time.Date(2027, 10, 30, 22, 0, 0, 0, london), 10},
	} {
		if night.QuietAt(tc.from.Add(-time.Minute)) {
			t.Errorf("%s: quiet before it starts", name)
		}
		for m := range tc.hours * 60 {
			if at := tc.from.Add(time.Duration(m) * time.Minute); !night.QuietAt(at) {
				t.Fatalf("%s: not quiet at %s", name, at)
			}
		}
		if end := tc.from.Add(time.Duration(tc.hours) * time.Hour); night.QuietAt(end) || end.Hour() != 7 {
			t.Errorf("%s: still quiet at %s", name, end)
		}
	}
}
