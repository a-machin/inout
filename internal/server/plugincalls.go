package server

// This file is what a plugin's own program may ask InOut's socket for. A plugin
// has its methods (plugins.go), but Decisions also asks for the projects, and
// names a tab it knows as the caller. InOut started the program, so it knows
// it by its process: it's taken as the plugin and never as that tab, and the
// user isn't asked about it.

import (
	"fmt"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"golang.org/x/sys/unix"
)

// pluginReads are the calls a plugin's program is answered, with the permission
// each needs. They read what the plugin's methods could tell it, and their
// answers don't depend on the caller.
var pluginReads = map[string]string{"projects-list": "tabs.read"}

// pluginProgram is the plugin that process pid is the program of, or was
// started by. One whose own parent has gone is still in the plugin's process
// group. A program in one of a plugin's tabs or panels isn't one of these: it's
// in that tab, as any other is.
func (s *Server) pluginProgram(pid int) (plugin.Program, bool) {
	if s.host == nil {
		return plugin.Program{}, false
	}
	running := s.host.Programs()
	if len(running) == 0 {
		return plugin.Program{}, false
	}
	for p := pid; !apartFrom(p); p = proc.Parent(p) {
		if of, ok := running[p]; ok {
			return of, true
		}
	}
	if group, err := unix.Getpgid(pid); err == nil && pid > 0 {
		of, ok := running[group]
		return of, ok
	}
	return plugin.Program{}, false
}

// notForPlugin is why call m from plugin of's program is refused, nil when it's
// answered.
func notForPlugin(of plugin.Program, m protocol.Message) error {
	perm, reads := pluginReads[m.Op]
	switch {
	case !reads:
		return fmt.Errorf("%s was refused: it came from the plugin %s's own program, which isn't in the tab it names. The plugin can use its methods instead", m.Op, of.Name)
	case !of.May(perm):
		return fmt.Errorf("%s was refused: the plugin %s needs the %s permission for it", m.Op, of.Name, perm)
	}
	return nil
}
