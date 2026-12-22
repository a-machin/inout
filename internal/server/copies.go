package server

// This file keeps dated copies of tabs.json, to go back to.

import (
	"log"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// copyTabsAtStart keeps tabs.json as the last server left it. A copy that
// can't be made is logged, and the start goes on.
func copyTabsAtStart(now time.Time) {
	if err := store.CopyAtStart(paths.Tabs(), paths.TabCopies(), now); err != nil {
		log.Printf("server: couldn't keep a dated copy of %s: %v", paths.Tabs(), err)
	}
}

// copyTabsDaily keeps a copy of tabs.json for each day the server runs,
// looking every hour whether the day has one. It returns once done closes.
func copyTabsDaily(done <-chan struct{}) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-tick.C:
			if err := store.CopyDaily(paths.Tabs(), paths.TabCopies(), now); err != nil {
				log.Printf("server: couldn't keep the day's copy of %s: %v", paths.Tabs(), err)
			}
		}
	}
}
