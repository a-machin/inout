package app

// This file is help: every key grouped by block (S10), as the keymap has
// them (so rebinds show), then the guide's sections on using InOut. It's a
// float the size of the palette, scrolls like a list and searches with /.

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// helpSkips is the guide sections the help page leaves out: building and
// installing, the key tables (the page lists the live keys instead) and
// the roadmap pointer.
var helpSkips = map[string]bool{"Install": true, "Keys": true, "What's coming": true}

type helpPage struct {
	lines  []string // styled, wrapped to width
	plain  []string // the same lines without styling, for search
	width  int      // the width lines were wrapped to
	top    int      // the first line shown
	hit    int      // the line the last search found, or -1
	search *Input   // the search being typed
	query  string   // the last search
	nav    *keys.Nav
	prefix bool      // the prefix was pressed: the next key is after it
	eased  time.Time // easeStart as it opened
}

func newHelpPage(vim bool) *helpPage { return &helpPage{hit: -1, nav: keys.NewNav(vim)} }

// helpFloat is help in the float slot; its state is m.help.
type helpFloat struct{}

func (helpFloat) Name() string { return "help" }
func (helpFloat) Dims() bool   { return true }

func (helpFloat) Rect(m *Model, _, term Rect) Rect {
	r := FloatMedium(term)
	if m.help != nil {
		r = m.easedRect(r, m.help.eased)
	}
	return r
}

func (helpFloat) View(m *Model, w, h int) string {
	_, _, full, _ := m.paletteRect()
	return shrinkBox(m.helpBox(), full, w, h)
}

// Key gives help every key. Only an esc that closes it is left to the float
// slot; one while a search is being typed is the search's.
func (helpFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.ownKey(k, keys.Help) {
		return true, m.CloseFloat()
	}
	return m.helpKey(k)
}

// Mouse does nothing: help has nothing to pick.
func (helpFloat) Mouse(*Model, BlockMouse) tea.Cmd { return nil }

func (helpFloat) Wheel(m *Model, delta int) { m.helpWheel(delta) }

// Cursor is in the search being typed; there is none otherwise.
func (helpFloat) Cursor(m *Model) (x, y int, ok bool) {
	s := m.help.search
	if s == nil {
		return 0, 0, false
	}
	w, _ := m.helpInner()
	_, room := headRoom(w, "")
	at, _ := queryView(s, room)
	return headedBoxX + queryPrompt + at, headedBoxY, !m.floatEasing(m.help.eased)
}

func (helpFloat) Hints(m *Model) []Hint {
	if m.help.search != nil {
		return fieldHints("find")
	}
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	hints := []Hint{{Key: "/", Label: "search", Press: "/"}}
	if m.help.query != "" {
		hints = append(hints, Hint{Key: "n/N", Label: "next", Press: "n"})
	}
	hints = append(hints, Hint{Key: move, Label: "scroll"})
	if m.set.Vim {
		hints = append(hints, Hint{Key: "^d/u", Label: "half"})
	}
	return append(hints, Hint{Key: "esc", Label: "close", Press: "esc"})
}

func (helpFloat) Closed(m *Model) { m.help = nil }

// helpUp reports whether help is the open float.
func (m *Model) helpUp() bool {
	_, up := m.shell.float.(helpFloat)
	return up
}

// openHelp is the help action: it opens help in place of any other float.
func (m *Model) openHelp() tea.Cmd {
	m.mode, m.popupShown = modeTab, false
	cmd := m.OpenFloat(helpFloat{})
	m.startEaseIn()
	m.help = newHelpPage(m.set.Vim)
	m.help.eased = m.easeStart
	return cmd
}

// helpInner is the width of help's lines, between the column that marks the
// line a search found and the right padding, and how many show.
func (m *Model) helpInner() (w, h int) {
	_, _, bw, bh := m.paletteRect()
	return max(bw-4, 1), headedRows(bh)
}

// helpRow is one line of the key list: a heading (its text in What), or the
// keys that do something and what it is.
type helpRow struct {
	Heading    bool
	Keys, What string
}

// helpKeyLines is help's key list: the direct keys grouped by block (S10),
// then the keys after the prefix in the prefix menu's groups (km.Menu), with a
// row for each, as there's room here for an action's whole name. Each
// key is read from km, so a remapped key shows its new one and an unbound one
// drops its row. An action with several direct keys shows its first in its
// group and the others under EVERYTHING ELSE: they're other ways a terminal
// sends the same key (ctrl+? for ctrl+shift+?), or spares. With vim off the
// keys it adds in a list (h j k l and za) are left out. plugins are the
// plugin commands, for the decisions keys and PLUGIN KEYS: those rows have a
// plugin's keys after the prefix too, as the menu's labels are short.
func helpKeyLines(km keys.Keymap, plugins []protocol.PluginCommand, vim bool) []helpRow {
	var out []helpRow
	shown := map[string]bool{} // the direct keys already in a row
	direct := func(a keys.Action) string {
		k := km.DirectKey(a)
		shown[k] = true
		return k
	}
	keyOf := func(a keys.Action) string { return cmp.Or(direct(a), km.PrefixKeyFor(a)) }
	list := func(a keys.Action) string { return firstKey(km.ListKeys(a)) }
	group := func(heading string, rows ...helpRow) {
		var keep []helpRow
		for _, r := range rows {
			if r.Keys != "" {
				keep = append(keep, r)
			}
		}
		if len(keep) > 0 {
			out = append(out, helpRow{Heading: true, What: heading})
			for _, r := range keep {
				r.Keys = cmdNames(r.Keys)
				out = append(out, r)
			}
		}
	}
	// pair is a's key and b's as one ("ctrl+shift+n / p") with their whats
	// ("next / previous") and tail; a side with no key is left out.
	pair := func(a, b keys.Action, whatA, whatB, tail string) helpRow {
		var ks, ws []string
		for _, e := range []struct {
			a    keys.Action
			what string
		}{{a, whatA}, {b, whatB}} {
			if k := direct(e.a); k != "" {
				ks, ws = append(ks, k), append(ws, e.what)
			}
		}
		return helpRow{Keys: joinKeys(" / ", ks...), What: strings.Join(ws, " / ") + tail}
	}

	// The four moves between blocks: the letter keys, then the arrow keys.
	var letters, arrows []string
	for _, a := range []keys.Action{keys.FocusLeft, keys.FocusDown, keys.FocusUp, keys.FocusRight} {
		for _, k := range km.DirectKeysOf(a) {
			shown[k] = true
			if isArrowKey(k) {
				arrows = append(arrows, k)
			} else {
				letters = append(letters, k)
			}
		}
	}
	between := joinKeys(" ", letters...)
	if len(arrows) > 0 {
		between = joinKeys(" / ", between, "arrows")
	}
	inList := ""
	if between != "" {
		inList = "arrows (in a list)"
		if vim {
			inList = "h j k l / " + inList
		}
	}
	back := ""
	if ks := km.ListKeys(keys.ListBack); len(ks) > 0 {
		back = joinKeys(" / ", ks...) + " (in a list)"
	}
	group("MOVING BETWEEN AREAS",
		helpRow{Keys: between, What: "the area in that direction"},
		helpRow{Keys: inList, What: "the same, from inside a list"},
		helpRow{Keys: back, What: "back to the session"},
		helpRow{Keys: direct(keys.FocusList), What: "the sessions list, or the projects when they're hidden"})

	group("HARNESSES (THE CLAUDES THAT LOOK AFTER PROJECTS)",
		helpRow{Keys: direct(keys.TopHarness), What: "main harness (again: back)"},
		helpRow{Keys: direct(keys.Harness), What: "this project's harness (again: back)"},
		// With no direct key they have the one after the prefix.
		helpRow{Keys: keyOf(keys.Notes), What: "its notes (again: back)"},
		helpRow{Keys: keyOf(keys.Forum), What: "its forum (again: back)"},
		helpRow{Keys: keyOf(keys.Board), What: "its board (again: back)"})

	// The lists' keys are a fixed table (the moves are keys.Nav's), and 1-9
	// are the numbered rows.
	numbered := ""
	if _, ok := km.List("1"); ok {
		numbered = "1-9"
	}
	open := km.ListKeys(keys.ListOpen)
	move, fold := "arrows", slices.Clone(km.ListKeys(keys.ListFold))
	if vim {
		move, fold = "j k / arrows", append(fold, "za")
	}
	group("IN THE PROJECTS AND SESSIONS LISTS",
		helpRow{Keys: move, What: "move (into the next area at the end)"},
		helpRow{Keys: joinKeys(" / ", append(slices.Clone(open), "click")...), What: "open"},
		helpRow{Keys: joinKeys(" / ", fold...), What: "fold a repo or group, or peek at a session"},
		helpRow{Keys: numbered, What: "go to the row with that number"},
		helpRow{Keys: "pick a project", What: "your keys go to what it opens"},
		helpRow{Keys: list(keys.Search), What: "search"},
		helpRow{Keys: list(keys.NewProject), What: "new project (projects list)"},
		helpRow{Keys: list(keys.ProjectSettings), What: "the project's settings"},
		helpRow{Keys: list(keys.RenameTab), What: "rename"},
		helpRow{Keys: list(keys.CloseTab), What: "close the session (from projects, the open one)"},
		helpRow{Keys: list(keys.MoveTab), What: "move it to another project (the same)"},
		helpRow{Keys: joinKeys(" ", list(keys.MoveTabLater), list(keys.MoveTabEarlier)), What: "move it down or up the list"},
		helpRow{Keys: list(keys.Archive), What: "archive the project"},
		helpRow{Keys: list(keys.Restore), What: "restore a project, in Archived"},
		helpRow{Keys: list(keys.Record), What: "Claude's record (sessions list)"},
		helpRow{Keys: joinKeys(" / ", list(keys.NextLink), list(keys.PrevLink)), What: "links, once Claude's record is open"})

	var moves []string
	for _, a := range []keys.Action{keys.MoveTabEarlier, keys.MoveTabLater} {
		moves = append(moves, km.DirectKeysOf(a)...)
	}
	for _, k := range moves {
		shown[k] = true
	}
	group("SESSIONS",
		pair(keys.NextTab, keys.PrevTab, "next", "previous", " in the sessions list"),
		pair(keys.NextPlace, keys.PrevPlace, "next", "previous", " in the projects list"),
		helpRow{Keys: direct(keys.GoToNeedsYou), What: "go to what needs you"},
		helpRow{Keys: direct(keys.NewTab), What: "new shell in this project"},
		helpRow{Keys: direct(keys.ReopenTab), What: "reopen the last closed tab"},
		helpRow{Keys: arrowsOf(moves), What: "move a session"})

	var edges []string
	for _, a := range []keys.Action{keys.ResizeLeft, keys.ResizeDown, keys.ResizeUp, keys.ResizeRight} {
		edges = append(edges, km.DirectKeysOf(a)...)
	}
	for _, k := range edges {
		shown[k] = true
	}
	group("IN A SPLIT",
		helpRow{Keys: joinKeys(" ", edges...), What: "move the pane's edge (hold it)"},
		helpRow{Keys: "drag an edge", What: "the same with the mouse"},
		helpRow{Keys: direct(keys.FillPanel), What: "show only this pane, or all"})

	// The view's own keys are sideBlock's: the moves, and z, x and esc.
	scroll, across := "up down", "left right"
	if vim {
		scroll, across = "j k / arrows", "h l / arrows"
	}
	group("SIDE VIEW",
		helpRow{Keys: keyOf(keys.SideView), What: "go to it, and back to the session"},
		helpRow{Keys: scroll, What: "scroll"},
		helpRow{Keys: across, What: "sideways, when it's cut off"},
		helpRow{Keys: "z", What: "bigger, and back"},
		helpRow{Keys: list(keys.CloseTab), What: "close (asks first)"},
		helpRow{Keys: joinKeys(" / ", km.ListKeys(keys.ListBack)...), What: "back to the session"})

	// The decisions plugin's two keys. Both open its tab of the global float,
	// and in a plugin from before that, the direct one opens its overlay and the
	// one after the prefix its big picture. The plugin is matched by name because S10
	// lists its two floats with InOut's own; any other plugin's keys go
	// under PLUGIN KEYS.
	var overlay, bigPicture, tab string
	for _, c := range plugins {
		if c.Plugin != "decisions" {
			continue
		}
		ks := km.PluginKeys(keys.Action(c.ID))
		inTab := len(ks) > 1
		if inTab {
			tab = joinKeys(" / ", ks...)
		}
		for _, k := range ks {
			shown[k] = true
			if inTab {
				continue
			}
			if strings.HasPrefix(k, km.Prefix()+" ") {
				bigPicture = cmp.Or(bigPicture, k)
			} else {
				overlay = cmp.Or(overlay, k)
			}
		}
	}
	palette := paletteKeys(km)
	for _, k := range palette {
		shown[k] = true
	}
	group("FLOATS (WHAT OPENS OVER THE REST)",
		helpRow{Keys: tab, What: "decisions"},
		helpRow{Keys: overlay, What: "this session's decisions"},
		helpRow{Keys: bigPicture, What: "all decisions"},
		helpRow{Keys: direct(keys.Float), What: "project float: its harness, notes, forum and shells"},
		helpRow{Keys: direct(keys.GlobalFloat), What: "global float: main harness, notifications, Settings and shells"},
		helpRow{Keys: direct(keys.RecordFloat), What: "Claude's record"},
		helpRow{Keys: joinKeys(" / ", palette...), What: "palette, which has every action"},
		helpRow{Keys: direct(keys.Help), What: "help"})

	// Copy mode's own keys are copyKey's, and [ and ] work scrolled back too.
	selecting, taking := "shift+arrows", "enter"
	if vim {
		selecting, taking = "v V ctrl+v", "y"
	}
	group("COPY MODE AND SCROLLING BACK",
		helpRow{Keys: direct(keys.CopyMode), What: "copy mode, and out of it"},
		helpRow{Keys: "[ ]", What: "your prompt before / after, when scrolled back too"},
		helpRow{Keys: selecting, What: "select"},
		helpRow{Keys: taking, What: "copy what's selected"},
		helpRow{Keys: "p", What: "pin what's selected"},
		helpRow{Keys: "/ n N", What: "search, next, previous"})

	// unshown is a's direct keys that no row has yet.
	unshown := func(a keys.Action) string {
		var ks []string
		for _, k := range km.DirectKeysOf(a) {
			if !shown[k] {
				shown[k] = true
				ks = append(ks, k)
			}
		}
		return joinKeys(" / ", ks...)
	}
	// The prefix, then every direct key of InOut's not shown above, with its
	// action's name.
	prefix := km.Prefix()
	var rest []helpRow
	if prefix != "" {
		rest = append(rest, helpRow{Keys: prefix, What: "then one of the keys below (twice sends " + prefix + " itself)"})
	}
	for _, a := range keys.All() {
		rest = append(rest, helpRow{Keys: unshown(a), What: a.Label()})
	}
	group("EVERYTHING ELSE", rest...)

	var plug []helpRow
	for _, c := range plugins {
		if c.Plugin != "decisions" {
			plug = append(plug, helpRow{Keys: joinKeys(" / ", km.PluginKeys(keys.Action(c.ID))...), What: pluginLabel(c)})
		}
	}
	group("PLUGIN KEYS", plug...)

	if prefix == "" {
		return out
	}
	for _, g := range km.Menu() {
		var rows []helpRow
		for _, it := range g.Items {
			for _, one := range km.Each(it) {
				rows = append(rows, helpRow{Keys: one.Shown, What: one.Label})
			}
		}
		group("AFTER "+prefix+" · "+strings.ToUpper(string(g.Title)), rows...)
	}
	return out
}

// cmdNames is a row's keys with super written as cmd, first as the guide
// has it: ctrl+shift+super+n / p is cmd+ctrl+shift+n / p.
func cmdNames(ks string) string {
	words := strings.Split(ks, " ")
	for i, k := range words {
		if mods, name, ok := cutLastPlus(k); ok && strings.HasSuffix(mods, "super+") {
			words[i] = "cmd+" + strings.TrimSuffix(mods, "super+") + name
		}
	}
	return strings.Join(words, " ")
}

// isArrowKey reports whether key k ends in an arrow's name.
func isArrowKey(k string) bool {
	_, name, _ := cutLastPlus(k)
	return slices.Contains([]string{"up", "down", "left", "right"}, name)
}

// cutLastPlus splits k into its modifiers, with their last "+", and the key
// name after them; ok is false when k has no modifier or the name is more
// than one word.
func cutLastPlus(k string) (mods, name string, ok bool) {
	i := strings.LastIndex(k, "+")
	if i <= 0 || i == len(k)-1 || strings.Contains(k[i+1:], " ") {
		return "", k, false
	}
	return k[:i+1], k[i+1:], true
}

func firstKey(ks []string) string {
	if len(ks) == 0 {
		return ""
	}
	return ks[0]
}

// joinKeys joins the keys that aren't "" with sep, writing the modifiers
// they share once: ctrl+shift+n and ctrl+shift+p with " / " are
// "ctrl+shift+n / p".
func joinKeys(sep string, ks ...string) string {
	var out, lastMods string
	for _, k := range ks {
		if k == "" {
			continue
		}
		mods, name, ok := cutLastPlus(k)
		switch {
		case out == "":
			out = k
		case ok && mods == lastMods:
			out += sep + name
		default:
			out += sep + k
		}
		lastMods = ""
		if ok {
			lastMods = mods
		}
	}
	return out
}

// arrowsOf writes the keys as "ctrl+alt+arrows" when they are the four arrow
// keys under one modifier, else all of them joined.
func arrowsOf(ks []string) string {
	mods := ""
	names := map[string]bool{}
	for _, k := range ks {
		m, name, ok := cutLastPlus(k)
		if !ok || !isArrowKey(k) || (mods != "" && m != mods) {
			return joinKeys(" / ", ks...)
		}
		mods, names[name] = m, true
	}
	if len(names) == 4 {
		return mods + "arrows"
	}
	return joinKeys(" / ", ks...)
}

// helpLines builds the page's lines for the current width, once per width.
func (m *Model) helpLines() *helpPage {
	p := m.help
	w, _ := m.helpInner()
	if p.width == w && p.lines != nil {
		return p
	}
	p.width = w
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	heading := base.Foreground(t.Focus).Bold(true)
	title := base.Foreground(t.Muted)
	keyStyle := base.Foreground(t.Focus)
	text := base.Foreground(t.Text)

	var out []string
	add := func(s string) {
		if s == "" {
			out = append(out, "")
			return
		}
		out = append(out, strings.Split(base.Width(w).Render(s), "\n")...)
	}
	// Keys padded to a column, then what they do wrapped beside them.
	rows := helpKeyLines(m.keymap, m.plugins.Commands, m.set.Vim)
	kw := 0
	for _, r := range rows {
		if !r.Heading {
			kw = max(kw, ansi.StringWidth(r.Keys))
		}
	}
	kw = min(kw, max(w/2, 1))
	for _, r := range rows {
		switch {
		case r.Heading:
			if len(out) > 0 {
				add("")
			}
			add(title.Render(r.What))
		case ansi.StringWidth(r.Keys) > kw:
			add(keyStyle.Render(r.Keys))
			add(text.Render("  " + r.What))
		default:
			what := strings.Split(lipgloss.NewStyle().Width(max(w-kw-2, 1)).Render(r.What), "\n")
			gap := base.Render(strings.Repeat(" ", kw-ansi.StringWidth(r.Keys)+2))
			add(keyStyle.Render(r.Keys) + gap + text.Render(what[0]))
			for _, l := range what[1:] {
				add(text.Render(strings.Repeat(" ", kw+2) + l))
			}
		}
	}
	add("")
	add(title.Render("…then the guide"))
	add("")
	for _, l := range readmeLines(m.readme(), heading, keyStyle, text) {
		add(l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	p.lines, p.plain = out, make([]string, len(out))
	for i, l := range out {
		p.plain[i] = ansi.Strip(l)
	}
	p.top = min(p.top, m.helpLastTop())
	return p
}

// readmeLink is a markdown link, and readmeNumbered the start of a numbered
// list's item.
var (
	readmeLink     = regexp.MustCompile(`\[([^\]]+)\]\([^)\s]+\)`)
	readmeNumbered = regexp.MustCompile(`^\d+\. `)
)

// readmeLines turns the guide's markdown into styled lines, one per
// paragraph, heading, list item, table row or line of a fenced block:
// headings in the heading style, `code` in the key style, **bold** bold, a
// link as its text, tables as aligned columns. The title, its intro and the
// sections in helpSkips are left out.
func readmeLines(md string, heading, code, text lipgloss.Style) []string {
	inline := func(s string) string {
		var b strings.Builder
		style := text // text's, or bold between two **
		for i, part := range strings.Split(readmeLink.ReplaceAllString(s, "$1"), "`") {
			if i%2 == 1 {
				b.WriteString(code.Render(strings.ReplaceAll(part, backtick, "`")))
				continue
			}
			for j, words := range strings.Split(part, "**") {
				if j > 0 {
					style = style.Bold(!style.GetBold())
				}
				b.WriteString(style.Render(words))
			}
		}
		return b.String()
	}
	var out, para []string
	var rows [][]string
	flushPara := func() {
		if len(para) > 0 {
			out = append(out, inline(strings.Join(para, " ")))
			para = nil
		}
	}
	flushTable := func() {
		if len(rows) == 0 {
			return
		}
		widths := make([]int, len(rows[0]))
		for _, r := range rows {
			for i, c := range r {
				if i < len(widths) {
					widths[i] = max(widths[i], ansi.StringWidth(inline(c)))
				}
			}
		}
		for _, r := range rows {
			var b strings.Builder
			for i, c := range r {
				cell := inline(c)
				b.WriteString(cell)
				if i < len(r)-1 && i < len(widths) {
					b.WriteString(text.Render(strings.Repeat(" ", widths[i]-ansi.StringWidth(cell)+2)))
				}
			}
			out = append(out, b.String())
		}
		rows = nil
	}
	gap := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	fenced := false
	skip := true // until the first section heading: the title and intro
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			flushPara()
			flushTable()
			fenced = !fenced
			continue
		}
		if fenced {
			if !skip {
				out = append(out, code.Render(line))
			}
			continue
		}
		if name, ok := strings.CutPrefix(trimmed, "## "); ok {
			flushPara()
			flushTable()
			skip = helpSkips[name]
			if !skip {
				gap()
				out = append(out, heading.Render(name), "")
			}
			continue
		}
		if skip {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "### "):
			flushPara()
			flushTable()
			gap()
			out = append(out, heading.Render(strings.TrimPrefix(trimmed, "### ")), "")
		case strings.HasPrefix(trimmed, "|"):
			flushPara()
			const bar = "\x00" // a | in a cell, written \|
			cells := strings.Split(strings.Trim(strings.ReplaceAll(trimmed, `\|`, bar), "|"), "|")
			for i := range cells {
				cells[i] = strings.ReplaceAll(strings.TrimSpace(cells[i]), bar, "|")
			}
			if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
				continue // the row under the header
			}
			rows = append(rows, cells)
		case trimmed == "":
			flushPara()
			flushTable()
			gap()
		case strings.HasPrefix(trimmed, "- "):
			flushPara()
			flushTable()
			para = append(para, "• "+strings.TrimPrefix(trimmed, "- "))
		case readmeNumbered.MatchString(trimmed):
			flushPara()
			flushTable()
			para = append(para, trimmed)
		default:
			flushTable()
			para = append(para, trimmed)
		}
	}
	flushPara()
	flushTable()
	return out
}

func (m *Model) helpLastTop() int {
	_, h := m.helpInner()
	return max(len(m.help.lines)-h, 0)
}

// helpKey handles a key on the help page; false is an esc that closes it.
func (m *Model) helpKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	p, k := m.helpLines(), msg.String()
	if p.search != nil {
		switch p.search.Feed(k, msg.Text) {
		case Accepted:
			if q := p.search.Value(); q != "" {
				p.query = q
				m.helpFind(true)
			}
			p.search = nil
		case Cancelled:
			p.search = nil
		}
		return true, nil
	}
	if p.prefix {
		p.prefix = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == keys.Help {
			return true, m.CloseFloat()
		}
		return true, nil
	}
	if k == m.keymap.Prefix() {
		p.prefix = true
		return true, nil
	}
	switch k {
	case "q", "?":
		return true, m.CloseFloat()
	case "esc":
		return false, nil
	case "/":
		p.search = NewInput("", m.set.Vim)
		return true, nil
	case "n", "N":
		if p.query != "" {
			m.helpFind(k == "n")
		}
		return true, nil
	}
	move, count, ok := p.nav.Feed(k)
	if !ok {
		return true, nil
	}
	_, h := m.helpInner()
	switch move {
	case keys.Up:
		p.top -= count
	case keys.Down:
		p.top += count
	case keys.HalfPageUp:
		p.top -= h / 2 * count
	case keys.HalfPageDown:
		p.top += h / 2 * count
	case keys.Top:
		p.top = 0
	case keys.Bottom:
		p.top = m.helpLastTop()
	}
	p.top = max(min(p.top, m.helpLastTop()), 0)
	return true, nil
}

// helpWheel scrolls the help page delta lines, + down.
func (m *Model) helpWheel(delta int) {
	p := m.helpLines()
	p.top += delta
	p.top = max(min(p.top, m.helpLastTop()), 0)
}

// from is line at, with the first word of the next one when it ends inside a name
// with a hyphen, such as prev-tab, which wrapping can break there.
func (p *helpPage) from(at int) string {
	l := strings.TrimRight(p.plain[at], " ")
	if !strings.HasSuffix(l, "-") || at+1 >= len(p.plain) {
		return l
	}
	rest := strings.Fields(p.plain[at+1])
	if len(rest) == 0 {
		return l
	}
	return l + rest[0]
}

// helpFind moves to the next line (or the one before, going back) that
// holds the query, ignoring case, wrapping round the page.
func (m *Model) helpFind(forward bool) {
	p := m.help
	q := strings.ToLower(p.query)
	from := p.hit
	if from < 0 {
		from = p.top - 1
		if !forward {
			from = p.top
		}
	}
	n := len(p.plain)
	for i := 1; i <= n; i++ {
		at := (from + i) % n
		if !forward {
			at = ((from-i)%n + n) % n
		}
		if strings.Contains(strings.ToLower(p.from(at)), q) {
			p.hit = at
			p.top = max(min(at-2, m.helpLastTop()), 0)
			return
		}
	}
	m.notice = "Not found: " + p.query
}

// helpBox draws help at its full size: its title, or the search being
// typed, then its lines with the one the last search found marked.
func (m *Model) helpBox() string {
	p := m.helpLines()
	_, _, w, h := m.paletteRect()
	inner, shown := m.helpInner()
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text := base.Foreground(t.Text)
	left := text.Render("HELP · every key")
	if p.search != nil {
		_, room := headRoom(inner, "")
		_, query := queryView(p.search, room)
		left = base.Foreground(m.theme.Focus).Render("/") + text.Render(" "+query)
	}
	var rows []string
	for at := p.top; at < min(p.top+shown, len(p.lines)); at++ {
		mark := base.Render(" ")
		if at == p.hit {
			mark = base.Foreground(t.Focus).Render("›")
		}
		rows = append(rows, mark+p.lines[at])
	}
	return m.headedBox(left, "", rows, w, h)
}
