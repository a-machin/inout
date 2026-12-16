package app

// This file is help: every key grouped by block (S10), as the keymap has
// them (so rebinds show), then the README's sections on using InOut. It's a
// float the size of the palette, scrolls like a list and searches with /.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// helpSkips is the README sections the help page leaves out: building and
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
	_, room := headRoom(w, helpSearchKeys)
	at, _ := queryView(s, room)
	return headedBoxX + queryPrompt + at, headedBoxY, !m.floatEasing(m.help.eased)
}

func (helpFloat) Hints(m *Model) []Hint {
	if m.help.search != nil {
		return []Hint{{Key: "⏎", Label: "find"}, {Key: "esc", Label: "cancel"}}
	}
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	hints := []Hint{{Key: move, Label: "scroll"}}
	if m.set.Vim {
		hints = append(hints, Hint{Key: "^d/u", Label: "half"})
	}
	return append(hints, Hint{Key: "/", Label: "search"}, Hint{Key: "n/N", Label: "next"}, Hint{Key: "esc", Label: "close"})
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

// helpKeyLines is help's key list, grouped by block (S10). Each key is read
// from km, so a remapped key shows its new one and an unbound one drops its
// row; the keys after the prefix are a fixed table, so those never change.
// An action with several keys shows its first: the others are other ways a
// terminal sends the same key (ctrl+? for ctrl+shift+?), or spares. With vim
// off the keys it adds in a list (h j k l and za) are left out.
// plugins are the plugin commands, for the decisions keys and PLUGIN KEYS.
func helpKeyLines(km keys.Keymap, plugins []protocol.PluginCommand, vim bool) []helpRow {
	var out []helpRow
	shown := map[string]bool{} // the keys the groups before EVERYTHING ELSE show
	direct := func(a keys.Action) string {
		k := km.DirectKey(a)
		shown[k] = true
		return k
	}
	prefix := func(a keys.Action) string {
		k := km.PrefixKeyFor(a)
		shown[k] = true
		return k
	}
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
			out = append(out, keep...)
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
	// The arrows after the prefix do the same.
	allArrows := true
	for _, a := range []keys.Action{keys.FocusLeft, keys.FocusDown, keys.FocusUp, keys.FocusRight} {
		allArrows = isArrowKey(strings.TrimPrefix(prefix(a), km.Prefix()+" ")) && allArrows
	}
	arrowsAfter := ""
	if allArrows {
		arrowsAfter = km.Prefix() + " arrows"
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
	group("MOVING BETWEEN BLOCKS",
		helpRow{Keys: between, What: "the block in that direction"},
		helpRow{Keys: arrowsAfter, What: "the same, after the prefix"},
		helpRow{Keys: inList, What: "the same, without ctrl+shift"},
		helpRow{Keys: back, What: "back to the terminal"},
		helpRow{Keys: direct(keys.FocusList), What: "column 2, or the projects when they're hidden"})

	group("HARNESSES",
		helpRow{Keys: direct(keys.TopHarness), What: "main harness (again: back)"},
		helpRow{Keys: direct(keys.Harness), What: "this project's harness"},
		helpRow{Keys: joinKeys(" / ", prefix(keys.TopHarness), prefix(keys.Harness)), What: "the same two"})

	// The lists' keys are a fixed table (the moves are keys.Nav's), and 1-9
	// are the numbered rows.
	numbered := ""
	if _, ok := km.List("1"); ok {
		numbered = "1-9"
	}
	open := km.ListKeys(keys.ListOpen)
	move, fold := "arrows", append(slices.Clone(open), km.ListKeys(keys.ListFold)...)
	if vim {
		move, fold = "j k / arrows", append(fold, "za")
	}
	group("IN COLUMNS 1 AND 2",
		helpRow{Keys: move, What: "move (into the next block at the end)"},
		helpRow{Keys: joinKeys(" / ", append(slices.Clone(open), "click")...), What: "open"},
		helpRow{Keys: joinKeys(" / ", fold...), What: "fold a group"},
		helpRow{Keys: numbered, What: "that project or session"},
		helpRow{Keys: list(keys.Search), What: "search"},
		helpRow{Keys: list(keys.NewProject), What: "new project"},
		helpRow{Keys: joinKeys(" ", list(keys.MoveTab), list(keys.Archive), list(keys.CloseTab), list(keys.RenameTab)), What: "move, archive, close, rename"},
		helpRow{Keys: list(keys.Restore), What: "restore (Archived)"},
		helpRow{Keys: joinKeys(" ", list(keys.MoveTabLater), list(keys.MoveTabEarlier)), What: "move a session"},
		helpRow{Keys: list(keys.Record), What: "Claude's record"},
		helpRow{Keys: joinKeys(" / ", list(keys.NextLink), list(keys.PrevLink)), What: "links in the Session block"})

	var moves []string
	for _, a := range []keys.Action{keys.MoveTabEarlier, keys.MoveTabLater} {
		moves = append(moves, km.DirectKeysOf(a)...)
	}
	for _, k := range moves {
		shown[k] = true
	}
	byNumber := ""
	if p := km.Prefix(); p != "" {
		byNumber = p + " 1-9"
	}
	for n := 1; n <= 9; n++ {
		prefix(keys.GoToTab(n)) // byNumber has them
	}
	group("SESSIONS",
		pair(keys.NextTab, keys.PrevTab, "next", "previous", " in column 2"),
		pair(keys.NextPlace, keys.PrevPlace, "next", "previous", " in column 1"),
		helpRow{Keys: byNumber, What: "that session in this project"},
		helpRow{Keys: direct(keys.GoToNeedsYou), What: "go to what needs you"},
		helpRow{Keys: direct(keys.NewTab), What: "new session (shell) in this project"},
		helpRow{Keys: prefix(keys.NewClaudeTab), What: "new Claude session"},
		helpRow{Keys: direct(keys.ReopenTab), What: "reopen the last closed"},
		helpRow{Keys: arrowsOf(moves), What: "move a session"})

	// The view's own keys are sideBlock's: the moves, and z, x and esc.
	scroll, across := "up down", "left right"
	if vim {
		scroll, across = "j k / arrows", "h l / arrows"
	}
	group("SIDE VIEW",
		helpRow{Keys: joinKeys(" / ", direct(keys.SideView), prefix(keys.SideView)), What: "go to it, and back to the session"},
		helpRow{Keys: scroll, What: "scroll"},
		helpRow{Keys: across, What: "sideways, when it's cut off"},
		helpRow{Keys: "z", What: "bigger, and back"},
		helpRow{Keys: list(keys.CloseTab), What: "close (asks first)"},
		helpRow{Keys: joinKeys(" / ", km.ListKeys(keys.ListBack)...), What: "back to the session"})

	// The decisions plugin's two keys: its overlay on a direct key, its big
	// picture after the prefix. The plugin is matched by name because S10
	// lists its two floats with InOut's own; any other plugin's keys go
	// under PLUGIN KEYS.
	var overlay, bigPicture string
	for _, c := range plugins {
		if c.Plugin != "decisions" {
			continue
		}
		for _, k := range km.PluginKeys(keys.Action(c.ID)) {
			shown[k] = true
			if strings.HasPrefix(k, km.Prefix()+" ") {
				bigPicture = cmp.Or(bigPicture, k)
			} else {
				overlay = cmp.Or(overlay, k)
			}
		}
	}
	group("FLOATS",
		helpRow{Keys: overlay, What: "decisions overlay"},
		helpRow{Keys: bigPicture, What: "decisions, big picture"},
		helpRow{Keys: direct(keys.Float), What: "floating space"},
		pair(keys.Notes, keys.RecordFloat, "notes", "Claude's record", ""),
		helpRow{Keys: joinKeys(" / ", direct(keys.Palette), prefix(keys.Palette)), What: "palette"},
		helpRow{Keys: joinKeys(" / ", direct(keys.Help), prefix(keys.Help)), What: "help"})

	// Copy mode and the prefix, then every key not shown above (a direct key
	// or one after the prefix) with its action's name.
	var rest []helpRow
	if k := direct(keys.CopyMode); k != "" {
		rest = append(rest, helpRow{Keys: k, What: "copy mode"})
	}
	if p := km.Prefix(); p != "" {
		shown[p] = true
		rest = append(rest, helpRow{Keys: p, What: "prefix (" + p + " twice sends it)"})
	}
	for _, a := range keys.All() {
		for _, k := range []string{km.DirectKey(a), km.PrefixKeyFor(a)} {
			if k != "" && !shown[k] {
				shown[k] = true
				rest = append(rest, helpRow{Keys: k, What: a.Label()})
			}
		}
	}
	group("EVERYTHING ELSE", rest...)

	var plug []helpRow
	for _, c := range plugins {
		if ks := km.PluginKeys(keys.Action(c.ID)); c.Plugin != "decisions" && len(ks) > 0 {
			plug = append(plug, helpRow{Keys: joinKeys(" / ", ks...), What: pluginLabel(c)})
		}
	}
	group("PLUGIN KEYS", plug...)
	return out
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
	heading := base.Foreground(t.Accent).Bold(true)
	title := base.Foreground(t.Muted)
	keyStyle := base.Foreground(t.Accent)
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
	add(title.Render("…then the README"))
	add("")
	for _, l := range readmeLines(inout.Readme, heading, keyStyle, text) {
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

// readmeLines turns the README's markdown into styled lines, one per
// paragraph, heading or table row: headings in the heading style, `code`
// in the key style, tables as aligned columns. The title, its intro and
// the sections in helpSkips are left out.
func readmeLines(md string, heading, code, text lipgloss.Style) []string {
	inline := func(s string) string {
		parts := strings.Split(s, "`")
		var b strings.Builder
		for i, part := range parts {
			if i%2 == 1 {
				b.WriteString(code.Render(part))
			} else {
				b.WriteString(text.Render(part))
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
					widths[i] = max(widths[i], len(strings.ReplaceAll(c, "`", "")))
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
	skip := true // until the first section heading: the title and intro
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(trimmed, "## "); ok {
			flushPara()
			flushTable()
			skip = helpSkips[name]
			if !skip {
				if len(out) > 0 && out[len(out)-1] != "" {
					out = append(out, "")
				}
				out = append(out, heading.Render(name), "")
			}
			continue
		}
		if skip {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "|"):
			flushPara()
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
				continue // the row under the header
			}
			rows = append(rows, cells)
		case trimmed == "":
			flushPara()
			flushTable()
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
		case strings.HasPrefix(trimmed, "- "):
			flushPara()
			flushTable()
			para = append(para, "• "+strings.TrimPrefix(trimmed, "- "))
			flushPara()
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
		if strings.Contains(strings.ToLower(p.plain[at]), q) {
			p.hit = at
			p.top = max(min(at-2, m.helpLastTop()), 0)
			return
		}
	}
	m.notice = "Not found: " + p.query
}

// The keys at the right of help's title row: as it's read, and while a
// search is being typed there.
const (
	helpKeys       = "/ search · esc"
	helpSearchKeys = "⏎ find · esc"
)

// helpBox draws help at its full size: its title, or the search being
// typed, then its lines with the one the last search found marked.
func (m *Model) helpBox() string {
	p := m.helpLines()
	_, _, w, h := m.paletteRect()
	inner, shown := m.helpInner()
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text := base.Foreground(t.Text)
	left, right := text.Render("HELP · every key"), helpKeys
	if p.search != nil {
		keys, room := headRoom(inner, helpSearchKeys)
		_, query := queryView(p.search, room)
		left, right = base.Foreground(focusBorder).Render("/")+text.Render(" "+query), keys
	}
	var rows []string
	for at := p.top; at < min(p.top+shown, len(p.lines)); at++ {
		mark := base.Render(" ")
		if at == p.hit {
			mark = base.Foreground(t.Accent).Render("›")
		}
		rows = append(rows, mark+p.lines[at])
	}
	return m.headedBox(left, right, rows, w, h)
}
