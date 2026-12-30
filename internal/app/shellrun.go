package app

// This file is a shell's last command as its row and the Session block show
// it: what ran, whether it worked and how long it took.

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// exitMark is what a failed command's exit code follows. Its spaces don't
// break, so a row colours the whole of it as its ✗ (see stateText).
const exitMark = "✗\u00a0exit\u00a0"

// shellRun is the last command of the shell in t, nil when it hasn't said, or
// when an agent there says what it's doing instead.
func shellRun(t protocol.TabInfo) *protocol.ShellRun {
	if t.Kind != "shell" || t.Ran == nil || t.State != "" || t.OtherAgent != "" && !t.Ran.Ended {
		return nil
	}
	return t.Ran
}

// shellRunning reports whether t is a shell with a command running, whose time
// goes up.
func shellRunning(t protocol.TabInfo) bool {
	run := shellRun(t)
	return run != nil && !run.Ended
}

// runFor is how long run has been going, or took: "" for one that took under
// a second.
func runFor(run *protocol.ShellRun, now time.Time) string {
	if !run.Ended {
		return workingFor(now.Sub(time.UnixMilli(run.Started)))
	}
	if run.Took < 1000 {
		return ""
	}
	return workingFor(time.Duration(run.Took) * time.Millisecond)
}

// shellRow is the name and the right of t's row, whose last command is run and
// whose state is otherwise state: "npm test" and "✗ exit 1 3m". A tab A named
// keeps its name.
func shellRow(t protocol.TabInfo, run *protocol.ShellRun, state string, now time.Time) (name, right string) {
	name = cleanLine(run.Command)
	if run.Named || name == "" {
		name = tabLabel(t)
	}
	switch took := runFor(run, now); {
	case !run.Ended:
		right = working + took
	case run.Exit == 0:
		right = strings.TrimSpace("✓ " + took)
	default:
		right = strings.TrimSpace(exitMark + strconv.Itoa(run.Exit) + " " + took)
	}
	return name, strings.TrimSpace(state + " " + right)
}

// shellRunLine is the same for the Session block: "✗ npm test · exit 1 after
// 3m". The command of one that's running has a line of its own.
func shellRunLine(th theme.Theme, run *protocol.ShellRun, now time.Time) styledLine {
	took := runFor(run, now)
	if !run.Ended {
		return styledLine{{text: working + " running " + took, style: lipgloss.NewStyle().Foreground(th.Working)}}
	}
	mark, colour, said := "✓", th.Done, ""
	if took != "" {
		said = "took " + took
	}
	if run.Exit != 0 {
		mark, colour, said = "✗", th.Red, "exit "+strconv.Itoa(run.Exit)
		if took != "" {
			said += " after " + took
		}
	}
	line := styledLine{{text: mark, style: lipgloss.NewStyle().Foreground(colour)}}
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	name := cleanWhole(run.Command)
	if name != "" {
		line = append(line, lineSeg{text: " " + name, style: lipgloss.NewStyle().Foreground(th.Text)})
		if said != "" {
			said = "· " + said
		}
	}
	if said != "" {
		line = append(line, lineSeg{text: " " + said, style: muted})
	}
	return line
}
