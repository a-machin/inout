// Package keys names the app's actions and the keys that reach them: direct
// keys, the prefix and what follows it, and the moves every list uses.
package keys

import (
	"log"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/settings"
)

// Action is something a key can do. Its string is the name used in the
// settings file's "keys".
type Action string

const (
	NewTab       Action = "new-tab"
	NewClaudeTab Action = "new-claude-tab"
	// ReopenTab reopens the tab that closed most recently.
	ReopenTab Action = "reopen-tab"
	// TabHistory drops the list of recently closed tabs, to reopen one.
	TabHistory     Action = "tab-history"
	NextTab        Action = "next-tab"
	PrevTab        Action = "prev-tab"
	MoveTabEarlier Action = "move-tab-earlier"
	MoveTabLater   Action = "move-tab-later"
	CloseTab       Action = "close-tab"
	RenameTab      Action = "rename-tab"
	// ReloadTab moves the tab onto the build now installed, and
	// ReloadAllTabs every tab; both ask first.
	ReloadTab     Action = "reload-tab"
	ReloadAllTabs Action = "reload-all-tabs"
	CopyMode      Action = "copy-mode"
	// TabBar, Home and FocusPanel have no keys and aren't in All: the tab
	// bar, Home and the docked panel are off the screen in the redesign.
	// Their code stays until 3J deletes it, and a settings file naming
	// them has the names set aside as any unknown name is.
	TabBar  Action = "tab-bar"
	Palette Action = "palette"
	Rail    Action = "rail"
	Zoom    Action = "zoom"
	Float   Action = "float"
	Detach  Action = "detach"
	QuitAll Action = "quit-all"
	Help    Action = "help"
	// GoToNeedsYou goes to the tab a toast is about while one shows, else
	// to the tab waiting longest on A.
	GoToNeedsYou Action = "go-to-needs-you"
	// Notifications opens the list of past toasts and notes from every tab.
	Notifications Action = "notifications"
	// Pins drops the list of the focused tab's pins; PinCopied pins what
	// the mouse last copied.
	Pins      Action = "pins"
	PinCopied Action = "pin-copied"
	// FocusPanel moved focus between a tab and the panel docked beside it
	// (no key in the redesign: see TabBar).
	FocusPanel Action = "focus-panel"
	// ReloadSettings reads settings.json again and applies it, for a hand
	// edit of the file. It has no key of its own: the palette runs it.
	ReloadSettings Action = "reload-settings"
	// Settings drops the settings page, to change settings.json from inside
	// InOut.
	Settings Action = "settings"
	// Harness drops down the harness for where you are, or puts it away:
	// the project's main agent inside a project, the top-level harness
	// otherwise.
	Harness Action = "harness"
	// TopHarness drops down the top-level harness, inside a project too.
	TopHarness Action = "top-harness"
	// Home showed the home page: the top level and every project as one
	// tree (no key in the redesign: see TabBar).
	Home Action = "home"
	// ProjectPicker drops the list of projects, to switch the window to one
	// (or the top level).
	ProjectPicker Action = "project-picker"
	// MoveTab drops the list of projects, to move the tab (and every tab
	// under it) to one, or to the top level. m does it in the tab bar and on
	// the home page.
	MoveTab Action = "move-tab"
	// Forum goes to the window's project's forum tab, opening it when it
	// isn't open. The top level has no forum.
	Forum Action = "forum"

	// SendToTab sends the key to the tab: the prefix pressed twice, or a
	// direct key pressed after the prefix.
	SendToTab Action = "send-to-tab"

	// FocusLeft, FocusDown, FocusUp and FocusRight move focus to the block
	// that way, from any block, the terminal included; FocusList moves it
	// to column 2's list.
	FocusLeft  Action = "focus-left"
	FocusDown  Action = "focus-down"
	FocusUp    Action = "focus-up"
	FocusRight Action = "focus-right"
	FocusList  Action = "focus-list"

	// RecordFloat shows Claude's record for the open session, and Notes
	// its notes. Until 1E and 1F build their floats, each runs the notes
	// plugin's command that has the key today (Forward).
	RecordFloat Action = "record-float"
	Notes       Action = "notes"
)

// forwards is the plugin command each window action runs until its own
// behaviour is built. The plugin's manifest still gives that command the
// same key; the action holds it, so the manifest's entry is set aside
// without a word, as nothing changes for A.
var forwards = map[Action]string{RecordFloat: "notes.record", Notes: "notes.open"}

// Forward is the plugin command a runs in its place, "" for none.
func (a Action) Forward() string { return forwards[a] }

// The actions of the keys inside a list block (Keymap.List and the moves
// keys.Nav reads), given to the focused block's Do. A block that doesn't
// take one leaves it to the shell: list-down and list-up at the end of a
// list move focus to the block below or above, list-back goes back to the
// terminal, and an action phase 1 hasn't built yet shows a notice saying so.
const (
	ListDown   Action = "list-down"   // j, down (with a count)
	ListUp     Action = "list-up"     // k, up
	ListTop    Action = "list-top"    // gg
	ListBottom Action = "list-bottom" // G
	ListOpen   Action = "list-open"   // enter: the block decides whether that folds a heading
	ListFold   Action = "list-fold"   // space, za
	ListBack   Action = "list-back"   // esc, q
	Search     Action = "search"      // /
	NewProject Action = "new-project" // n, in column 1
	Archive    Action = "archive"     // a
	Restore    Action = "restore"     // u, in Archived
	Record     Action = "record"      // o: Claude's record for the highlighted session
	NextLink   Action = "next-link"   // tab, in the Session block
	PrevLink   Action = "prev-link"   // shift+tab
)

// MoveItem is m in a list: the same move as MoveTab, from the highlighted row.
const MoveItem = MoveTab // m

// listKeys is the keys inside a list block that aren't moves. m, x and r
// are today's move, close and rename; J and K move the tab, as
// ctrl+alt+arrows do. 1-9 are added by List.
var listKeys = map[string]Action{
	"enter": ListOpen, "space": ListFold, "esc": ListBack, "q": ListBack,
	"/": Search, "n": NewProject, "m": MoveTab, "a": Archive, "u": Restore,
	"x": CloseTab, "r": RenameTab, "o": Record, "tab": NextLink, "shift+tab": PrevLink,
	"J": MoveTabLater, "K": MoveTabEarlier,
}

// GoToTab is the action for tab n, 1 to 9.
func GoToTab(n int) Action { return Action("go-to-tab-" + strconv.Itoa(n)) }

// TabNumber is n for GoToTab(n), or 0 for any other action.
func (a Action) TabNumber() int {
	rest, ok := strings.CutPrefix(string(a), "go-to-tab-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 || n > 9 {
		return 0
	}
	return n
}

var labels = map[Action]string{
	NewTab:         "New tab",
	NewClaudeTab:   "New Claude tab",
	ReopenTab:      "Reopen closed tab",
	TabHistory:     "Tab history",
	NextTab:        "Next tab",
	PrevTab:        "Previous tab",
	MoveTabEarlier: "Move tab up",
	MoveTabLater:   "Move tab down",
	CloseTab:       "Close tab",
	RenameTab:      "Rename tab",
	ReloadTab:      "Reload tab",
	ReloadAllTabs:  "Reload all tabs",
	CopyMode:       "Copy mode",
	TabBar:         "Tab bar",
	Palette:        "Command palette",
	Rail:           "Rail mode",
	Zoom:           "Zoom",
	Float:          "Floating space",
	Detach:         "Detach",
	QuitAll:        "Quit InOut",
	Help:           "Help",
	GoToNeedsYou:   "Go to what needs me",
	Notifications:  "Notifications",
	Pins:           "Pins",
	PinCopied:      "Pin copied text",
	SendToTab:      "Send the key to the tab",
	FocusPanel:     "Focus the panel",
	ReloadSettings: "Reload settings",
	Settings:       "Settings",
	Harness:        "Harness",
	TopHarness:     "Top-level harness",
	Home:           "Home",
	ProjectPicker:  "Switch project",
	MoveTab:        "Move tab to project",
	Forum:          "Forum",
	FocusLeft:      "Focus the block left",
	FocusDown:      "Focus the block below",
	FocusUp:        "Focus the block above",
	FocusRight:     "Focus the block right",
	FocusList:      "Focus column 2",
	ListDown:       "Down",
	ListUp:         "Up",
	ListTop:        "Top",
	ListBottom:     "Bottom",
	ListOpen:       "Open",
	ListFold:       "Fold",
	ListBack:       "Back to the terminal",
	Search:         "Search",
	NewProject:     "New project",
	Archive:        "Archive",
	Restore:        "Restore",
	Record:         "Claude's record",
	NextLink:       "Next link",
	PrevLink:       "Previous link",
	RecordFloat:    "Claude's record",
	Notes:          "Notes",
}

// Label is the action's name as the popup and the palette show it.
func (a Action) Label() string {
	if n := a.TabNumber(); n > 0 {
		return "Go to tab " + strconv.Itoa(n)
	}
	if l, ok := labels[a]; ok {
		return l
	}
	return string(a)
}

// All is every action a user can pick, in the order the popup and palette list them.
func All() []Action {
	out := []Action{NewTab, NewClaudeTab, ReopenTab, GoToNeedsYou, ProjectPicker, MoveTab, Forum, Harness, TopHarness, Notifications, TabHistory, NextTab, PrevTab, MoveTabEarlier, MoveTabLater}
	for n := 1; n <= 9; n++ {
		out = append(out, GoToTab(n))
	}
	return append(out, CloseTab, RenameTab, ReloadTab, ReloadAllTabs, CopyMode, Pins, PinCopied, FocusLeft, FocusDown, FocusUp, FocusRight, FocusList, Notes, RecordFloat, Palette, Float, Rail, Zoom, Help, Settings, ReloadSettings, Detach, QuitAll)
}

// defaultDirect is each action's direct keys, in the order the strip lists them.
var defaultDirect = []struct {
	action Action
	keys   []string
	short  string // the strip's label
}{
	{Float, []string{`ctrl+\`}, "float"},
	{NewTab, []string{"ctrl+t"}, "new"},
	{ReopenTab, []string{"ctrl+shift+t"}, "reopen closed"},
	{NextTab, []string{"ctrl+shift+n", `ctrl+shift+\`}, "next"},
	{PrevTab, []string{"ctrl+shift+p"}, "previous"},
	{MoveTabEarlier, []string{"ctrl+alt+up", "ctrl+alt+left"}, "move tab up"},
	{MoveTabLater, []string{"ctrl+alt+down", "ctrl+alt+right"}, "move tab down"},
	{CopyMode, []string{"ctrl+x"}, "copy"},
	{FocusLeft, []string{"ctrl+shift+h", "ctrl+shift+left"}, "block left"},
	{FocusDown, []string{"ctrl+shift+j", "ctrl+shift+down"}, "block below"},
	{FocusUp, []string{"ctrl+shift+k", "ctrl+shift+up"}, "block above"},
	{FocusRight, []string{"ctrl+shift+l", "ctrl+shift+right"}, "block right"},
	{FocusList, []string{"ctrl+shift+b"}, "column 2"},
	{Palette, []string{"ctrl+alt+p"}, "palette"},
	// Terminals name ctrl+shift+/ differently: as typed, or as the ? it makes.
	{Help, []string{"ctrl+shift+?", "ctrl+?", "ctrl+shift+/"}, "help"},
	{GoToNeedsYou, []string{"ctrl+shift+g"}, "go there"},
	{Settings, []string{"ctrl+shift+,", "ctrl+<"}, "settings"},
	{Harness, []string{"ctrl+shift+s"}, "harness"},
	{TopHarness, []string{"ctrl+space"}, "top harness"},
	{Notes, []string{"ctrl+shift+e"}, "notes"},
	{RecordFloat, []string{"ctrl+shift+o"}, "record"},
}

// notInStrip are the actions whose direct key the strip's groups leave
// out: go to what needs me shows beside the waiting count instead, and
// reopen closed, settings and the harness keys are left out so the strip keeps its room for the rest.
// The focus keys are the blocks' own hints' to show (h/l block).
var notInStrip = map[Action]bool{GoToNeedsYou: true, ReopenTab: true, Settings: true, Harness: true, TopHarness: true,
	FocusLeft: true, FocusDown: true, FocusUp: true, FocusRight: true, FocusList: true}

// groupOf is the strip group each action's direct key shows in. An action
// that isn't here shows after the groups, with no title.
var groupOf = map[Action]string{
	NewTab: "Tabs", NewClaudeTab: "Tabs", ReopenTab: "Tabs", NextTab: "Tabs", PrevTab: "Tabs",
	MoveTabEarlier: "Tabs", MoveTabLater: "Tabs", CloseTab: "Tabs", RenameTab: "Tabs",
	Float: "View", CopyMode: "View", Palette: "View", Rail: "View", Zoom: "View", Notes: "View",
	RecordFloat: "Claude",
}

// groupOrder is the order the strip shows its groups in, as the key popup
// does. InOut has no direct key of its own in Claude: a plugin's key in
// that group gives it one.
var groupOrder = []string{"Tabs", "Claude", "View", ""}

// pairs are two actions the strip shows as one hint when both have keys,
// such as ctrl+shift+n/p next/prev.
var pairs = []struct {
	first, second Action
	short         string
}{
	{NextTab, PrevTab, "next/prev"},
	{MoveTabEarlier, MoveTabLater, "move up/down"},
}

// afterPrefix is the keys after the prefix, grouped as the popup shows them.
// A popup item may stand for several keys ("1-9", ": /").
var afterPrefix = []struct {
	title string
	items []prefixItem
}{
	{"Tabs", []prefixItem{
		{"t", []string{"t"}, NewTab},
		{"", nil, ReopenTab}, // a direct key only: listed in help, not the popup
		{"n", []string{"n"}, NextTab},
		{"p", []string{"p"}, PrevTab},
		{"1-9", nil, ""}, // go-to-tab-1 … 9
		{"<", []string{"<"}, MoveTabEarlier},
		{">", []string{">"}, MoveTabLater},
		{"x", []string{"x"}, CloseTab},
		{"r", []string{"r"}, RenameTab},
		{"L", []string{"L"}, ReloadTab},
		{"H", []string{"H"}, TabHistory},
	}},
	{"Projects", []prefixItem{
		{"o", []string{"o"}, ProjectPicker},
		{"m", []string{"m"}, MoveTab},
		{"f", []string{"f"}, Forum},
		{"space", []string{"space"}, Harness},
		{"S", []string{"S"}, TopHarness},
	}},
	{"Claude", []prefixItem{
		{"c", []string{"c"}, NewClaudeTab},
		{"g", []string{"g"}, GoToNeedsYou},
		{"N", []string{"N"}, Notifications},
		{"b", []string{"b"}, FocusList},
	}},
	{"View", []prefixItem{
		{"[", []string{"["}, CopyMode},
		{"P", []string{"P"}, Pins},
		{": /", []string{":", "/"}, Palette},
		{`\`, []string{`\`}, Float},
		{"R", []string{"R"}, Rail},
		{"z", []string{"z"}, Zoom},
		{"d", []string{"d"}, Detach},
		{"Q", []string{"Q"}, QuitAll},
		{"?", []string{"?"}, Help},
		{",", []string{","}, Settings},
		{"e", []string{"e"}, Notes},
		{"", nil, SendToTab}, // the prefix key itself, and any direct key
	}},
}

type prefixItem struct {
	shown  string
	keys   []string
	action Action
}

// Keymap is the resolved keys: the defaults with the settings' overrides.
type Keymap struct {
	prefix string
	direct map[string]Action
	// order is the actions with direct keys, each with its keys, in strip order.
	order []directKeys
	after map[string]Action
	// unknown is the settings' key names that aren't InOut's actions, set
	// aside for WithPlugins to match against plugin command ids.
	unknown map[string]string
	// overridden are InOut's own actions the settings gave a key.
	overridden map[Action]bool
	// plugins are the plugin commands in install order.
	plugins []pluginCommand
	// bar is the plugins' keys in the tab bar, each without "bar ".
	bar map[string]Action
}

// pluginCommand is a plugin command's place in the keymap. afterKeys are its
// keys after the prefix, afterGroups the group of InOut's each shows in (""
// for Plugins), directGroups the same for its direct keys, and shown every
// direct and after-prefix key it holds as the palette writes it, all in
// manifest order. barKeys are its keys in the tab bar, which the palette
// doesn't show. shorts are the manifest's short labels, by key as the
// keymap holds it ("ctrl+shift+e", "prefix e", "bar p").
type pluginCommand struct {
	shorts       map[string]string
	action       Action
	label        string
	afterKeys    []string
	afterGroups  []string
	directGroups map[string]string
	shown        []string
	barKeys      []string
}

type directKeys struct {
	action Action
	keys   []string
	short  string
}

// Resolve builds the keymap from s. An entry in s.Keys replaces that
// action's direct keys with the one given, or leaves it without one when
// the key is "". Names that aren't actions are set aside for WithPlugins.
func Resolve(s settings.Settings) Keymap {
	km := Keymap{prefix: s.Prefix, direct: map[string]Action{}, after: map[string]Action{},
		unknown: map[string]string{}, overridden: map[Action]bool{}, bar: map[string]Action{}}
	known := map[Action]bool{}
	for _, a := range All() {
		known[a] = true
	}
	for _, d := range defaultDirect {
		km.order = append(km.order, directKeys{d.action, d.keys, d.short})
	}
	for name, key := range s.Keys {
		a := Action(name)
		if !known[a] {
			km.unknown[name] = key // a plugin's command, maybe; WithPlugins logs it if not
			continue
		}
		km.overridden[a] = true
		i := km.indexOf(a)
		if i < 0 {
			km.order = append(km.order, directKeys{action: a, short: strings.ToLower(a.Label())})
			i = len(km.order) - 1
		}
		km.order[i].keys = nil
		if key != "" {
			km.order[i].keys = []string{key}
		}
	}
	// Defaults first, so an override that takes another action's key wins.
	for _, overridden := range []bool{false, true} {
		for _, d := range km.order {
			if _, ok := s.Keys[string(d.action)]; ok != overridden {
				continue
			}
			for _, k := range d.keys {
				km.direct[k] = d.action
			}
		}
	}
	for _, g := range afterPrefix {
		for _, it := range g.items {
			for _, k := range it.keys {
				km.after[k] = it.action
			}
		}
	}
	for n := 1; n <= 9; n++ {
		km.after[strconv.Itoa(n)] = GoToTab(n)
	}
	km.after[s.Prefix] = SendToTab
	return km
}

// PluginKey is one key a plugin's manifest gives a command. Key is as in the
// manifest ("prefix T", "ctrl+shift+y" or "bar p"), Command the command's id
// ("tally.reset"), Label its title less "<plugin name>: " and Group the
// group of InOut's the key shows in ("Tabs", "Claude" or "View"), or "" for
// Plugins. Short is the key's short label from the manifest, shown in place
// of Label wherever InOut shows a short label; "" keeps Label.
type PluginKey struct{ Key, Command, Label, Group, Short string }

// barTaken are the keys the tab bar uses itself, besides the moves a Nav
// reads (see internal/app's tabBarKey).
var barTaken = []string{"x", "r", "m", "f", "c", "q", "K", "J", "H", "L", "-", "+", "z", "h", "l", "j", "k", "g", "G"}

// BarKeyFree reports whether k can be a plugin's key in the tab bar: one
// printable character, not a space, that the tab bar doesn't use itself.
func BarKeyFree(k string) bool {
	r := []rune(k)
	if len(r) != 1 || !unicode.IsPrint(r[0]) || unicode.IsSpace(r[0]) {
		return false
	}
	return !slices.Contains(barTaken, k) && !IsNavKey(k, false)
}

// IsPlugin reports whether a is a plugin's command.
func (km Keymap) IsPlugin(a Action) bool {
	for _, p := range km.plugins {
		if p.action == a {
			return true
		}
	}
	return false
}

// PluginCommand is a plugin command the keymap should know about even when
// the manifest left it no key: Label is its title less "<plugin name>: ".
//
// Plugin is the id of the plugin it belongs to, which sets its place in
// install order: commands are given plugin by plugin in that order.
type PluginCommand struct{ ID, Label, Plugin string }

// WithPlugins is a copy of km with the plugins' keys added, pk in install
// order. A command may have several entries in pk, and each is bound. A key
// InOut or an earlier plugin already has, or that after the prefix would
// otherwise pass through to the tab, stays with its holder and the later
// entry goes without, logged once. A plugin never takes a key from an InOut
// action, even one the settings name: it is free only once the settings move
// the action off it. A settings name that is a plugin command's id replaces
// that command's direct keys with the one given, or none when ""; its keys
// after the prefix stay. A command id that is an InOut action's is logged
// and skipped. commands are every plugin command there is: a settings name
// that matches one binds its key even when the command has no entry in pk
// (its manifest key was taken, and the settings gave it another).
//
// A "bar <k>" key is the command's key in the tab bar, not a direct key. A
// settings value "bar <k>" replaces the command's tab bar keys and leaves
// its direct keys; a direct key replaces its direct keys and leaves its tab
// bar keys; "" leaves it with neither. A key the tab bar uses itself, or one
// an earlier plugin has there, is logged and left out.
//
// Names that match nothing are logged. With pk nil (no plugins message yet)
// only names that can't be command ids (no dot) are; a non-nil pk, even
// empty, means the plugins are known, so every unknown name is.
func (km Keymap) WithPlugins(pk []PluginKey, commands ...PluginCommand) Keymap {
	out := km
	out.direct = maps.Clone(km.direct)
	out.after = maps.Clone(km.after)
	out.order = slices.Clone(km.order)
	out.plugins = slices.Clone(km.plugins)
	out.bar = maps.Clone(km.bar)
	if out.bar == nil {
		out.bar = map[string]Action{}
	}
	used := map[string]bool{}
	skipped := map[string]bool{}
	bindDirect := func(p PluginKey, pc *pluginCommand, oi int, direct string) {
		a := Action(p.Command)
		holder, held := out.direct[direct]
		switch {
		case direct == out.prefix:
			log.Printf("keys: %s can't have %q: it is the prefix", p.Command, direct)
		case held && holder.Forward() == p.Command:
			// The action holding it runs this very command: nothing to say.
		case held:
			log.Printf("keys: %s can't have %q: %s has it", p.Command, direct, holder)
		default:
			out.direct[direct] = a
			out.order[oi].keys = append(out.order[oi].keys, direct)
			pc.shown = append(pc.shown, direct)
			pc.setShort(direct, p.Short)
			if p.Group != "" {
				if pc.directGroups == nil {
					pc.directGroups = map[string]string{}
				}
				pc.directGroups[direct] = p.Group
			}
		}
	}
	bindBar := func(p PluginKey, pc *pluginCommand, k string) {
		holder, held := out.bar[k]
		switch {
		case !BarKeyFree(k):
			log.Printf("keys: %s can't have %q: the tab bar uses it itself", p.Command, "bar "+k)
		case held:
			log.Printf("keys: %s can't have %q: %s has it", p.Command, "bar "+k, holder)
		default:
			out.bar[k] = Action(p.Command)
			pc.barKeys = append(pc.barKeys, k)
			pc.setShort("bar "+k, p.Short)
		}
	}
	// bindOverride binds the key the settings gave a command, in the tab
	// bar or as a direct key.
	bindOverride := func(p PluginKey, pc *pluginCommand, oi int, override string) {
		if k, bar := strings.CutPrefix(override, "bar "); bar {
			bindBar(p, pc, k)
			return
		}
		bindDirect(p, pc, oi, override)
	}
	at := map[Action]int{} // a command's place in out.plugins
	bindKeyless := func(c PluginCommand) {
		a := Action(c.ID)
		override, overridden := km.unknown[c.ID]
		if _, seen := at[a]; seen || !overridden || skipped[c.ID] {
			return
		}
		used[c.ID] = true
		if km.indexOf(a) >= 0 {
			log.Printf("keys: plugin command %q has the same id as an action", c.ID)
			return
		}
		if override == "" {
			return
		}
		out.order = append(out.order, directKeys{action: a, short: c.Label})
		out.plugins = append(out.plugins, pluginCommand{action: a, label: c.Label})
		at[a] = len(out.plugins) - 1
		bindOverride(PluginKey{Command: c.ID, Label: c.Label}, &out.plugins[at[a]], out.indexOf(a), override)

	}
	// A settings key for a command that has no entry in pk is bound in its
	// plugin's turn, after that plugin's own keys, so install order decides
	// who gets a key throughout.
	var plugins []string
	pluginOf := map[string]int{}
	for _, c := range commands {
		if _, ok := pluginOf[c.Plugin]; !ok {
			pluginOf[c.Plugin] = len(plugins)
			plugins = append(plugins, c.Plugin)
		}
	}
	flushed := 0
	flushUpTo := func(n int) {
		for ; flushed < n; flushed++ {
			for _, c := range commands {
				if c.Plugin == plugins[flushed] {
					bindKeyless(c)
				}
			}
		}
	}
	for _, p := range pk {
		if i, ok := pluginOf[pluginOfCommand(commands, p.Command)]; ok {
			flushUpTo(i)
		}
		a := Action(p.Command)
		if skipped[p.Command] {
			continue
		}
		if km.indexOf(a) >= 0 {
			log.Printf("keys: plugin command %q has the same id as an action", p.Command)
			used[p.Command] = true
			skipped[p.Command] = true
			continue
		}
		override, overridden := km.unknown[p.Command]
		pi, seen := at[a]
		if !seen {
			out.order = append(out.order, directKeys{action: a, short: p.Label})
			out.plugins = append(out.plugins, pluginCommand{action: a, label: p.Label})
			pi = len(out.plugins) - 1
			at[a] = pi
		}
		pc := &out.plugins[pi]
		oi := out.indexOf(a)
		// The settings' key replaces the manifest's keys of its kind; ""
		// replaces direct and tab bar keys alike.
		_, barOverride := strings.CutPrefix(override, "bar ")
		directReplaced := overridden && !barOverride
		barReplaced := overridden && (barOverride || override == "")
		if overridden {
			used[p.Command] = true
			if !seen && override != "" {
				bindOverride(p, pc, oi, override)
			}
		}
		if k, bar := strings.CutPrefix(p.Key, "bar "); bar {
			if !barReplaced {
				bindBar(p, pc, k)
			}
		} else if k, after := strings.CutPrefix(p.Key, "prefix "); after {
			if holder, taken := out.after[k]; taken && holder.Forward() == p.Command {
				// The action holding it runs this very command: nothing to say.
			} else if taken {
				log.Printf("keys: %s can't have %q after the prefix: InOut or a plugin has it", p.Command, k)
			} else if _, passes := out.direct[k]; passes {
				log.Printf("keys: %s can't have %q after the prefix: it passes through to the tab", p.Command, k)
			} else {
				out.after[k] = a
				pc.afterKeys = append(pc.afterKeys, k)
				pc.afterGroups = append(pc.afterGroups, p.Group)
				pc.setShort("prefix "+k, p.Short)
				pc.shown = append(pc.shown, out.prefix+" "+k)
			}
		} else if !directReplaced {
			bindDirect(p, pc, oi, p.Key)
		}
	}
	flushUpTo(len(plugins))
	names := make([]string, 0, len(km.unknown))
	for name := range km.unknown {
		if !used[name] && (pk != nil || !strings.Contains(name, ".")) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		log.Printf("keys: settings name an action %q that doesn't exist", name)
	}
	return out
}

// PluginKeys is every key plugin command a holds, as the palette writes it
// ("ctrl+shift+y", "ctrl+b T"), in manifest order. A key the settings gave
// the command comes first.
func (km Keymap) PluginKeys(a Action) []string {
	for _, p := range km.plugins {
		if p.action == a {
			return slices.Clone(p.shown)
		}
	}
	return nil
}

// setShort keeps key's short label, if it has one.
func (pc *pluginCommand) setShort(key, short string) {
	if short == "" {
		return
	}
	if pc.shorts == nil {
		pc.shorts = map[string]string{}
	}
	pc.shorts[key] = short
}

// labelFor is key's label where InOut shows a short one: its own short
// label, else the command's label, in lower case when lower (as InOut's own
// are in the strip).
func (pc pluginCommand) labelFor(key string, lower bool) string {
	if s := pc.shorts[key]; s != "" {
		return s
	}
	if lower {
		return strings.ToLower(pc.label)
	}
	return pc.label
}

// BarLabel is the label the tab bar's box gives command a's key k there:
// its short label, else the command's label in lower case.
func (km Keymap) BarLabel(a Action, k string) string {
	for _, p := range km.plugins {
		if p.action == a {
			return p.labelFor("bar "+k, true)
		}
	}
	return ""
}

// Bar is the plugin command key k runs in the tab bar, if any.
func (km Keymap) Bar(k string) (Action, bool) {
	a, ok := km.bar[k]
	return a, ok
}

// BarKeys is every key plugin command a holds in the tab bar, each without
// "bar ", in manifest order.
func (km Keymap) BarKeys(a Action) []string {
	for _, p := range km.plugins {
		if p.action == a {
			return slices.Clone(p.barKeys)
		}
	}
	return nil
}

func (km Keymap) indexOf(a Action) int {
	for i, d := range km.order {
		if d.action == a {
			return i
		}
	}
	return -1
}

// Prefix is the prefix key.
func (km Keymap) Prefix() string { return km.prefix }

// Direct is the action key k does on its own, if any.
func (km Keymap) Direct(k string) (Action, bool) {
	a, ok := km.direct[k]
	return a, ok
}

// List is the action key k does inside a list block, if it isn't a move
// (keys.Nav reads those): 1-9 go to that numbered row, the block deciding
// whether that's a project or a session. These keys aren't settings'.
func (km Keymap) List(k string) (Action, bool) {
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		return GoToTab(int(k[0] - '0')), true
	}
	a, ok := listKeys[k]
	return a, ok
}

// Forwarded is each key an action holds while it runs a plugin command in
// its place (Forward), as a manifest writes the key ("ctrl+shift+o",
// "prefix e"), and that command. A plugin whose manifest gives the command
// one of these keys loses nothing.
func (km Keymap) Forwarded() map[string]string {
	out := map[string]string{}
	for k, a := range km.direct {
		if f := a.Forward(); f != "" {
			out[k] = f
		}
	}
	for k, a := range km.after {
		if f := a.Forward(); f != "" {
			out["prefix "+k] = f
		}
	}
	return out
}

// AfterPrefix is the action key k does after the prefix, if any. A direct
// key after the prefix is sent to the tab, so a program can still get it.
func (km Keymap) AfterPrefix(k string) (Action, bool) {
	if a, ok := km.after[k]; ok {
		return a, true
	}
	if k == "ctrl+space" && strings.HasPrefix(km.prefix, "ctrl+") {
		// A ctrl prefix leaves ctrl held: ctrl+space after it is space.
		if a, ok := km.after["space"]; ok {
			return a, true
		}
	}
	if _, ok := km.direct[k]; ok {
		return SendToTab, true
	}
	return "", false
}

// DirectKeys is every direct key in use, defaults and overrides, sorted.
func (km Keymap) DirectKeys() []string { return sortedKeys(km.direct) }

// PrefixKeys is every key after the prefix that does something, 1-9 and the
// prefix itself included, sorted.
func (km Keymap) PrefixKeys() []string { return sortedKeys(km.after) }

func sortedKeys(m map[string]Action) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// KeyFor is how the palette shows a's key: its direct key if it has one
// (as overrides leave it), else the prefix and the key after it, else "". A
// plugin command with several keys shows the first it holds, in manifest
// order.
func (km Keymap) KeyFor(a Action) string {
	if km.IsPlugin(a) {
		if k := km.PluginKeys(a); len(k) > 0 {
			return k[0]
		}
		return ""
	}
	if k := km.DirectKey(a); k != "" {
		return k
	}
	if n := a.TabNumber(); n > 0 {
		return km.prefix + " " + strconv.Itoa(n)
	}
	return km.PrefixKeyFor(a)
}

// PrefixKeyFor is action a's key after the prefix as the key popup shows it
// ("ctrl+b space"), whether or not a has a direct key too, or "" when it
// has none after the prefix.
func (km Keymap) PrefixKeyFor(a Action) string {
	for _, g := range afterPrefix {
		for _, it := range g.items {
			if it.action == a && len(it.keys) > 0 {
				return km.prefix + " " + it.keys[0]
			}
		}
	}
	return ""
}

// Hint is one key the strip shows, with a short label.
type Hint struct{ Key, Label string }

// HintGroup is one group of the strip's hints, such as Tabs. The last
// group may have no title: the keys that belong to no other.
type HintGroup struct {
	Title string
	Hints []Hint
}

// HintGroups is the direct keys as the strip groups them: Tabs, Claude,
// View, then anything else, with Plugins before the untitled group, with
// next/prev and move up/down each shown as one hint. A plugin's key that
// names a group shows in it after InOut's own, labelled in lower case as
// InOut's are; one that names none shows under Plugins. The prefix isn't in
// it.
func (km Keymap) HintGroups() []HintGroup {
	keyOf := map[Action]string{}
	var acts []Action
	for _, d := range km.order {
		if len(d.keys) > 0 && km.direct[d.keys[0]] == d.action && !notInStrip[d.action] && !km.IsPlugin(d.action) {
			keyOf[d.action] = d.keys[0]
			acts = append(acts, d.action)
		}
	}
	short := map[Action]string{}
	for _, d := range km.order {
		short[d.action] = d.short
	}
	merged := map[Action]bool{} // the second of a pair shown with the first
	label := map[Action]string{}
	for _, p := range pairs {
		a, b := keyOf[p.first], keyOf[p.second]
		if a == "" || b == "" || groupOf[p.first] != groupOf[p.second] {
			continue
		}
		keyOf[p.first], label[p.first], merged[p.second] = joinKeys(a, b), p.short, true
	}
	var out []HintGroup
	for _, title := range groupOrder {
		g := HintGroup{Title: title}
		for _, a := range acts {
			if groupOf[a] != title || merged[a] {
				continue
			}
			l := label[a]
			if l == "" {
				l = short[a]
			}
			g.Hints = append(g.Hints, Hint{keyOf[a], l})
		}
		if title != "" {
			for _, p := range km.plugins {
				for _, k := range km.directKeysOf(p.action) {
					if p.directGroups[k] == title {
						g.Hints = append(g.Hints, Hint{k, p.labelFor(k, true)})
					}
				}
			}
		}
		if len(g.Hints) > 0 {
			out = append(out, g)
		}
	}
	plugins := HintGroup{Title: "Plugins"}
	for _, p := range km.plugins {
		for _, k := range km.directKeysOf(p.action) {
			if p.directGroups[k] == "" {
				plugins.Hints = append(plugins.Hints, Hint{k, p.labelFor(k, false)})
			}
		}
	}
	if len(plugins.Hints) > 0 {
		// Before the untitled group, which the strip expects to come last.
		at := len(out)
		if at > 0 && out[at-1].Title == "" {
			at--
		}
		out = slices.Insert(out, at, plugins)
	}
	return out
}

// joinKeys writes two keys as one: ctrl+shift+n and ctrl+shift+p are
// ctrl+shift+n/p, and keys with different modifiers are joined whole.
func joinKeys(a, b string) string {
	ai, bi := strings.LastIndex(a, "+"), strings.LastIndex(b, "+")
	if ai >= 0 && bi >= 0 && a[:ai] == b[:bi] && ai+1 < len(a) && bi+1 < len(b) {
		return a + "/" + b[bi+1:]
	}
	return a + "/" + b
}

// directKeysOf is every direct key a holds, in order.
func (km Keymap) directKeysOf(a Action) []string {
	var out []string
	if i := km.indexOf(a); i >= 0 {
		for _, k := range km.order[i].keys {
			if km.direct[k] == a {
				out = append(out, k)
			}
		}
	}
	return out
}

// DirectKey is a's direct key as the settings leave it, or "" when it has none.
func (km Keymap) DirectKey(a Action) string {
	if i := km.indexOf(a); i >= 0 {
		for _, k := range km.order[i].keys {
			if km.direct[k] == a {
				return k
			}
		}
	}
	return ""
}

// PopupGroup is one titled group of keys in the key popup.
type PopupGroup struct {
	Title string
	Items []PopupItem
}

// PopupItem is one key in the key popup, and the action it does ("" for
// the 1-9 row, which stands for nine). An item with no Key has only a
// direct key: help lists it, the key popup leaves it out.
//
// Title is a plugin command's whole title (less its plugin's name) when
// Label is its key's short label, for help, which lists every action by
// its whole name; "" when Label is already that.
type PopupItem struct {
	Key, Label, Title string
	Action            Action
}

// Popup is the keys after the prefix, grouped: Tabs, Projects, Claude,
// View, then Plugins. A plugin's key that names one of InOut's groups shows
// in it, after InOut's own; a command whose only keys there are direct is
// listed with no Key, for help. A tab bar key isn't in it.
func (km Keymap) Popup() []PopupGroup {
	var out []PopupGroup
	for _, g := range afterPrefix {
		pg := PopupGroup{Title: g.title}
		for _, it := range g.items {
			switch {
			case it.shown == "1-9":
				pg.Items = append(pg.Items, PopupItem{Key: "1-9", Label: "Go to tab 1-9"})
			case it.action == SendToTab:
				pg.Items = append(pg.Items,
					PopupItem{Key: km.prefix, Label: "Send " + km.prefix + " to the tab", Action: SendToTab},
					PopupItem{Key: "direct key", Label: "Send it to the tab", Action: SendToTab})
			default:
				pg.Items = append(pg.Items, PopupItem{Key: it.shown, Label: it.action.Label(), Action: it.action})
			}
		}
		pg.Items = append(pg.Items, km.pluginItems(g.title)...)
		out = append(out, pg)
	}
	plugins := PopupGroup{Title: "Plugins", Items: km.pluginItems("")}
	if len(plugins.Items) > 0 {
		out = append(out, plugins)
	}
	return out
}

// pluginItems is the plugins' popup items in group title ("" for Plugins),
// in install order: each key after the prefix in it, or for a command with
// none there but a direct key in it, one item with no Key.
func (km Keymap) pluginItems(title string) []PopupItem {
	var out []PopupItem
	for _, p := range km.plugins {
		n := len(out)
		for i, k := range p.afterKeys {
			if p.afterGroups[i] == title {
				it := PopupItem{Key: k, Label: p.labelFor("prefix "+k, false), Action: p.action}
				if it.Label != p.label {
					it.Title = p.label
				}
				out = append(out, it)
			}
		}
		if len(out) > n || title == "" {
			continue
		}
		for _, k := range km.directKeysOf(p.action) {
			if p.directGroups[k] == title {
				out = append(out, PopupItem{Label: p.label, Action: p.action})
				break
			}
		}
	}
	return out
}

var modifiers = map[string]bool{"ctrl": true, "alt": true, "shift": true, "super": true, "meta": true, "hyper": true}

var namedKeys = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range []string{"tab", "enter", "esc", "space", "backspace", "delete", "insert", "up", "down", "left", "right", "home", "end", "pgup", "pgdown"} {
		m[n] = true
	}
	for i := 1; i <= 20; i++ {
		m["f"+strconv.Itoa(i)] = true
	}
	return m
}()

// ValidName reports whether k is a key name the keys setting accepts: any
// modifiers (ctrl, alt, shift, super, meta, hyper, each once) joined with "+",
// then one printable character or a named key such as "tab" or "f12".
func ValidName(k string) bool {
	seen := map[string]bool{}
	for {
		mod, rest, found := strings.Cut(k, "+")
		if !found || !modifiers[mod] || rest == "" {
			break
		}
		if seen[mod] {
			return false
		}
		seen[mod] = true
		k = rest
	}
	if namedKeys[k] {
		return true
	}
	r, size := utf8.DecodeRuneInString(k)
	return k != "" && size == len(k) && r != utf8.RuneError && unicode.IsPrint(r) && r != ' '
}

// pluginOfCommand is the plugin of the command with id, or "" when it isn't
// in commands.
func pluginOfCommand(commands []PluginCommand, id string) string {
	for _, c := range commands {
		if c.ID == id {
			return c.Plugin
		}
	}
	return "\x00"
}
