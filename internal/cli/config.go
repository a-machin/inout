package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/version"
)

// This file is `inout config`: a setup saved as one file, loaded on another
// computer, and undone there.

var (
	configFlags = []flagDoc{{"--wait", "", "Wait for enter before ending, for a tab that closes when its program does"}}

	configSaveUsage = usage{
		what:     "Saves your settings, your own themes and agents, and the roles you wrote or changed as one file, to load on another computer with inout config load. It says what it left out, such as anything that looks like a password. With no file it is ~/" + setupName + ". Projects, sessions, notes and which plugins you have aren't in it.",
		forms:    []string{"inout config save [<file>] " + synopsis(configFlags)},
		flags:    configFlags,
		examples: []string{"inout config save", "inout config save ~/Desktop/mac.json"},
	}
	configLoadUsage = usage{
		what:     "Shows what a saved setup would change on this computer, what it could then run and what doesn't fit here, and asks before changing anything. What only this computer has stays. With no file it asks for one. Without a terminal to ask on, it only shows.",
		forms:    []string{"inout config load [<file>] " + synopsis(configFlags)},
		flags:    configFlags,
		examples: []string{"inout config load ~/Downloads/" + setupName},
	}
	configUndoUsage = usage{
		what:     "Puts back the settings, themes, agents and roles that were here before the last setup was loaded. Run it again to have the loaded setup back.",
		forms:    []string{"inout config undo " + synopsis(configFlags)},
		flags:    configFlags,
		examples: []string{"inout config undo"},
	}
	configUsage = usage{
		what:     "Moves your InOut settings, themes, agents and roles to another computer as one file. (inout setup is something else: it checks that InOut works on this one.)",
		forms:    []string{"inout config save [<file>]", "inout config load [<file>]", "inout config undo"},
		examples: []string{"inout config save", "inout config load ~/Downloads/" + setupName},
	}
)

// setupName is the file a setup is saved as when none is named.
const setupName = "inout-setup.json"

// configCmd is one run of inout config.
type configCmd struct {
	computer setupfile.Computer
	out, err io.Writer
	width    int
	// ask puts a question to the user and gives the line they answered. Nil
	// when there's nobody to ask.
	ask func(question string) string
	tab string // INOUT_TAB_ID
}

// Config is `inout config save|load|undo`.
func Config(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	home, _ := os.UserHomeDir()
	c := configCmd{out: stdout, err: stderr, width: 80, tab: os.Getenv("INOUT_TAB_ID"), computer: setupfile.Computer{
		ConfigDir: paths.ConfigDir(), StateDir: paths.StateDir(), Home: home,
		OS: runtime.GOOS, Version: version.Version, Now: time.Now,
		Program: func(name string) bool { return programHere(os.Getenv, home, name) },
		Plugin: func(id string) bool {
			reg, _ := plugin.LoadRegistry(paths.PluginsFile())
			_, installed := reg.Plugins[id]
			return installed || plugin.IsBuiltin(id)
		},
		Declared: pluginsDeclared,
	}}
	if out, ok := stdout.(*os.File); ok && term.IsTerminal(out.Fd()) && stdinIsTerminal() {
		in := bufio.NewReader(stdin)
		c.ask = func(q string) string {
			fmt.Fprint(stdout, q+" ")
			line, _ := in.ReadString('\n')
			return strings.TrimSpace(line)
		}
		if w, _, err := term.GetSize(out.Fd()); err == nil && w > 0 {
			c.width = min(w, 100)
		}
	}
	return c.run(args)
}

// pluginsDeclared is what the plugins here say their settings can be. One that
// can't be read declares nothing.
func pluginsDeclared() settings.PluginSettings {
	out := settings.PluginSettings{}
	add := func(id string, m *plugin.Manifest, err error) {
		if err != nil || m == nil {
			return
		}
		for _, s := range m.Settings {
			out["plugins."+id+"."+s.Key] = settings.PluginSetting{Type: s.Type, Choices: s.Choices, Min: s.Min, Max: s.Max, Shown: s.Shown, Runs: s.Runs}
		}
	}
	for _, b := range plugin.Builtins() {
		m, err := plugin.BuiltinManifest(b)
		add(b.ID, m, err)
	}
	reg, _ := plugin.LoadRegistry(paths.PluginsFile())
	for id := range reg.Plugins {
		if !plugin.IsBuiltin(id) {
			m, err := plugin.ReadManifest(paths.PluginDir(id))
			add(id, m, err)
		}
	}
	return out
}

func (c configCmd) run(args []string) int {
	which := configUsage
	if len(args) > 0 {
		if u, ok := usages["config "+args[0]]; ok {
			which = u
		}
	}
	if hasHelp(args) {
		return showHelp(c.out, which)
	}
	if len(args) == 0 {
		return refuse(c.err, "config", "", which)
	}
	sub, rest := args[0], slices.Clone(args[1:])
	wait := slices.Contains(rest, "--wait")
	rest = slices.DeleteFunc(rest, func(a string) bool { return a == "--wait" })
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			return refuse(c.err, "config "+sub, "don't know "+a, which)
		}
	}
	file := ""
	if len(rest) > 0 {
		file = rest[0]
	}
	var code int
	switch {
	case sub == "save" && len(rest) < 2:
		code = c.save(file)
	case sub == "load" && len(rest) < 2:
		code = c.load(file)
	case sub == "undo" && len(rest) == 0:
		code = c.undo()
	default:
		return refuse(c.err, "config", "", which)
	}
	if wait && c.ask != nil {
		c.ask("\nPress enter to close this.")
	}
	return code
}

// fail says why nothing was done.
func (c configCmd) fail(sub string, err error) int {
	c.put(c.err, "", "inout config "+sub+": "+err.Error())
	return 1
}

// programHere is whether a program is on this computer, by its name or path.
// Claude Code can be installed without being on PATH.
func programHere(getenv func(string) string, home, name string) bool {
	if name == "claude" {
		_, err := findClaudeBinary(getenv, home)
		return err == nil
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// put prints text on w with prefix in front, folded to the window with the
// lines after the first set in as far.
func (c configCmd) put(w io.Writer, prefix, text string) {
	// Further in than a row, so the end of one can't be taken for another.
	in := strings.Repeat(" ", 2*len(prefix))
	// Wrap would break a line after a dash, and so cut a program's options in
	// two. Text from a file never has this character in it by now.
	const dash = "\ue000"
	text = ansi.Wrap(strings.ReplaceAll(text, "-", dash), max(c.width-len(in), 20), " ")
	lines := strings.Split(strings.ReplaceAll(text, dash, "-"), "\n")
	fmt.Fprintln(w, prefix+strings.Join(lines, "\n"+in))
}

func (c configCmd) say(format string, a ...any) { c.put(c.out, "", fmt.Sprintf(format, a...)) }

// row is one thing under a heading: its name, and what there is to say of it.
func (c configCmd) row(name, text string) {
	if text == "" {
		c.put(c.out, "  ", name)
		return
	}
	c.put(c.out, "  ", name+": "+text)
}

func (c configCmd) heading(text string) { fmt.Fprintln(c.out); c.say("%s", text) }

// path is file as typed or dropped on a terminal, which quotes it or puts a \
// before a space, in full.
func (c configCmd) path(file string) string {
	file = strings.TrimSpace(file)
	if n := len(file); n > 1 && (file[0] == '\'' || file[0] == '"') && file[n-1] == file[0] {
		file = file[1 : n-1]
	} else if _, err := os.Stat(file); err != nil {
		var b strings.Builder
		for i := 0; i < len(file); i++ {
			if file[i] == '\\' && i+1 < len(file) {
				i++
			}
			b.WriteByte(file[i])
		}
		file = b.String()
	}
	if strings.HasPrefix(file, "~/") {
		file = filepath.Join(c.computer.Home, file[2:])
	}
	return file
}

func (c configCmd) save(file string) int {
	data, f, left, err := c.computer.Save()
	if err != nil {
		return c.fail("save", err)
	}
	if file = c.path(file); file == "" {
		file = filepath.Join(c.computer.Home, setupName)
	}
	shown := tilde(file, c.computer.Home)
	if _, err := os.Lstat(file); err == nil {
		// Only a setup is ever written over, and only after a yes.
		if _, err := setupfile.Read(file); err != nil {
			return c.fail("save", fmt.Errorf("%s is already there and isn't a setup, so it was left alone. Give another name", shown))
		}
		if c.ask == nil {
			return c.fail("save", fmt.Errorf("%s is already there. Give another name", shown))
		}
		if !yes(c.ask(shown + " is a setup saved before. Replace it? [y/N]")) {
			c.say("Nothing was saved.")
			return 0
		}
	}
	if err := writeSetup(file, data); err != nil {
		return c.fail("save", err)
	}
	parts, _, _ := settings.Parts(f.Settings)
	c.say("Saved this setup to %s: %s, %s, %s and %s.", shown, count(len(parts), "setting"),
		count(len(f.Folders["themes"]), "theme"), count(len(f.Folders["agents"]), "agent"), count(len(f.Folders["roles"]), "role"))
	var hidden []string
	left = slices.DeleteFunc(left, func(l setupfile.Left) bool {
		if l.Why == setupfile.MayBeSecret {
			hidden = append(hidden, l.What)
		}
		return l.Why == setupfile.MayBeSecret
	})
	if len(hidden) > 0 {
		fmt.Fprintln(c.out)
		c.say("Left out, as they could be passwords: %s. Set them on the other computer, in Settings.", strings.Join(hidden, ", "))
	}
	if len(left) > 0 {
		c.heading("Left out:")
		for _, l := range left {
			c.row(upperFirst(l.What), l.Why)
		}
	}
	fmt.Fprintln(c.out)
	c.say("Copy it to the other computer, then choose \"Load a setup from a file\" in InOut's palette there, or run inout config load with it. It's text: read it through before you give it to anyone, as a password written in words wouldn't be noticed.")
	return 0
}

// writeSetup writes the file in one step, only for its owner to read.
func writeSetup(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".inout-setup-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func count(n int, what string) string {
	switch n {
	case 0:
		return "no " + what + "s"
	case 1:
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func yes(answer string) bool {
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func (c configCmd) load(file string) int {
	if file == "" {
		if c.ask == nil {
			return refuse(c.err, "config load", "it needs the file to load", configLoadUsage)
		}
		c.say("Which file has the setup? Type its path, or drag the file here.")
		if file = c.ask(">"); file == "" {
			c.say("Nothing was changed.")
			return 0
		}
	}
	file = c.path(file)
	f, err := setupfile.Read(file)
	if err != nil {
		return c.fail("load", fmt.Errorf("%s: %w. Nothing was changed", tilde(file, c.computer.Home), err))
	}
	plan, err := c.computer.Plan(f)
	if err != nil {
		return c.fail("load", fmt.Errorf("%w. Nothing was changed", err))
	}
	c.show(plan)
	if plan.Nothing() {
		c.heading("There is nothing to change: this computer already has the rest.")
		return 0
	}
	fmt.Fprintln(c.out)
	own, yours, err := c.agreedToLoad(plan)
	if err != nil {
		return c.fail("load", fmt.Errorf("%w. Nothing was changed", err))
	}
	if !own {
		if !yours {
			c.say("Nothing was changed.")
			return 0
		}
		return c.loadNow(plan)
	}
	if c.ask == nil {
		c.say("Nothing was changed. This only showed what loading it would do, as there is no terminal here to ask you on.")
		return 0
	}
	texts := slices.ContainsFunc(plan.Runs, func(r setupfile.Run) bool { return r.Text != "" })
	q := "Load it? [y/N]"
	if texts {
		q = "Load it? y loads it, r shows the roles in full first, enter leaves everything as it is:"
	}
	c.say("Nothing has changed yet. If you load it, what is here now is kept and inout config undo puts it back. Open tabs carry on.")
	answer := c.ask(q)
	for texts && strings.EqualFold(answer, "r") {
		for _, r := range plan.Runs {
			if r.Text != "" {
				c.heading("--- " + r.What + " ---")
				fmt.Fprintln(c.out, strings.TrimSpace(r.Text))
			}
		}
		fmt.Fprintln(c.out)
		answer = c.ask(q)
	}
	if !yes(answer) {
		c.say("Nothing was changed.")
		return 0
	}
	return c.loadNow(plan)
}

// agreedToLoad asks in InOut's window about plan, unless the command is the
// user's own. What a role tells an agent shows there at a key.
func (c configCmd) agreedToLoad(plan setupfile.Plan) (own, yes bool, err error) {
	var said, roles strings.Builder
	in := configCmd{out: &said, width: 1000} // the window wraps it
	plan.Left, plan.Kept = nil, nil          // nothing of these changes
	in.show(plan)
	for _, r := range plan.Runs {
		if r.Text != "" {
			roles.WriteString("\n\n--- " + r.What + " ---\n" + strings.TrimSpace(r.Text))
		}
	}
	return c.agreed("Load this setup?", strings.TrimSpace(said.String()), roles.String(), "load it")
}

// agreed is agreedUnlessOwn for the settings folder. more is what only shows at
// a key.
func (c configCmd) agreed(title, body, more, yes string) (bool, bool, error) {
	q := question{Title: title, Body: body, Yes: yes}
	if more != "" {
		q.Whole = body + more
	}
	own, ok, err := agreedUnlessOwn(context.Background(), c.tab, q, c.computer.ConfigDir)
	if !own && !ok && strings.Count(body, "\n") > longQuestion {
		c.say("If the question was too long for InOut's window, run this in a shell you opened yourself.")
	}
	return own, ok, err
}

// longQuestion is how many lines may not fit in InOut's window, where a question
// that's cut off can't be agreed to.
const longQuestion = 20

// loadNow loads plan and says what comes of it.
func (c configCmd) loadNow(plan setupfile.Plan) int {
	if err := c.computer.Load(plan); err != nil {
		return c.fail("load", err)
	}
	c.say("Loaded. An open InOut takes it in a few seconds.")
	for _, when := range []struct {
		applies settings.Applies
		says    string
	}{{settings.NewTabs, "For tabs opened from now on"}, {settings.NextStart, "When InOut's server next starts"}} {
		var names []string
		for _, s := range plan.Settings {
			if s.Applies == when.applies {
				names = append(names, s.What)
			}
		}
		if len(names) > 0 {
			c.say("%s: %s.", when.says, strings.Join(names, ", "))
		}
	}
	c.say("To put back what was here, choose \"Undo the last setup loaded\" in the palette, or run inout config undo.")
	return 0
}

func (c configCmd) runs(runs []setupfile.Run) {
	for _, r := range runs {
		c.row(upperFirst(r.What), r.Does)
	}
}

// show is the plan in words.
func (c configCmd) show(p setupfile.Plan) {
	from := "A setup"
	if p.From.OS != "" {
		from += " from " + p.From.OS
	}
	if p.From.Saved != "" {
		from += ", saved " + p.From.Saved
	}
	c.say("%s.", from)
	if len(p.Settings)+len(p.Files) > 0 {
		c.heading("It would change these here:")
		for _, s := range p.Settings {
			c.row(s.What, s.Was+" → "+s.Now)
		}
		for _, f := range p.Files {
			says := "new"
			switch f.Was {
			case "":
			case "yours here":
				says = "replaces the different one you have here"
			default:
				says = "replaces " + f.Was
			}
			if !strings.HasPrefix(f.What, "role ") && f.Now != "" {
				says += " (" + f.Now + ")"
			}
			c.row(upperFirst(f.What), says)
		}
	}
	if len(p.Runs) > 0 {
		c.heading("These start programs, or tell an agent what to do. Only say yes if you trust where the file came from:")
		c.runs(p.Runs)
	}
	if len(p.Left) > 0 {
		c.heading("These don't fit here, so what this computer has stays. To get one, put right what's missing and load the file again:")
		for _, l := range p.Left {
			c.row(upperFirst(l.What), l.Why)
		}
	}
	if len(p.Kept) > 0 {
		c.heading("These are only set on this computer, and stay:")
		for _, k := range p.Kept {
			c.row(upperFirst(k.What), k.Now)
		}
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// agreedToUndo asks in InOut's window about back, unless the command is the
// user's own. The files that come back show there at a key.
func (c configCmd) agreedToUndo(back setupfile.Back) (own, yes bool, err error) {
	var said, files strings.Builder
	in := configCmd{out: &said, width: 1000}
	for _, s := range back.Settings {
		in.row(s.What, s.Was+" → "+s.Now)
	}
	for _, f := range back.Files {
		in.row(f, "")
	}
	if len(back.Runs) > 0 {
		in.heading("These start programs, or tell an agent what to do:")
		in.runs(back.Runs)
	}
	for _, f := range back.Texts {
		if strings.HasPrefix(f.What, "agents/") || strings.HasPrefix(f.What, "roles/") {
			in.heading("An agent's file says which program to start, and a role's what an agent is told. Read the ones coming back before you say yes.")
			break
		}
	}
	if len(back.Unread) > 0 {
		in.heading("In settings.json before or after, and this InOut can't read them: " + strings.Join(back.Unread, ", ") + ".")
	}
	if len(back.Edited) > 0 {
		in.heading("Changed since the setup was loaded: " + strings.Join(back.Edited, ", ") + ". Undoing it takes those changes out too.")
	}
	for _, f := range back.Texts {
		files.WriteString("\n\n--- " + f.What + " ---\n" + strings.TrimSpace(f.Now))
	}
	return c.agreed("Undo the last setup loaded?", strings.TrimRight(said.String(), "\n"), files.String(), "undo it")
}

func (c configCmd) undo() int {
	back, err := c.computer.Back()
	if err != nil {
		return c.fail("undo", err)
	}
	if len(back.Files) == 0 {
		c.say("Everything is already as it was before the last setup was loaded.")
		return 0
	}
	own, yours, err := c.agreedToUndo(back)
	switch {
	case err != nil:
		return c.fail("undo", fmt.Errorf("%w. Nothing was changed", err))
	case !own && !yours:
		c.say("Nothing was changed.")
		return 0
	}
	if own && len(back.Edited) > 0 {
		c.say("Changed since the setup was loaded: %s. Undoing it takes those changes out too.", strings.Join(back.Edited, ", "))
		if c.ask == nil {
			c.say("Nothing was changed. There is no terminal here to ask you on.")
			return 1
		}
		if !yes(c.ask("Undo it anyway? [y/N]")) {
			c.say("Nothing was changed.")
			return 0
		}
	}
	if err := c.computer.Undo(back); err != nil {
		return c.fail("undo", err)
	}
	c.say("Done:")
	for _, f := range back.Files {
		c.row(f, "")
	}
	c.say("To have the loaded setup again, run this once more.")
	return 0
}
