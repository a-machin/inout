package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pluginPrograms runs a fake plugin allowed perms, and is its own process,
// one it started, and one whose parent has gone since.
func pluginPrograms(t *testing.T, srv *Server, perms ...string) map[string]int {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "plugin")
	body := fmt.Sprintf(`#!/bin/sh
cd %q
sleep 60 >/dev/null 2>&1 &
echo $! >started
sh -c 'sleep 60 >/dev/null 2>&1 & echo $! >orphan'
echo $$ >own
exec %q
`, dir, fakePluginBin)
	must(t, os.WriteFile(script, []byte(body), 0o755))
	was := fakePluginBin
	fakePluginBin = script
	defer func() { fakePluginBin = was }()
	installFake(t, "fake", perms, []string{"startup"}, map[string]any{})
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	pids := map[string]int{}
	for _, name := range []string{"own", "started", "orphan"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		must(t, err)
		pids[name], err = strconv.Atoi(strings.TrimSpace(string(data)))
		must(t, err)
	}
	eventually(t, 10*time.Second, "the orphan's parent to go", func() bool { return system(proc.Parent(pids["orphan"])) })
	return pids
}

// Decisions asks for the projects, to leave out archived ones, and gives the
// first tab it knows as the caller. InOut started it, so it's answered as that
// plugin and never as that tab, and the user isn't asked about it.
func TestAPluginsProgramReadsTheProjectsAndNothingElse(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	kitchen, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	call := func(op, caller string, args any) protocol.Message {
		t.Helper()
		raw, err := json.Marshal(args)
		must(t, err)
		nc := dial()
		must(t, protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: op, Caller: caller, Args: raw}))
		nc.SetReadDeadline(time.Now().Add(busy))
		m, err := protocol.NewDecoder(nc).Next()
		must(t, err)
		return m
	}
	for who, pid := range pluginPrograms(t, srv, "tabs.read") {
		t.Run(who, func(t *testing.T) {
			callsFrom(t, pid)
			for _, caller := range []string{ids["harness"], ids["agent"], "closed"} {
				if m := call("projects-list", caller, nil); m.Error != "" || !strings.Contains(string(m.Data), kitchen.ID) {
					t.Errorf("the projects, as %s: %q %s", caller, m.Error, m.Data)
				}
			}
			for op, args := range map[string]any{
				"close-tab":      map[string]any{"id": ids["agent"]},
				"project-create": map[string]any{"name": "Egg cup", "shape": "single", "role": "builder", "prompt": "x"},
				"project-close":  map[string]any{"project": kitchen.ID},
				"settings":       map[string]any{"set": map[string]any{"vim": true}},
				"forum-read":     nil,
				"whoami":         nil,
				"ask":            questionArgs{Title: "Install Tally?", Yes: "install it", Own: true},
				"hook":           hookArgs{PID: pid, Event: claude.Event{Name: "UserPromptSubmit", SessionID: "s1"}},
			} {
				m := call(op, ids["harness"], args)
				if !strings.Contains(m.Error, "the plugin Fake's own program") || len(m.Data) > 0 && string(m.Data) != "null" {
					t.Errorf("%s answered %q %s", op, m.Error, m.Data)
				}
			}
			if srv.runsIn(pid, ids["harness"]) {
				t.Error("it's in the tab it named")
			}
		})
	}
	if n := questionsUp(srv); n > 0 {
		t.Errorf("the user was asked %d questions", n)
	}
	if ts.Get(ids["agent"]) == nil || len(srv.work.List()) != 1 {
		t.Error("something was changed")
	}

	// One in tmux is still asked about, plugins running or not.
	callsFrom(t, aProgramApart(t))
	if m := call("projects-list", ids["agent"], nil); !strings.Contains(m.Error, "has asked the user") {
		t.Errorf("one apart was answered %q", m.Error)
	}
	if q := answerApart(t, win, "n"); q.Name != "Let a program use InOut as the session agent?" {
		t.Errorf("asked %q", q.Name)
	}
}

// The projects say what's open in each, so they need what reading tabs does.
func TestAPluginThatMayntReadTabsIsRefusedTheProjects(t *testing.T) {
	srv, _, ids, _, _ := askServer(t)
	pids := pluginPrograms(t, srv)
	callsFrom(t, pids["own"])
	if err := srv.notItsTab(protocol.Message{Op: "projects-list", Caller: ids["harness"]}, nil); err == nil || !strings.Contains(err.Error(), "tabs.read") {
		t.Errorf("got %v", err)
	}
	// One that names no tab isn't looked at there.
	if _, err := srv.run(protocol.Message{Op: "projects-list", PID: pids["own"]}); err == nil || !strings.Contains(err.Error(), "tabs.read") {
		t.Errorf("naming no tab: %v", err)
	}
}

// One that names no tab isn't A running a command outside InOut: its commands
// are refused, and it can't be a window, which is where A's answers come from.
func TestAPluginsProgramThatNamesNoTabIsntTheUser(t *testing.T) {
	srv, _, ids, dial, win := askServer(t)
	win.greetAsking()
	answered := func(m protocol.Message) protocol.Message {
		t.Helper()
		nc := dial()
		m.ID = "1"
		must(t, protocol.NewEncoder(nc).Send(m))
		nc.SetReadDeadline(time.Now().Add(busy))
		m, err := protocol.NewDecoder(nc).Next()
		must(t, err)
		return m
	}
	call := func(op string, args any) protocol.Message {
		t.Helper()
		raw, err := json.Marshal(args)
		must(t, err)
		return answered(protocol.Message{Type: protocol.TypeCall, Op: op, Args: raw})
	}
	own := questionArgs{Title: "Remove the plugin Tally?", Yes: "remove it", Own: true}
	hello := protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, TakesAsks: true}
	for who, pid := range pluginPrograms(t, srv) {
		t.Run(who, func(t *testing.T) {
			callsFrom(t, pid)
			for op, args := range map[string]any{
				"ask":             own,
				"improve-run":     map[string]any{},
				"goto":            map[string]any{"id": ids["agent"]},
				"plugins-changed": map[string]any{},
			} {
				if m := call(op, args); !strings.Contains(m.Error, "the plugin Fake's own program") {
					t.Errorf("%s answered %q %s", op, m.Error, m.Data)
				}
			}
			if m := call("plugin-status", nil); m.Error != "" {
				t.Errorf("which plugins run: %q", m.Error)
			}
			if m := answered(hello); m.Type != protocol.TypeError || !strings.Contains(m.Text, "the plugin Fake") {
				t.Errorf("as a window it was answered %q %q", m.Type, m.Text)
			}
		})
	}
	// One that sent it and has gone can't be known, so it isn't taken for A either.
	left := exec.Command("true")
	must(t, left.Run())
	for who, pid := range map[string]int{"nobody": -1, "one that has gone": left.Process.Pid} {
		callsFrom(t, pid)
		for op, args := range map[string]any{"ask": own, "improve-run": map[string]any{}, "goto": map[string]any{"id": ids["agent"]}, "plugins-changed": map[string]any{}} {
			if m := call(op, args); !strings.Contains(m.Error, "which program") {
				t.Errorf("%s from %s answered %q %s", op, who, m.Error, m.Data)
			}
		}
		if m := answered(hello); m.Type != protocol.TypeError {
			t.Errorf("%s as a window was answered %q", who, m.Type)
		}
	}
	if n := questionsUp(srv); n > 0 {
		t.Errorf("the user was asked %d questions", n)
	}

	// A's own command outside InOut still is, plugins running or not.
	callsFrom(t, aProgramApart(t))
	if m := call("ask", own); string(m.Data) != `"`+askOwn+`"` {
		t.Errorf("the user's own command was answered %q %s", m.Error, m.Data)
	}
	if m := answered(hello); m.Type != protocol.TypeWelcome {
		t.Errorf("the user's window was answered %q %q", m.Type, m.Text)
	}
}

// With no plugin running, one that sent a call and ended with it still isn't
// taken for the user.
func TestAProgramThatHasGoneIsntTheUserWithNoPluginRunning(t *testing.T) {
	srv, _, ids, dial, win := askServer(t)
	win.greetAsking()
	if srv.host != nil && len(srv.host.Programs()) > 0 {
		t.Fatal("a plugin is running")
	}
	left := exec.Command("true")
	must(t, left.Run())
	callsFrom(t, left.Process.Pid)
	raw, err := json.Marshal(map[string]any{"id": ids["agent"]})
	must(t, err)
	for _, m := range []protocol.Message{
		{Type: protocol.TypeCall, ID: "1", Op: "goto", Args: raw},
		{Type: protocol.TypeHello, Version: protocol.Version, TakesAsks: true},
	} {
		nc := dial()
		must(t, protocol.NewEncoder(nc).Send(m))
		nc.SetReadDeadline(time.Now().Add(busy))
		got, err := protocol.NewDecoder(nc).Next()
		must(t, err)
		if !strings.Contains(got.Error+got.Text, "which program") {
			t.Errorf("%s was answered %s %q %q", m.Type, got.Type, got.Error, got.Text)
		}
	}
}
