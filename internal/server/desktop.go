package server

// This file wires the server to the Linux desktop: its own systemd scope and
// notifications over D-Bus. Elsewhere it does nothing.

import (
	"log"
	"os"
	"runtime"

	"github.com/AaronMachin/inout/internal/desktop"
)

// withNotify has the server show notifications with f instead of macNotify.
func withNotify(f func(title, text string)) func(*Server) {
	return func(s *Server) { s.notify = f }
}

// desktopNotify is the notify a running server uses, and what to call when
// the server stops. On macOS it's macNotify. On Linux it connects to the
// session bus once; without one, notifications are logged and nothing is
// shown, and the server carries on.
func desktopNotify() (notify func(title, text string), closeBus func()) {
	if runtime.GOOS != "linux" {
		return macNotify, func() {}
	}
	conn, err := desktop.SessionBus()
	if err != nil {
		log.Printf("server: no session bus, so no desktop notifications or systemd scope: %v", err)
		return quietNotify, func() {}
	}
	return linuxNotify(conn, os.Getpid()), func() { conn.Close() }
}

// quietNotify is the notify of a server with nowhere to show one.
func quietNotify(title, text string) {}

// linuxNotify puts the server (pid) in its own systemd scope over b and
// returns a notify that shows notifications through b, each in its own
// goroutine. A scope that can't be started is logged and the server carries
// on in the scope it has.
func linuxNotify(b desktop.Bus, pid int) func(title, text string) {
	if unit, err := desktop.StartScope(b, pid); err != nil {
		log.Printf("server: couldn't start its own systemd scope: %v", err)
	} else {
		log.Printf("server: started in systemd scope %s", unit)
	}
	return func(title, text string) {
		go func() {
			if err := desktop.Notify(b, title, text); err != nil {
				log.Printf("server: couldn't show a notification: %v", err)
			}
		}()
	}
}
