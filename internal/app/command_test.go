package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// longCommand is a command line of 300 characters and more.
var longCommand = "go test -race -count=1 -run " + strings.Repeat("TestSomethingQuiteLong ", 12) + " ./internal/app/... ./internal/server/..."

// commandTabs is three tabs, the first a shell running longCommand.
func commandTabs(command string, running bool) []protocol.TabInfo {
	tabs := append([]protocol.TabInfo(nil), threeTabs...)
	tabs[0].Command, tabs[0].Running = command, running
	return tabs
}

func TestCKeyShowsWholeCommand(t *testing.T) {
	offScreen(t, "the tab bar's command box")
	if len(longCommand) < 300 {
		t.Fatalf("longCommand is %d characters", len(longCommand))
	}
	h := start(t, testSettings(t), 120, 32, commandTabs(longCommand, true))
	h.press("ctrl+shift+b", "home", "c")
	if h.m.mode != modeCommand {
		t.Fatalf("mode %v after c, want modeCommand", h.m.mode)
	}
	// Each word is somewhere in the box, which wraps rather than cuts.
	p := strings.Join(strings.Fields(h.plain()), " ")
	for _, word := range strings.Fields(longCommand) {
		if !strings.Contains(p, word) {
			t.Fatalf("the box lacks %q:\n%s", word, h.plain())
		}
	}
	h.press("y")
	if h.m.mode != modeTabBar || len(h.copied) != 1 || h.copied[0] != longCommand {
		t.Fatalf("y: mode %v, copied %q; want the tab bar and the command copied", h.m.mode, h.copied)
	}
	h.press("c", "esc")
	if h.m.mode != modeTabBar {
		t.Fatalf("esc: mode %v, want the tab bar", h.m.mode)
	}
	h.press("c", "c")
	if h.m.mode != modeTabBar {
		t.Fatalf("c again: mode %v, want the tab bar", h.m.mode)
	}
}

func TestCKeyWithNothingRunning(t *testing.T) {
	offScreen(t, "the tab bar's command box")
	for name, tabs := range map[string][]protocol.TabInfo{
		"no command": commandTabs("", false),
		"idle shell": commandTabs("/bin/zsh -l", false),
	} {
		t.Run(name, func(t *testing.T) {
			h := start(t, testSettings(t), 120, 32, tabs)
			h.press("ctrl+shift+b", "home", "c")
			if !strings.Contains(h.plain(), "Nothing is running in this tab") {
				t.Fatalf("the box doesn't say nothing runs:\n%s", h.plain())
			}
			h.press("y")
			if len(h.copied) != 0 || h.m.mode != modeTabBar {
				t.Fatalf("y copied %q (mode %v); want nothing copied, back in the bar", h.copied, h.m.mode)
			}
		})
	}
}

// A tab running something whose command line can't be read says so,
// rather than that nothing runs.
func TestCKeyWithUnreadableCommand(t *testing.T) {
	offScreen(t, "the tab bar's command box")
	h := start(t, testSettings(t), 120, 32, commandTabs("", true))
	h.press("ctrl+shift+b", "home", "c")
	if p := h.plain(); !strings.Contains(p, "Running a command InOut can't read") || strings.Contains(p, "Nothing is running") {
		t.Fatalf("the box doesn't say the command can't be read:\n%s", p)
	}
	h.press("y")
	if len(h.copied) != 0 {
		t.Fatalf("y copied %q; want nothing copied", h.copied)
	}
}

func TestCommandBoxClickOutsideCloses(t *testing.T) {
	offScreen(t, "the tab bar's command box")
	h := start(t, testSettings(t), 120, 32, commandTabs("sleep 30", true))
	h.press("ctrl+shift+b", "home", "c")
	h.clicked(119, 0)
	if h.m.mode != modeTabBar {
		t.Fatalf("a click outside the box left mode %v, want the tab bar", h.m.mode)
	}
}
