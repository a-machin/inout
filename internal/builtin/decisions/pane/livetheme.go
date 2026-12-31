package pane

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Following InOut's theme. A program starts with InOut's colours in its
// environment (ThemeFrom), and is sent a Theme when they change. Everything is
// drawn from the theme each time, so taking a new one touches nothing else.

// themeWaitMost is the longest wait before asking for the theme again.
const themeWaitMost = 30 * time.Second

// followTheme sends send InOut's theme, now and at each change, for as long as
// wait says to go on. The connection ends when InOut's server restarts, so it's
// made again after retryWait, and after twice as long each time it brought no
// theme: an InOut from before the call refuses it, until it's updated under
// this program.
func followTheme(cfg Config, send func(tea.Msg), wait func(time.Duration) bool) {
	if cfg.Socket == "" {
		return
	}
	for next := retryWait; ; next = min(2*next, themeWaitMost) {
		if watchTheme(cfg, send) {
			next = retryWait
		}
		if !wait(next) {
			return
		}
	}
}

// watchTheme makes the theme-watch call once, passing on each theme until the
// connection ends. It reports whether there were any.
func watchTheme(cfg Config, send func(tea.Msg)) (heard bool) {
	c, err := net.DialTimeout("unix", cfg.Socket, callWait)
	if err != nil {
		return false
	}
	defer c.Close()
	call, _ := json.Marshal(map[string]string{"type": "call", "op": "theme-watch", "caller": cfg.Tab})
	c.SetWriteDeadline(time.Now().Add(callWait))
	if _, err := c.Write(append(call, '\n')); err != nil {
		return false
	}
	for sc := bufio.NewScanner(c); sc.Scan(); {
		var m struct {
			Type string
			Data struct{ Colours map[string]string }
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "theme" {
			continue
		}
		t := ThemeFrom(func(name string) string {
			return m.Data.Colours[strings.ToLower(strings.TrimPrefix(name, "INOUT_COLOUR_"))]
		})
		if len(t) > 0 {
			heard = true
			send(t)
		}
	}
	return heard
}

// waitAgain is followTheme's wait in a program, which follows until it ends.
func waitAgain(d time.Duration) bool {
	time.Sleep(d)
	return true
}
