package cli

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

// mainCommands is the cases of cmd/inout/main.go's switch, read from the
// source so a command added there without a line in inout help fails here.
func mainCommands(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("../../cmd/inout/main.go")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^\tcase ([^\n]*):$`).FindAllStringSubmatch(string(src), -1) {
		for _, n := range strings.Split(m[1], ",") {
			n = strings.Trim(strings.TrimSpace(n), `"`)
			if n != "" && !strings.HasPrefix(n, "-") {
				names = append(names, n)
			}
		}
	}
	return names
}

func TestHelpListsEveryCommand(t *testing.T) {
	for _, args := range [][]string{nil, {}} {
		var out, errOut bytes.Buffer
		if code := Help(args, &out, &errOut); code != 0 || errOut.Len() != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut.String())
		}
		list := out.String()
		names := mainCommands(t)
		if len(names) < 14 {
			t.Fatalf("read only %v from main.go", names)
		}
		for _, n := range names {
			if !regexp.MustCompile(`(?m)^  ` + n + ` `).MatchString(list) {
				t.Errorf("inout help has no line for %q:\n%s", n, list)
			}
		}
		for _, want := range []string{"Run by InOut or Claude Code, not by hand:", `Run "inout help <command>"`} {
			if !strings.Contains(list, want) {
				t.Errorf("inout help lacks %q", want)
			}
		}
		// The internal group comes last, and holds only the internal commands.
		_, internal, _ := strings.Cut(list, "not by hand:")
		for _, n := range []string{"server", "hold", "hook", "mcp", "builtin"} {
			if !strings.Contains(internal, "  "+n+" ") {
				t.Errorf("%q isn't in the internal group", n)
			}
		}
		if strings.Contains(internal, "  tab ") {
			t.Error("tab is in the internal group")
		}
	}
	if strings.Contains(helpList(), "—") {
		t.Error("em-dash in the help")
	}
}

func TestHelpForOneCommand(t *testing.T) {
	for args, want := range map[string]string{
		"tab new":        "--cwd <dir>",
		"tab":            "inout tab new",
		"plugin remove":  "--data",
		"install-claude": "--uninstall",
		"keys":           "inout keys",
	} {
		var out, errOut bytes.Buffer
		if code := Help(strings.Fields(args), &out, &errOut); code != 0 || !strings.Contains(out.String(), want) {
			t.Errorf("help %s: exit %d, %q", args, code, out.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := Help([]string{"hook"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "Run by Claude Code in every InOut tab; reads the hook event on stdin.") {
		t.Errorf("help hook: exit %d, %q", code, out.String())
	}
}

// An unknown command is an error that shows the list.
func TestUnknownCommand(t *testing.T) {
	for _, run := range []func(*bytes.Buffer) int{
		func(e *bytes.Buffer) int { return UnknownCommand("tabs", e) },
		func(e *bytes.Buffer) int { return Help([]string{"tabs"}, &bytes.Buffer{}, e) },
	} {
		var errOut bytes.Buffer
		if code := run(&errOut); code != 2 {
			t.Fatalf("exit %d", code)
		}
		got := errOut.String()
		if !strings.HasPrefix(got, "inout: unknown command \"tabs\"\n\n") || !strings.Contains(got, "  notes-path ") {
			t.Errorf("stderr %q", got)
		}
	}
}

func TestNoArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code, done := NoArguments("restart", []string{"--help"}, &out, &errOut); code != 0 || !done || !strings.Contains(out.String(), "inout restart") {
		t.Errorf("--help: %d %v %q", code, done, out.String())
	}
	if code, done := NoArguments("restart", []string{"--now"}, &out, &errOut); code != 2 || !done || !strings.Contains(errOut.String(), "takes no arguments, not --now") {
		t.Errorf("--now: %d %v %q", code, done, errOut.String())
	}
	if _, done := NoArguments("restart", nil, &out, &errOut); done {
		t.Error("no arguments should carry on")
	}
}

// --help works on every command that takes arguments, and an unknown flag
// shows that command's usage and exits 2.
func TestEveryCommandHelpAndUnknownFlag(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_CONFIG_DIR", dir)
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	run := map[string]func(args []string, out, errOut *bytes.Buffer) int{
		"look":       func(a []string, o, e *bytes.Buffer) int { return Look(a, o, e, envOf(nil)) },
		"report":     func(a []string, o, e *bytes.Buffer) int { return Report(a, o, e, envOf(nil)) },
		"commands":   func(a []string, o, e *bytes.Buffer) int { return Commands(a, o, e, envOf(nil)) },
		"goes":       func(a []string, o, e *bytes.Buffer) int { return Goes(a, o, e, envOf(nil)) },
		"tour":       func(a []string, o, e *bytes.Buffer) int { return Tour(a, o, e, envOf(nil)) },
		"wait":       func(a []string, o, e *bytes.Buffer) int { return Wait(a, o, e, envOf(nil)) },
		"dev":        func(a []string, o, e *bytes.Buffer) int { return Dev(a, o, e, envOf(nil)) },
		"offer":      func(a []string, o, e *bytes.Buffer) int { return Offer(a, o, e, envOf(nil)) },
		"tab":        func(a []string, o, e *bytes.Buffer) int { return Tab(a, o, e, envOf(nil)) },
		"goto":       func(a []string, o, e *bytes.Buffer) int { return Goto(a, o, e, envOf(nil)) },
		"notes-path": func(a []string, o, e *bytes.Buffer) int { return NotesPath(a, o, e, envOf(nil)) },
		"plugin": func(a []string, o, e *bytes.Buffer) int {
			return Plugin(a, strings.NewReader(""), o, e, envOf(nil))
		},
		"act":        func(a []string, o, e *bytes.Buffer) int { return Act(a, o, e, envOf(nil)) },
		"deliveries": func(a []string, o, e *bytes.Buffer) int { return Deliveries(a, o, e, envOf(nil)) },
		"setup":      func(a []string, o, e *bytes.Buffer) int { return Setup(a, o, e, envOf(nil)) },
		"config":     func(a []string, o, e *bytes.Buffer) int { return Config(a, strings.NewReader(""), o, e) },
		"improve":    func(a []string, o, e *bytes.Buffer) int { return Improve(a, o, e) },
		"perf":       func(a []string, o, e *bytes.Buffer) int { return Perf(a, o, e) },
		"update":     func(a []string, o, e *bytes.Buffer) int { return runUpdate(a, updateEnv{}, o, e) },
	}
	for name, f := range run {
		if name == "look" {
			continue // the rest of its arguments are the line, dashes and all
		}
		for _, flag := range []string{"--help", "-h"} {
			var out, errOut bytes.Buffer
			if code := f([]string{flag}, &out, &errOut); code != 0 || errOut.Len() != 0 || !strings.HasPrefix(out.String(), "usage: inout "+name) {
				t.Errorf("%s %s: exit %d, stdout %q, stderr %q", name, flag, code, out.String(), errOut.String())
			}
		}
		var out, errOut bytes.Buffer
		if code := f([]string{"--nonsense"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage: inout "+name) ||
			!strings.Contains(errOut.String(), `"inout help"`) {
			t.Errorf("%s --nonsense: exit %d, stderr %q", name, code, errOut.String())
		}
	}
	for _, sub := range []string{"install", "list", "remove", "doctor"} {
		var out, errOut bytes.Buffer
		if code := Plugin([]string{sub, "--help"}, strings.NewReader(""), &out, &errOut, envOf(nil)); code != 0 ||
			!strings.HasPrefix(out.String(), "usage: inout plugin "+sub) {
			t.Errorf("plugin %s --help: exit %d, %q", sub, code, out.String())
		}
	}
}

// The tab new parser and its usage are one table: every flag has a setter
// and every setter has a flag.
func TestTabNewSettersMatchTheTable(t *testing.T) {
	setters := tabNewSetters(&newTabArgs{})
	if len(setters) != len(tabNewFlags) {
		t.Errorf("%d setters for %d flags", len(setters), len(tabNewFlags))
	}
	for _, f := range tabNewFlags {
		if setters[f.name] == nil {
			t.Errorf("%s is in the usage but the parser has no setter for it", f.name)
		}
	}
}

// Every flag the other commands' parsers take is in their usage.
func TestParsedFlagsAreInTheUsage(t *testing.T) {
	for name, tc := range map[string]struct {
		u     usage
		flags []string
	}{
		"offer":          {offerUsage, []string{"--line"}},
		"plugin install": {pluginInstallUsage, []string{"--yes"}},
		"plugin remove":  {pluginRemoveUsage, []string{"--yes", "--data"}},
	} {
		got := strings.Join(flagNames(tc.u.flags), " ")
		for _, f := range tc.flags {
			if !strings.Contains(got, f) || !strings.Contains(tc.u.String(), f) {
				t.Errorf("%s: %s isn't in the usage", name, f)
			}
		}
		if len(tc.u.flags) != len(tc.flags) {
			t.Errorf("%s: usage has flags %s the test doesn't know", name, got)
		}
	}
}
