//go:build race

package record

import "time"

// The race detector makes these about 30 times slower, and a full run always
// has it on, so with it they do less: the whole lot took 19 minutes. When you
// change what Redact takes, run them without -race too, which is the full amount.
const (
	longSize   = 16 << 10         // of the long commands
	longest    = 20 * time.Second // for cleaning one
	docPieces  = 60               // TestRedactSkipsNothing reads, of 2 KB
	startTexts = 60               // TestRedactStartIsTheSame tries
	cutStep    = 5
)
