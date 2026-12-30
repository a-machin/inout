package setupfile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// Change is one thing loading a setup would change here. Its text is safe to
// print.
type Change struct {
	What     string // "Theme", "role critic"
	Was, Now string // for a file, Was is "" when it's new
	Applies  settings.Applies
	Costs    string // what turning it on uses of the user's plan, "" for nothing
}

// Run is something a setup would have InOut start, or tell what it starts.
type Run struct {
	What, Does string
	Text       string // all of it, when Does is only a summary
}

// Plan is what loading a setup would do here.
type Plan struct {
	From     From
	Settings []Change
	Files    []Change
	Runs     []Run
	Left     []Left   // doesn't fit here
	Kept     []Change // only this computer has it (What and Now)
	writes   []write
}

// Nothing is whether loading it would change nothing.
func (p Plan) Nothing() bool { return len(p.writes) == 0 }

// Plan works out what loading f would do, and changes nothing. The error is
// for settings here that can't be read.
func (c Computer) Plan(f File) (Plan, error) {
	plan := Plan{From: From{OS: clean(f.From.OS), InOut: clean(f.From.InOut), Saved: clean(f.From.Saved)}}
	was, err := os.ReadFile(c.settingsFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Plan{}, err
	}
	var here []settings.Part
	if len(was) > 0 {
		if here, _, err = settings.Parts(was); err != nil {
			return Plan{}, fmt.Errorf("settings.json here can't be read, so nothing can be added to it: %w", err)
		}
	}
	given, unknown, err := settings.Parts(f.Settings)
	if err != nil {
		return Plan{}, err
	}

	// The files first, as a setting can name one of them.
	staged, err := os.MkdirTemp("", "inout-setup-")
	if err != nil {
		return Plan{}, err
	}
	defer os.RemoveAll(staged)
	if err := c.files(&plan, f, staged); err != nil {
		return Plan{}, err
	}

	given, left := c.agentAndModel(given, here, staged)
	plan.Left = append(plan.Left, left...)

	declared := c.declared()
	var use []settings.Part
	for _, p := range given {
		why := p.Wrong
		if why == "" {
			why = c.misfit(p, staged)
		}
		if why != "" {
			plan.Left = append(plan.Left, Left{label(p), Said(clean(why))})
			continue
		}
		at := slices.IndexFunc(here, func(h settings.Part) bool { return samePart(h, p) })
		inFile, kept := p, false
		if f.promptLeft(p) {
			mine, err := settings.RawValue(c.settingsFile(), "standingProjects")
			if err != nil {
				return Plan{}, err
			}
			if p, kept = keepPrompt(p, mine); p.Wrong != "" {
				plan.Left = append(plan.Left, Left{label(inFile), "the one here has a prompt InOut can't read, which this would write over"})
				continue
			} else if kept {
				plan.Kept = append(plan.Kept, Change{What: promptOf(p), Now: "the file doesn't have it, as it may have a password in it"})
			} else {
				plan.Left = append(plan.Left, Left{promptOf(p), "the file doesn't have it, as it may have a password in it, and there is none here to keep. Write one in Settings here"})
			}
		}
		now := p.Default()
		if at >= 0 && here[at].Wrong == "" {
			now = here[at].Value()
		}
		if reflect.DeepEqual(now, p.Value()) {
			continue
		}
		use = append(use, p)
		change := changed(p, showHere(p, now, declared), show(p, p.Value(), declared))
		if p.Setting.Name == "theme" && !change.unsaid() {
			change = themeChange(p, now, p.Value(), nameIn(c.ConfigDir), nameIn(staged))
		}
		plan.Settings = append(plan.Settings, change)
		plan.Runs = addRuns(plan.Runs, inFile, change, declared, false)
		if kept { // the prompt itself isn't said, as it may have a password in it
			plan.Runs[len(plan.Runs)-1].Does += ". It's first told what it is now"
		}
	}
	for _, name := range unknown {
		plan.Left = append(plan.Left, Left{Said(clean(name)), "this InOut has no setting called that"})
	}
	for _, name := range f.Unknown {
		plan.Left = append(plan.Left, Left{clean(name), "this InOut doesn't know what that is, so a newer one may have saved it"})
	}
	for _, h := range here {
		if h.Wrong != "" || slices.ContainsFunc(given, func(p settings.Part) bool { return samePart(h, p) }) {
			continue
		}
		if !reflect.DeepEqual(h.Value(), h.Default()) {
			kept := Change{What: label(h), Now: showHere(h, h.Value(), declared)}
			if h.Setting.Name == "theme" && !kept.unsaid() {
				kept.Now = themeWords(h.Value(), nameIn(c.ConfigDir))
			}
			plan.Kept = append(plan.Kept, kept)
		}
	}
	if len(use) > 0 {
		text, err := settings.Join(was, use)
		if err != nil {
			return Plan{}, err
		}
		// Last, so the theme it names is there when InOut reads it.
		plan.writes = append(plan.writes, write{Path: "settings.json", Existed: was != nil, Was: was, Now: text, mode: 0o644})
	}
	return plan, nil
}

// nameIn is what the theme with an id is called, going by the files in dir, a
// config folder. One that can't be read has only its id.
func nameIn(dir string) func(id string) string {
	return func(id string) string {
		if r, err := theme.Load(dir, id); err == nil {
			return clean(Said(theme.CleanName(r.Name))) // an agent reads this too
		}
		return clean(id)
	}
}

// themeWords is the theme setting's value v with the themes' own names.
func themeWords(v any, name func(id string) string) string {
	c, _ := v.(settings.ThemeChoice)
	if c.Pair() {
		return name(c.For(true)) + " when it's light, " + name(c.For(false)) + " when it's dark"
	}
	return name(c.For(false))
}

// unsaid reports whether a value of c's isn't shown, as it could be a password.
func (c Change) unsaid() bool { return c.Was == NotSaid || c.Now == NotSaid || c.Now == anotherValue }

// themeChange is changed for the theme p. Two themes with one name have their
// ids too.
func themeChange(p settings.Part, was, now any, nameWas, nameNow func(id string) string) Change {
	before, after := themeWords(was, nameWas), themeWords(now, nameNow)
	if before == after {
		id := func(name func(string) string) func(string) string {
			return func(id string) string { return name(id) + " (" + clean(id) + ")" }
		}
		before, after = themeWords(was, id(nameWas)), themeWords(now, id(nameNow))
	}
	return changed(p, before, after)
}

// hiddenValue is said for a plugin's value that could be a secret, as what a
// setup would change is printed where others may see it.
const hiddenValue = "set, not shown"

// anotherValue is what one that isn't shown becomes, when that isn't either.
const anotherValue = "another, not shown"

// pluginsRun is there when a plugin's settings change, as only the plugin
// knows what they do.
var pluginsRun = Run{What: "Extra plugin settings", Does: "a plugin does what its settings say, the ones not shown here too, which can include starting a program. They're in the file, if you want to read them first"}

// addRuns is runs with what p, set as change says, can start. declared is nil
// for one that's taken out, as the program it has isn't one that will run. back
// is for an undo, where p was on this computer before.
func addRuns(runs []Run, p settings.Part, change Change, declared settings.PluginSettings, back bool) []Run {
	if p.Setting.Runs {
		runs = append(runs, Run{What: change.What, Does: change.Now})
	}
	if p.Setting.Name == "standingProjects" {
		runs = append(runs, standingRun(p, back))
	}
	if p.Setting.Name == "plugins" {
		runs = append(runs, pluginPrograms(p, declared, back)...)
	}
	if p.Setting.Name == "plugins" && !slices.Contains(runs, pluginsRun) {
		runs = append(runs, pluginsRun)
	}
	return runs
}

// changed is setting p going from was to now, both in words.
func changed(p settings.Part, was, now string) Change {
	change := Change{What: label(p), Was: was, Now: now, Applies: p.Setting.Applies}
	if on, _ := p.Value().(bool); on && p.Setting.Costs {
		change.Costs = p.Setting.About
	}
	if change.Was == change.Now && (change.Now == hiddenValue || change.Now == NotSaid) {
		change.Now = anotherValue
	} else if change.Was == change.Now { // a standing project's prompt, say
		change.Now += ", with other details than here"
	}
	return change
}

func samePart(a, b settings.Part) bool {
	if a.Setting.Name == "standingProjects" { // which go by name whatever its case
		return strings.EqualFold(a.Name(), b.Name())
	}
	return a.Name() == b.Name()
}

// files plans f's themes, roles and so on, leaving in staged, a config
// folder, what would be here afterwards.
func (c Computer) files(plan *Plan, f File, staged string) error {
	for _, kind := range folders {
		from, to := filepath.Join(c.ConfigDir, kind.name), filepath.Join(staged, kind.name)
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		stage := func(id string, data []byte) error {
			return os.WriteFile(filepath.Join(to, id+kind.ext), data, 0o600)
		}
		// restage puts back what is here as id, if anything is.
		restage := func(id string) error {
			data, err := readFile(filepath.Join(from, id+kind.ext))
			if err != nil {
				return os.Remove(filepath.Join(to, id+kind.ext))
			}
			return stage(id, data)
		}
		entries, err := os.ReadDir(from)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		var here []string
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), kind.ext)
			if !ok || !goodID().MatchString(id) {
				continue
			}
			if data, err := readFile(filepath.Join(from, e.Name())); err == nil {
				here = append(here, id)
				if err := stage(id, data); err != nil {
					return err
				}
			}
		}
		items := slices.Clone(f.Folders[kind.name])
		for _, item := range items {
			if err := stage(item.ID, item.Data); err != nil {
				return err
			}
		}
		// One that won't do is left out, which can be what another needed, so
		// they're gone over again until all that are left will.
		for again := true; again; {
			again = false
			for i, item := range items {
				err := kind.check(staged, item.ID, item.Data)
				if err == nil && kind.needs != nil {
					err = kind.needs(c, staged, item.ID, item.Data, items)
				}
				if err == nil {
					continue
				}
				plan.Left = append(plan.Left, Left{kind.one + " " + item.ID, c.whyNot(err, staged, kind, item.ID)})
				if err := restage(item.ID); err != nil {
					return err
				}
				items, again = slices.Delete(items, i, i+1), true
				break
			}
		}
		for _, item := range items {
			path := filepath.Join(kind.name, item.ID+kind.ext)
			was, err := os.ReadFile(filepath.Join(c.ConfigDir, path))
			existed := err == nil
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if existed && (bytes.Equal(was, item.Data) || kind.ext == ".json" && sameJSON(was, item.Data)) {
				continue
			}
			about := clean(kind.about(item.ID, item.Data))
			change := Change{What: kind.one + " " + item.ID, Now: about}
			switch {
			case existed && kind.ours(item.ID, was):
				change.Was = "InOut's own"
			case existed:
				change.Was = "yours here"
			}
			plan.Files = append(plan.Files, change)
			if kind.run != nil {
				run := kind.run(c, staged, item.ID, item.Data)
				run.What = change.What
				plan.Runs = append(plan.Runs, run)
			}
			plan.writes = append(plan.writes, write{Path: path, Existed: existed, Was: was, Now: item.Data, mode: kind.mode})
		}
		var changed []Run
		if kind.name == "agents" {
			changed = c.changedAgents(staged, here, items)
			plan.Runs = append(plan.Runs, changed...)
		}
		for _, id := range here {
			if slices.ContainsFunc(changed, func(r Run) bool { return r.What == kind.one+" "+id }) {
				continue
			}
			if slices.ContainsFunc(f.Folders[kind.name], func(i Item) bool { return strings.EqualFold(i.ID, id) }) {
				continue
			}
			if data, err := readFile(filepath.Join(from, id+kind.ext)); err == nil && !kind.ours(id, data) {
				plan.Kept = append(plan.Kept, Change{What: kind.one + " " + id})
			}
		}
	}
	return nil
}

// readFile is an ordinary file under 1 MB: a pipe would never end.
func readFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errors.New("not a file under 1 MB")
	}
	return os.ReadFile(path)
}

// misfit is why p can't work on this computer, "" when it can. staged is the
// config folder as it would be.
func (c Computer) misfit(p settings.Part, staged string) string {
	if p.Setting.Runs {
		name, _ := p.Value().(string)
		if words, ok := p.Value().([]string); ok && len(words) > 0 {
			name = words[0]
		}
		if !c.Program(name) {
			return clean(name) + " isn't on this computer"
		}
	}
	switch p.Setting.Name {
	case "theme":
		chosen, _ := p.Value().(settings.ThemeChoice)
		for _, light := range []bool{true, false} {
			if _, err := theme.Load(staged, chosen.For(light)); err != nil {
				return c.whyNot(err, staged, folders[0], chosen.For(light))
			}
		}
	case "plugins":
		if !c.Plugin(p.Entry[0]) {
			return "that plugin isn't installed here"
		}
	case "standingProjects":
		var e settings.StandingProject
		_ = json.Unmarshal(p.Raw, &e) // it read a moment ago
		if e.Cwd != "" {
			dir := e.Cwd
			if dir == "~" || strings.HasPrefix(dir, "~/") {
				dir = c.Home + dir[1:]
			}
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return "there is no folder " + e.Cwd + " here"
			}
		}
		if e.Role != "" {
			if _, err := roles.Load(filepath.Join(staged, "roles"), e.Role); err != nil {
				return "there is no role " + e.Role + " here"
			}
		}
	}
	return ""
}

// pluginPrograms are the programs in p, a plugin's setting or all of one's,
// each whole: whoever says yes has to see what would run. back is for an undo,
// which says one that looks like it has a password is there but not what it is.
func pluginPrograms(p settings.Part, declared settings.PluginSettings, back bool) (out []Run) {
	add := func(name, what string, raw json.RawMessage) {
		var program string
		if declared[name].Runs && json.Unmarshal(raw, &program) == nil && program != "" {
			does := "the plugin runs " + quoted(program)
			if back && LooksSecret(name, raw) {
				does = "the plugin runs a program that's " + NotSaid
			}
			out = append(out, Run{What: what, Does: does})
		}
	}
	name := dotted(p)
	add(name, label(p), p.Raw)
	if len(p.Entry) == 1 {
		inside, _ := settings.Entries(p.Raw)
		for _, one := range inside {
			add(name+"."+one.Name, label(p)+" "+clean(one.Name), one.Value)
		}
	}
	return out
}

func standingRun(p settings.Part, back bool) Run {
	var e settings.StandingProject
	_ = json.Unmarshal(p.Raw, &e)
	does := "each time InOut's server starts, it starts a Claude session for this if there isn't one"
	if back && LooksSecret(dotted(p), p.Raw) {
		return Run{What: label(p), Does: does + ". The rest is " + NotSaid}
	}
	if e.Cwd != "" {
		does += ", in " + clean(e.Cwd)
	}
	if e.Cwd != "" && (e.Home == nil || *e.Home) {
		does += " as the main agent of the repo there, if it's in one that has none"
	}
	if e.Role != "" {
		does += ", as the role " + clean(e.Role)
	}
	switch {
	case e.Prompt == "":
	case back && mayHaveSecret(e.Prompt):
		does += ". What the session is first told is " + PromptNotSaid
	default:
		does += ". The session is first told: " + quoted(e.Prompt)
	}
	return Run{What: label(p), Does: does}
}

// label is what p is called in what's shown: the settings page's name for
// it, and the entry's.
func label(p settings.Part) string {
	if p.Entry == nil {
		return p.Setting.Label
	}
	entry := Said(clean(strings.Join(p.Entry, " ")))
	switch p.Setting.Name {
	case "keys":
		return "Shortcut for " + entry
	case "contextWindows":
		return "How much " + entry + " can hold"
	case "plugins":
		return "Plugin " + Said(clean(strings.Join(p.Entry, ", ")))
	case "standingProjects":
		return "Always-there project " + entry
	}
	return p.Setting.Label + " " + entry
}

// show is v, a value of p's, in the settings page's words. A plugin's that
// declared doesn't say may be shown isn't.
func show(p settings.Part, v any, declared settings.PluginSettings) string {
	if p.Setting.Name == "plugins" && v != nil {
		if raw, err := json.Marshal(v); err != nil || !declared.Shows(dotted(p), raw) {
			return hiddenValue
		}
	}
	if p.Entry == nil && p.Setting.Choices != nil {
		for _, c := range p.Setting.Choices() {
			if c.Value == v {
				return clean(c.Label)
			}
		}
	}
	switch v := v.(type) {
	case nil: // a table's entry that isn't there
		switch p.Setting.Name {
		case "standingProjects":
			return "no such project"
		case "plugins":
			return "the plugin's default"
		}
		return "InOut's default"
	case string:
		if v == "" && p.Setting.Name == "agent" {
			return agent.Default
		}
		if p.Setting.Name == "keys" && p.Entry != nil {
			return clean(keyWords(v))
		}
		if v == "" && p.Setting.Unset != "" {
			return p.Setting.Unset
		}
		if v == "" {
			return "nothing"
		}
		return clean(v)
	case int:
		if p.Entry == nil {
			return p.Setting.Count(v)
		}
		return strconv.Itoa(v)
	case []string:
		quoted := make([]string, len(v))
		for i, w := range v {
			if quoted[i] = clean(w); w == "" || strings.ContainsFunc(w, unicode.IsSpace) || strings.ContainsAny(w, "\"'\\") || strings.ContainsAny(w[len(w)-1:], ".,:;") {
				quoted[i] = cleanText(strconv.Quote(w))
			}
		}
		return strings.Join(quoted, " ")
	case settings.ThemeChoice:
		return themeWords(v, clean)
	}
	if p.Setting.Name == "standingProjects" {
		var e settings.StandingProject
		if raw, err := json.Marshal(v); err == nil && json.Unmarshal(raw, &e) == nil {
			if e.Cwd != "" {
				return "in " + clean(e.Cwd)
			}
			return "in a new folder InOut makes for it"
		}
	}
	raw, err := marshal(v)
	if err != nil {
		return "?"
	}
	return clean(string(raw))
}

// keyWords is an entry of the keys setting, with a key it takes away said
// rather than written "none", which is the file's word for it.
func keyWords(text string) string {
	o, err := keyname.ParseOwn(text)
	switch {
	case err != nil:
		return text
	case o.HasDirect && o.HasAfter && o.Direct == "" && o.After == "":
		return "no key"
	case !o.HasAfter && o.Direct == "":
		return "no key at any time"
	}
	var out []string
	if o.HasDirect {
		out = append(out, cmp.Or(o.Direct, "no key at any time"))
	}
	if o.HasAfter && o.After == "" {
		out = append(out, "no key after the prefix")
	} else if o.HasAfter {
		out = append(out, "prefix "+o.After)
	}
	return strings.Join(out, ", ")
}

// clean is text from a file on one line, with nothing a terminal would act on
// or that hides what it says.
func clean(s string) string {
	return strings.Join(strings.Fields(cleanText(s)), " ")
}

// quoted is text from a file that says what it likes, marked off from
// InOut's own words.
func quoted(s string) string { return `"` + strings.ReplaceAll(clean(s), `"`, "'") + `"` }

// cleanText is clean, keeping its lines. A character that wouldn't show is
// written out, as Claude would still read it.
func cleanText(s string) string {
	var b strings.Builder
	rs := append([]rune(s), 0)
	var before rune
	for i, r := range rs[:len(rs)-1] {
		// The two that emoji are made with: one FE0F after a symbol, and a
		// joiner between two.
		emoji := r == '\ufe0f' && (unicode.In(before, unicode.So, unicode.Sk, unicode.Sm) || before != 0 && strings.ContainsRune("#*0123456789", before)) ||
			r == '\u200d' && (unicode.In(before, unicode.So, unicode.Sk) || before == '\ufe0f') && unicode.In(rs[i+1], unicode.So, unicode.Sm)
		switch {
		case emoji:
			b.WriteRune(r)
		case r == '\n':
			b.WriteRune(r)
		case r == '\u2800' || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			fmt.Fprintf(&b, "<U+%04X>", r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case !unicode.IsPrint(r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
		before = r
	}
	return b.String()
}
