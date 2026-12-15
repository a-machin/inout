package server

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// repairFunc is claudewire.Repair, as a type so a test can stand in for it.
type repairFunc func(exe string, getenv func(string) string, home string) (bool, error)

// windowWait is how long a toast from server start (a repair, what a
// restore did) waits for a window to connect before it is sent anyway (the
// notification history keeps it either way).
var windowWait = time.Minute

// toast records text in the notification history as from InOut itself, and
// shows it as a toast in every window.
func (s *Server) toast(text string) {
	s.record(protocol.NotifyInOut, "", text, "InOut")
	msg := protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: text}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// toastWhenSeen is toast once a window is connected to see it, or once
// windowWait has passed: at server start none is yet. It returns at once,
// and toasts given to it go out in the order they were given. A server that
// stops first sends nothing more.
func (s *Server) toastWhenSeen(text string) {
	done := make(chan struct{})
	s.laterMu.Lock()
	prev := s.laterToast
	s.laterToast = done
	s.laterMu.Unlock()
	go func() {
		defer close(done)
		if prev != nil {
			select {
			case <-prev:
			case <-s.done:
				return
			}
		}
		deadline := time.Now().Add(windowWait)
		for len(s.windows()) == 0 && time.Now().Before(deadline) {
			select {
			case <-s.done:
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
		s.toast(text)
	}()
}

// skipClaudeRepair says a throwaway server (INOUT_STATE_DIR or
// INOUT_CONFIG_DIR set) must not repair Claude's settings, unless it was
// pointed at a settings file of its own with CLAUDE_SETTINGS_FILE.
func skipClaudeRepair(getenv func(string) string) bool {
	throwaway := getenv("INOUT_STATE_DIR") != "" || getenv("INOUT_CONFIG_DIR") != ""
	return throwaway && getenv("CLAUDE_SETTINGS_FILE") == ""
}

// repairClaudeWiring points Claude Code's InOut hooks and MCP server at the
// running inout when they point at one that has gone, and toasts that it
// did. It does nothing when INOUT_CONFIG_DIR or INOUT_STATE_DIR is set without
// CLAUDE_SETTINGS_FILE (see skipClaudeRepair), so tests and trial runs never
// touch the real Claude settings. It returns at
// once; the work is done in the background.
func (s *Server) repairClaudeWiring(repair repairFunc, exe string, getenv func(string) string) {
	if skipClaudeRepair(getenv) {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	go func() {
		moved, err := repair(exe, getenv, home)
		if err != nil {
			log.Printf("server: repairing Claude Code's InOut setup: %v", err)
		}
		if !moved {
			return
		}
		shown := exe
		if rel, ok := strings.CutPrefix(exe, home+string(filepath.Separator)); ok {
			shown = "~/" + rel
		}
		s.toastWhenSeen("Moved Claude Code's InOut hooks to " + shown)
	}()
}

// runningInout is this binary's path with links resolved, or "" when it
// can't be found.
func runningInout() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}
