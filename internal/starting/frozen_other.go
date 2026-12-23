//go:build !darwin

package starting

import "time"

// endFrozen finds none: the freeze is macOS's. On Linux Go's copy shares the
// parent's memory, and the parent waits in the kernel for it.
func endFrozen(int, time.Duration, func(int)) []int { return nil }
