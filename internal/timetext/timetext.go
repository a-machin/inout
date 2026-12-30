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
