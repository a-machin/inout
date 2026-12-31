//go:build !race

package record

import "time"

// The full amount: race_test.go has less, for a full run.
const (
	longSize   = 128 << 10       // of the long commands
	longest    = 5 * time.Second // for cleaning one
	docPieces  = 1000            // TestRedactSkipsNothing reads, of 2 KB
	startTexts = 1000            // TestRedactStartIsTheSame tries
	cutStep    = 1               // between the places a long one is cut
)
