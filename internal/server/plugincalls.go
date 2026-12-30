package server

// This file is what a plugin's own program may ask InOut's socket for. A plugin
// has its methods (plugins.go), but Decisions also asks for the projects, and
// names a tab it knows as the caller. InOut started the program, so it knows
// it by its process: it's taken as the plugin and never as that tab, nor as the
// user running a command outside InOut when it names none, and the user isn't
// asked about it.

import (
	"errors"
	"fmt"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/proc"
	"golang.org/x/sys/unix"
)

// pluginReads are the calls a plugin's program is answered, with the permission
// each needs, "" for none. Their answers don't depend on the caller.
var pluginReads = map[string]string{"projects-list": "tabs.read", "plugin-status": "", "build": ""}

// pluginProgram is the plugin that process pid is the program of, or was
// started by. One whose own parent has gone is still in the plugin's process
// group. One that has left that group too, as a daemon does, can't be told from
// any other program. A program in one of a plugin's tabs or panels isn't one of these: it's
// in that tab, as any other is, and can open a window, as the user can type inout in
// a tab a plugin opened.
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

// notForPlugin is why call op from plugin of's program is refused, nil when it's
// answered.
func notForPlugin(of plugin.Program, op string) error {
	perm, reads := pluginReads[op]
	switch {
	case !reads:
		return fmt.Errorf("%s was refused: it came from the plugin %s's own program, which is in no tab and isn't the user. The plugin can use its methods instead", op, of.Name)
	case perm != "" && !of.May(perm):
		return fmt.Errorf("%s was refused: the plugin %s needs the %s permission for it", op, of.Name, perm)
	}
	return nil
}

// notAWindow is why process pid can't have a window, nil when it can: what's
// typed and answered in one is the user's.
func (s *Server) notAWindow(pid int) error {
	if of, ok := s.pluginProgram(pid); ok {
		return fmt.Errorf("the plugin %s's own program can't open a window, as only the user has one", of.Name)
	}
	return s.cantKnow(pid)
}

// cantKnow is why a call from pid that names no tab isn't taken for the user's,
// nil when it is: a plugin's program could have sent it and gone before it was
// looked at, and been the only one running. The user's commands and windows wait for their answer, so theirs
// are still there. It's asked after pluginProgram, so that one looked at a
// program that was.
func (s *Server) cantKnow(pid int) error {
	if pid > 0 {
		if _, err := unix.Getpgid(pid); err == nil {
			return nil
		}
	}
	return errors.New("InOut can't see which program this came from, as it has gone, so nothing was done")
}
