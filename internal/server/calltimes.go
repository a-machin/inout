package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// callsAgainWithin is how long after the server starts, or a plugin goes, a
// plugin's call for A on a tab still counts as the one it had there before. Later than
// that it's a new one: the old may have been answered while it was away.
const callsAgainWithin = time.Minute

// callTimes is when each plugin began calling for A on each tab, kept in a
// file so a restart, which has every plugin call again, doesn't make an old
// wait look new. s.plugMu guards it.
type callTimes struct {
	at    map[string]int64     // unix seconds, by callKey
	until map[string]time.Time // when a plugin's times from before stop counting, "" for all of them
}

func callKey(tab, plugin string) string { return tab + "/" + plugin }

func loadCallTimes() callTimes {
	c := callTimes{at: map[string]int64{}, until: map[string]time.Time{"": time.Now().Add(callsAgainWithin)}}
	b, err := os.ReadFile(paths.PluginCalls())
	if err == nil {
		err = json.Unmarshal(b, &c.at)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("server: can't read %s, so waits start again: %v", paths.PluginCalls(), err)
	}
	if c.at == nil {
		c.at = map[string]int64{}
	}
	return c
}

// mayReturn reports whether plugin's times from before still count.
func (c *callTimes) mayReturn(plugin string, now time.Time) bool {
	return now.Before(c.until[""]) || now.Before(c.until[plugin])
}

// begin is when plugin's call on tab, which it has just made, began.
func (c *callTimes) begin(tab, plugin string) time.Time {
	key, now := callKey(tab, plugin), time.Now()
	if at := c.at[key]; at > 0 && c.mayReturn(plugin, now) {
		return time.Unix(at, 0)
	}
	c.at[key] = now.Unix()
	c.save()
	return now
}

// end forgets plugin's call on tab, or with no plugin every one there.
func (c *callTimes) end(tab, plugin string) {
	before := len(c.at)
	for key := range c.at {
		if key == callKey(tab, plugin) || plugin == "" && strings.HasPrefix(key, tab+"/") {
			delete(c.at, key)
		}
	}
	if len(c.at) != before {
		c.save()
	}
}

// dropOldCallsLater is dropOldCalls once the times from before stop counting.
func (s *Server) dropOldCallsLater() {
	time.AfterFunc(callsAgainWithin+time.Second, func() {
		select {
		case <-s.done:
		default:
			s.dropOldCalls()
		}
	})
}

// dropOldCalls forgets the times whose plugins haven't called again in time,
// so a call made days later doesn't take one.
func (s *Server) dropOldCalls() {
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	c, now := &s.callTimes, time.Now()
	before := len(c.at)
	for key := range c.at {
		tab, plugin, _ := strings.Cut(key, "/")
		if _, on := s.attention[tab][plugin]; !on && !c.mayReturn(plugin, now) {
			delete(c.at, key)
		}
	}
	if len(c.at) != before {
		c.save()
	}
}

func (c *callTimes) save() {
	b, err := json.Marshal(c.at)
	if err == nil {
		err = store.WriteFile(paths.PluginCalls(), b)
	}
	if err != nil {
		log.Printf("server: can't save %s: %v", paths.PluginCalls(), err)
	}
}
