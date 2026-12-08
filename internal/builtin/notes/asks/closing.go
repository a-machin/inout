package asks

import (
	"fmt"
	"math"
	"time"
)

// TimeLeft is how long before Ask a closes, hours after its last answer, as
// of now, and whether it's counting down at all: it isn't while it's kept,
// while its Claude isn't done (working or waiting on A), or before it has
// an answer. Zero or less means its time is up.
func TimeLeft(a Ask, done bool, hours int, now time.Time) (time.Duration, bool) {
	if a.Kept || !done || a.AnsweredAt == 0 {
		return 0, false
	}
	return time.Unix(a.AnsweredAt, 0).Add(time.Duration(hours) * time.Hour).Sub(now), true
}

// FormatLeft is d as "1h 10m", "4h", "45m" or "under a minute", rounded up so it
// never says less than is left.
func FormatLeft(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	minutes := int(math.Ceil(d.Minutes()))
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%dh", minutes/60)
	}
	return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
}
