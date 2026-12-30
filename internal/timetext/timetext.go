// Package timetext is how InOut writes a time: on the 24-hour clock or the
// 12-hour one, as the clock setting says. Times kept in a file are not its
// business: they're read back, so they stay as they are.
package timetext

import (
	"strings"
	"sync/atomic"
	"time"
)

var twelve atomic.Bool

// Use makes setting, "24h" or "12h", how this program writes times from now
// on, and reports whether that's a change.
func Use(setting string) bool {
	on := setting == "12h"
	return twelve.Swap(on) != on
}

// Time is t's time: 15:04 or 3:04pm.
func Time(t time.Time) string {
	if twelve.Load() {
		return t.Format("3:04pm")
	}
	return t.Format("15:04")
}

// Seconds is Time with its seconds: 15:04:05 or 3:04:05pm.
func Seconds(t time.Time) string {
	if twelve.Load() {
		return t.Format("3:04:05pm")
	}
	return t.Format("15:04:05")
}

// Day is t's day and month: 2 Jan.
func Day(t time.Time) string { return t.Format("2 Jan") }

// DayTime is both: 2 Jan 15:04.
func DayTime(t time.Time) string { return Day(t) + " " + Time(t) }

// Soon is when t is, which is still to come, as now sees it: 15:04, tomorrow
// 15:04 or Mon 2 Jan 15:04.
func Soon(t, now time.Time) string {
	t = t.In(now.Location())
	is := func(days int) bool {
		// Noon, as a day can start or end an hour out when the clocks change.
		return t.Format(time.DateOnly) == time.Date(now.Year(), now.Month(), now.Day()+days, 12, 0, 0, 0, now.Location()).Format(time.DateOnly)
	}
	switch {
	case is(0):
		return Time(t)
	case is(1):
		return "tomorrow " + Time(t)
	}
	return t.Format("Mon ") + DayTime(t)
}

// Column is Time, and DayColumn DayTime, as wide whatever the time is, for a
// column of them.
func Column(t time.Time) string { return Pad(Time(t)) }

func DayColumn(t time.Time) string { return t.Format("_2 Jan") + " " + Column(t) }

// Pad is what a column of times has in place of one, as wide as they are.
func Pad(s string) string {
	w := len("15:04")
	if twelve.Load() {
		w = len("12:04pm")
	}
	return strings.Repeat(" ", max(w-len(s), 0)) + s
}
