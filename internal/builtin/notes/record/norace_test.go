//go:build !race

package record

import "time"

// longest is how long cleaning a long command may take.
const longest = 5 * time.Second
