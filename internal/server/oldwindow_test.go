package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A window of the build before, left open over an install, is told what to
// do about its ask for a tab's shell.
func TestOldWindowsShellAskSaysToRunInOutAgain(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	cfg := ts.cfg()
	cfg.Prefix = "ctrl+b"
	ts.setSettings(cfg)
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "old-1", Kind: "shell", FloatOf: ids["b1"]})
	m := c.next("an answer", func(m protocol.Message) bool { return m.ID == "old-1" })
	want := "InOut was updated. Close this window (ctrl+b d) and run inout again."
	if m.Type != protocol.TypeError || m.Text != want {
		t.Errorf("answered %q %q, want %q", m.Type, m.Text, want)
	}
}
