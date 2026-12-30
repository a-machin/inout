//go:build race

package record

import "time"

// longest is how long cleaning a long command may take. The race detector makes
// it about 28 times slower, and more on a busy machine.
const longest = time.Minute
