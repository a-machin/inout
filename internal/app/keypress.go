package app

import (
	"github.com/AaronMachin/inout/internal/barorder"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.link != linkUp {
		if m.link == linkUnreachable && k == "q" {
			return tea.Quit
		}
		return nil
	}
	m.notice = ""
	if m.drag != nil && k == "esc" {
		m.drag = nil // the dragged tab stays where it was
		return nil
	}
	if m.panelKeys() && m.mode == modeTab && k != m.keymap.Prefix() {
		m.sendKey(msg) // the panel's: the tab's scrollback is left alone
		return nil
	}
	if m.scrolledBack() && !m.keepsScroll(k) {
		// Any key returns to the live screen, and still does what it does
		// there, except copy mode's keys: copy mode starts where you are.
		m.toLive()
	}
	if m.scrolledBack() && m.mode == modeTab && m.shell.float == nil && m.searching() == nil && (k == "[" || k == "]") {
		m.jumpPrompt(k == "[")
		return nil
	}
	switch m.mode {
	case modeCopy:
		return m.copyKey(msg)
	case modeOffer:
		return m.offerKey(k)
	case modeFound:
		return m.foundKey(k)
	case modeTabHistory:
		m.tabHistoryKey(k)
		return nil
	case modeProjectPicker:
		m.pickerKey(k)
		return nil
	case modePluginList:
		m.pluginListKey(k)
		return nil
	case modeSettings:
		return m.settingsKey(k, msg.Text)
	case modeHome:
		return m.homeKey(k, msg.Text)
	case modeCommand:
		m.commandKey(k)
		return nil
	case modePins:
		return m.pinsKey(k)
	case modePluginPopup:
		return m.pluginPopupKey(k)
	case modePluginInput:
		return m.pluginInputKey(k, msg.Text)
	case modeConfirm:
		return m.confirmKey(k)
	case modeRename:
		switch m.input.Feed(k, msg.Text) {
		case Accepted:
			if name := strings.TrimSpace(m.input.Value()); name != "" {
				m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.renaming, Name: name})
			}
			m.mode, m.input = m.back, nil
		case Cancelled:
			m.mode, m.input = m.back, nil
		}
		return nil
	case modePrefix:
		m.mode, m.popupShown = modeTab, false
		a, ok := m.keymap.AfterPrefix(k)
		if !ok {
			return nil
		}
		if a == keys.SendToTab {
			if f := m.shell.float; f != nil {
				_, cmd := f.Key(m, msg) // a float's own: never the terminal under it
				return cmd
			}
			m.sendKey(msg)
			return nil
		}
		if a == keys.Palette {
			return m.openPalette(k == ":")
		}
		if m.keymap.IsPlugin(a) && !m.pluginKeyHolds(m.contextTab(), string(a), "prefix "+k) {
			return nil // keys after the prefix never reach the tab
		}
		return m.do(a)
	case modeTabBar:
		return m.tabBarKey(k)
	}
	if f := m.shell.float; f != nil {
		return m.floatKey(f, msg)
	}
	if m.harnessUp && m.harnessKey(k) {
		return nil // esc esc put it away
	}
	if k == m.keymap.Prefix() {
		return m.startPrefix()
	}
	if m.panelKeys() {
		m.sendKey(msg) // every other key, Esc too, is the panel's
		return nil
	}
	blk := m.blockAt(m.shell.focus)
	if blk != nil && !m.focusable(m.shell.focus) {
		// The columns went (zoom, or a window too narrow for them): keys
		// go to the terminal, not to a block nobody can see.
		m.Focus(BlockTerminal)
		blk = nil
	}
	if a, ok := m.keymap.Direct(k); ok {
		if m.keymap.IsPlugin(a) && !m.pluginKeyHolds(m.contextTab(), string(a), k) {
			if blk != nil {
				return m.listKey(blk, msg)
			}
			m.sendKey(msg) // not its place here: the tab gets it
			return nil
		}
		return m.do(a)
	}
	if blk != nil {
		return m.listKey(blk, msg)
	}
	m.sendKey(msg)
	return nil
}

// startPrefix goes into prefix mode, with the key popup after its delay.
func (m *Model) startPrefix() tea.Cmd {
	m.mode = modePrefix
	m.prefixSeq++
	if m.set.KeyPopup.DelayMs <= 0 {
		m.popupShown = true
		return nil
	}
	seq := m.prefixSeq
	return tea.Tick(time.Duration(m.set.KeyPopup.DelayMs)*time.Millisecond, func(time.Time) tea.Msg { return popupMsg{seq} })
}

// keepsScroll reports whether k, pressed while scrolled back, leaves the
// view where it is: [ and ] in a tab with prompts to jump between, the
// copy-mode key, the prefix, the copy-mode key after the prefix, and any
// key while the palette or help is open over the tab.
func (m *Model) keepsScroll(k string) bool {
	if m.paletteUp() || m.helpUp() {
		return true
	}
	switch m.mode {
	case modeTab:
		// [ and ] jump between A's prompts (see jumpPrompt), in a tab that has any.
		a, ok := m.keymap.Direct(k)
		jumps := (k == "[" || k == "]") && len(m.promptsOf(m.termID())) > 0
		return k == m.keymap.Prefix() || jumps || ok && a == keys.CopyMode
	case modePrefix:
		a, ok := m.keymap.AfterPrefix(k)
		return ok && a == keys.CopyMode
	}
	return false
}

// sendKey sends a key to the focused terminal's program.
func (m *Model) sendKey(msg tea.KeyPressMsg) {
	if !m.panelKeys() && m.nothingOpenTerm() {
		return // nothing open: never another project's session
	}
	pk := protocol.KeyFrom(uv.Key(msg))
	if !m.panelKeys() {
		pk = m.alongTheLine(m.termID(), msg.String(), pk)
	}
	m.toTerm(protocol.Message{Type: protocol.TypeKey, Key: &pk})
}

// sendKeyTo sends a key to tab's program, as sendKey does to the focused
// terminal's: a float showing a tab sends its keys with it.
func (m *Model) sendKeyTo(tab string, msg tea.KeyPressMsg) {
	if tab == "" {
		return
	}
	pk := m.alongTheLine(tab, msg.String(), protocol.KeyFrom(uv.Key(msg)))
	m.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &pk})
}

// alongTheLine turns the keys that move along a line into the Emacs keys both
// zsh and Claude Code read, as the floating terminal did: Cmd+Left and
// Cmd+Right are Ctrl+A and Ctrl+E, Option+Left and Option+Right are Esc b and
// Esc f. Home and End are Ctrl+A and Ctrl+E at a shell prompt or in a Claude
// (tab id's), and go to a running program (less, vim) as they are. Any other
// key is returned as it came.
func (m *Model) alongTheLine(id, name string, pk protocol.Key) protocol.Key {
	emacs := func(r rune, mod uv.KeyMod) protocol.Key {
		return protocol.Key{Code: r, Mod: int(mod)}
	}
	switch name {
	// Terminals that send Cmd+Left as ESC [1;9D (kitty flag 1) arrive as meta,
	// not super: ultraviolet reads modifier 9 on an arrow as meta.
	case "super+left", "meta+left":
		return emacs('a', uv.ModCtrl)
	case "super+right", "meta+right":
		return emacs('e', uv.ModCtrl)
	case "alt+left":
		return emacs('b', uv.ModAlt)
	case "alt+right":
		return emacs('f', uv.ModAlt)
	case "home", "end":
		if !m.atPromptOrClaude(id) {
			return pk
		}
		if name == "home" {
			return emacs('a', uv.ModCtrl)
		}
		return emacs('e', uv.ModCtrl)
	}
	return pk
}

// atPromptOrClaude reports whether tab id is a shell with nothing running in
// it, or has a Claude in it. A tab the window doesn't know is neither.
func (m *Model) atPromptOrClaude(id string) bool {
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats} {
		for _, t := range list {
			if t.ID == id {
				return !t.Running || hasClaude(t)
			}
		}
	}
	return false
}

// do runs an action on the focused tab.
func (m *Model) do(a keys.Action) tea.Cmd {
	if movesWindow(a) {
		m.dropFloats()
		if was := m.focused; m.searching() != nil {
			defer func() {
				if m.focused != was {
					m.leaveSearch() // with nowhere to go it stays up
				}
			}()
		}
	}
	at := m.focusedIndex()
	if n := a.TabNumber(); n > 0 {
		// The window numbers as column 2 does: sessions only (barorder.Rows).
		if rows := barorder.Rows(m.allTabs, m.projects, m.project); n <= len(rows) {
			m.goToRow(rows[n-1])
		}
		return nil
	}
	if _, ok := m.pluginCommand(string(a)); ok {
		m.runPlugin(string(a))
		return nil
	}
	if a == keys.RecordFloat {
		return m.toggleRecord()
	}
	if f := a.Forward(); f != "" {
		// Its own float isn't built yet: it runs the plugin command that
		// had its key, so the key does what it did.
		m.runPlugin(f)
		return nil
	}
	if m.floatShown {
		// The floating space shows (or its first terminal is being made):
		// next, previous, new and close are its own.
		switch a {
		case keys.NextTab:
			m.switchSpace(1)
			return nil
		case keys.PrevTab:
			m.switchSpace(-1)
			return nil
		case keys.NewTab:
			m.newSpaceTab("", "")
			return nil
		case keys.CloseTab:
			m.closeFloat()
			return nil
		}
	}
	if m.harnessUp && (a == keys.NextTab || a == keys.PrevTab) {
		// The server steps from the window's focused tab, which is the
		// harness while it shows: put it away first, so the step is from
		// the tab under it.
		m.hideHarness()
		m.syncShow()
	}
	switch a {
	case keys.Float, keys.Harness, keys.TopHarness:
		// They're boxes over the tab too: one at a time.
		m.closeFloats()
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab:
		kind := "shell"
		if a == keys.NewClaudeTab {
			kind = "claude"
		}
		m.newSeq++
		m.pendingNew++
		msg := protocol.Message{Type: protocol.TypeNew, ID: "new-" + strconv.Itoa(m.newSeq), Kind: kind}
		if m.harnessUp {
			// The server's focused tab is the harness: the new tab goes
			// after the tab under it, in that tab's project.
			msg.Tab = m.focused
		}
		m.send(msg)
	case keys.NextTab:
		return m.walk(1)
	case keys.PrevTab:
		return m.walk(-1)
	case keys.MoveTabEarlier, keys.MoveTabLater:
		m.moveAmongSiblings(at, a == keys.MoveTabLater)
	case keys.ProjectPicker:
		m.openProjectPicker("")
	case keys.MoveTab:
		return m.moveSession()
	case keys.CloseTab:
		m.closeTab(at, modeTab)
	case keys.RenameTab:
		m.renameTab(at, modeTab)
	case keys.ReloadTab:
		m.reloadTab(at, modeTab)
	case keys.ReloadAllTabs:
		m.reloadAll(modeTab)
	case keys.FocusLeft:
		// A focus move from a float puts every float away first (and does
		// not go back to the earlier block), so the move isn't made
		// underneath it and lost when it closes.
		m.dropFloats()
		if m.harnessUp {
			// Left from the harness drop-down puts it away and lands on
			// column 2, as a harness float's does (decided.md, Floats).
			m.hideHarness()
			m.syncShow()
			m.Focus(BlockList)
			return nil
		}
		return m.moveFocus(dirLeft)
	case keys.FocusDown:
		m.dropFloats()
		return m.moveFocus(dirDown)
	case keys.FocusUp:
		m.dropFloats()
		return m.moveFocus(dirUp)
	case keys.FocusRight:
		m.dropFloats()
		return m.moveFocus(dirRight)
	case keys.FocusList:
		m.dropFloats()
		m.Focus(BlockList)
	case keys.Detach:
		m.shell.list.quit(m)
		return tea.Quit
	case keys.QuitAll:
		m.ask("Close every tab and stop InOut?", "Every tab's program stops, and InOut's server with them.",
			"stop everything", "cancel", modeTab, func() tea.Cmd {
				m.send(protocol.Message{Type: protocol.TypeShutdown})
				m.shell.list.quit(m)
				return tea.Quit
			})
	case keys.CopyMode:
		m.startCopy()
	case keys.Palette:
		return m.openPalette(false)
	case keys.Rail:
		m.stub("The rail", "2I")
	case keys.Zoom:
		m.stopSlide()
		m.zoomed = !m.zoomed
		m.refocus() // zoomed, the columns go
		m.syncShow()
	case keys.Float:
		m.toggleFloat()
		m.focusBox()
	case keys.Harness:
		m.toggleHarness(false)
		m.focusBox()
	case keys.TopHarness:
		m.toggleHarness(true)
		m.focusBox()
	case keys.Forum:
		m.goToForum()
	case keys.Help:
		return m.openHelp()
	case keys.Search:
		return m.openSearch()
	case keys.GoToNeedsYou:
		return m.goToNeedsYou()
	case keys.Notifications:
		m.toggleNotifications()
	case keys.TabHistory:
		m.openTabHistory()
	case keys.Settings:
		m.openSettings()
	case keys.ReopenTab:
		m.send(protocol.Message{Type: protocol.TypeReopen})
	case keys.Pins:
		m.openPins()
	case keys.PinCopied:
		m.pinCopied()
	case keys.ReloadSettings:
		if m.reloadSettings(true) == nil {
			return m.motionRead()
		}
	}
	return nil
}

// focusBox gives the terminal focus when the harness or the floating space
// is over it, so what's typed goes there and not to a column behind it,
// where x closes a session.
func (m *Model) focusBox() {
	if m.harnessUp || m.floatShown {
		m.Focus(BlockTerminal)
	}
}

// hasClaude reports whether a Claude is in tab: a Claude tab, or a shell tab
// one is running in (State is set while it runs and cleared when it ends).
func hasClaude(tab protocol.TabInfo) bool { return tab.Kind == "claude" || tab.State != "" }

// closeTab closes tab at, asking first when something runs in it.
func (m *Model) closeTab(at int, back mode) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab := m.tabs[at]
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab.ID})
		return nil
	}
	if !tab.Running {
		close()
		return
	}
	body := "Its program stops. This can't be undone."
	if hasClaude(tab) {
		body = "Its program stops. The Claude session can be resumed later."
	}
	m.ask("Close "+tab.Name+"?", body, "close", "keep it", back, close)
}

// reloadTab moves tab at onto the build now installed, asking first. A
// holder too old to swap itself has its program started again, and the
// question says so.
func (m *Model) reloadTab(at int, back mode) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab, n := m.tabs[at], strconv.Itoa(m.tabNumber(m.tabs[at].ID))
	body := "It moves onto the newer InOut build and keeps running."
	if tab.OldHolder {
		body = "Its program is from an older InOut and has to restart."
	}
	if hasClaude(tab) {
		body += " Claude resumes the same session."
	}
	m.ask("Reload tab "+n+"?", body, "reload", "keep it", back, func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReload, Tab: tab.ID})
		return nil
	})
}

// reloadAll moves every tab, floating terminals included, onto the build
// now installed, asking first.
func (m *Model) reloadAll(back mode) {
	all := append(slices.Clone(m.allTabs), m.floats...)
	if len(all) == 0 {
		return
	}
	restarts := 0
	for _, t := range all {
		if t.OldHolder {
			restarts++
		}
	}
	what := "they keep running"
	if restarts > 0 {
		what = strconv.Itoa(restarts) + " will restart their program"
	}
	// Floats are counted apart: the bar doesn't show them.
	count := plural(len(m.allTabs), "tab")
	if n := len(m.floats); n > 0 {
		count += " and " + plural(n, "floating terminal")
	}
	m.ask("Reload "+count+"?", upperFirst(what)+".", "reload", "cancel", back, func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReloadAll})
		return nil
	})
}

func (m *Model) renameTab(at int, back mode) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	m.mode, m.back = modeRename, back
	m.renaming = m.tabs[at].ID
	m.input = NewInput(m.tabs[at].Name, m.set.Vim)
}

// ask puts a y/n question in a popup over the dimmed screen: title and body
// say what will happen, yesLabel and noLabel what the keys do.
func (m *Model) ask(title, body, yesLabel, noLabel string, back mode, yes func() tea.Cmd) {
	m.mode, m.back = modeConfirm, back
	m.confirm = &confirmation{title: title, body: body, yesLabel: yesLabel, noLabel: noLabel, yes: yes, shown: m.now()}
	m.startEaseIn()
}

// upperFirst is s with its first letter a capital.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// confirmKey is a key while a y/n question shows: dead for offerArm so a key
// already being typed can't answer it, then y says yes, n and Esc say no and
// anything else does nothing.
func (m *Model) confirmKey(k string) tea.Cmd {
	if m.now().Sub(m.confirm.shown) < offerArm {
		return nil
	}
	switch k {
	case "y":
		c := m.confirm
		m.mode, m.confirm = m.back, nil
		return c.yes()
	case "n", "esc":
		m.mode, m.confirm = m.back, nil
	}
	return nil
}

// enterTabBar gives the tab bar the keys, the selection on the focused tab
// (or the folded tab it is under).
func (m *Model) enterTabBar() {
	if m.zoomed {
		m.zoomed = false // there's no bar to move through while zoomed
		m.syncShow()
	}
	m.mode, m.barSel, m.barPick, m.foldKey = modeTabBar, m.shownTab(max(m.focusedIndex(), 0)), barPick{}, false
	m.nav.Reset()
}

// tabOnlyBarKeys is the tab bar's keys that act on the selected tab, which
// do nothing while the selection is a row that isn't one.
var tabOnlyBarKeys = []string{"x", "r", "m", "f", "c", "K", "J", "H", "L", "-", "+"}

// tabBarKey handles a key in tab bar mode.
func (m *Model) tabBarKey(k string) tea.Cmd {
	if d := m.walkStep(k); d != 0 {
		// Next and previous move the highlight here, as ctrl+n/p do.
		m.foldKey = false
		m.barStep(d)
		return nil
	}
	if fold := m.foldKey; fold || k == "z" && m.set.Vim {
		// z waits for the a of za, which folds or unfolds the highlighted tab.
		m.foldKey = !fold
		if fold && k == "a" && m.barOnTab() && m.barSel < len(m.tabs) {
			m.setFold(m.barSel, !m.folded[m.tabs[m.barSel].ID])
		}
		if fold && k != "a" {
			return m.tabBarKey(k)
		}
		return nil
	}
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		m.mode = modeTab
		n := int(k[0] - '0')
		// The number A can see: the browsed list's while browsing.
		if rows := m.numberedRows(); n <= len(rows) {
			m.goToRow(rows[n-1])
		}
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.TabBar {
		m.mode = modeTab
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && m.keymap.IsPlugin(a) && !keys.IsNavKey(k, false) {
		// A plugin's direct key (the decisions overlay's ctrl+shift+d)
		// leaves the tab bar and runs for the focused tab, as from the tab.
		// The tab bar's own movement keys (ctrl+n/p) stay its own, and a
		// key whose contexts don't hold falls through to the tab bar.
		if tab, _ := m.focusedTab(); m.pluginKeyHolds(tab, string(a), k) {
			m.mode = modeTab
			return m.do(a)
		}
	}
	if !m.barOnTab() {
		if _, ok := m.keymap.Bar(k); ok || slices.Contains(tabOnlyBarKeys, k) {
			return nil // they act on a tab, and the selection isn't one
		}
	}
	if m.barPluginKey(k) {
		return nil
	}
	switch k {
	case "x":
		m.closeTab(m.barSel, modeTabBar)
		return nil
	case "r":
		m.renameTab(m.barSel, modeTabBar)
		return nil
	case "m":
		if m.barSel >= 0 && m.barSel < len(m.tabs) {
			m.openProjectPicker(m.tabs[m.barSel].ID)
		}
		return nil
	case "f":
		m.showFound(m.barSel)
		return nil
	case "c":
		m.showCommand(m.barSel)
		return nil
	case "q":
		m.mode = modeTab
		return nil
	case "K":
		m.moveAmongSiblings(m.barSel, false)
		return nil
	case "J":
		m.moveAmongSiblings(m.barSel, true)
		return nil
	case "H", "L":
		if m.set.Vim {
			m.moveAmongSiblings(m.barSel, k == "L")
		}
		return nil
	case "-", "+":
		m.setFold(m.barSel, k == "-")
		return nil
	case "h", "l":
		if !m.set.Vim {
			return nil
		}
		// The floatterm's previous and next: up and down, counts included.
		k = map[string]string{"h": "k", "l": "j"}[k]
	}
	move, count, ok := m.nav.Feed(k)
	if !ok {
		return nil
	}
	page := max(m.barRows()/4, 1)
	all := len(m.tabs) + len(m.projects) + 1 // more than the rows: a step to either end
	switch move {
	case keys.Up:
		m.barStep(-count)
	case keys.Down:
		m.barStep(count)
	case keys.HalfPageUp:
		m.barStep(-page * count)
	case keys.HalfPageDown:
		m.barStep(page * count)
	case keys.Top:
		m.barStep(-all)
	case keys.Bottom:
		m.barStep(all)
	case keys.Accept:
		if m.barPick.back {
			return m.goBack(m.barProject()) // as clicking it does
		}
		if !m.barOnTab() {
			m.browseTo(m.barPick.project) // the screen stays on the tab
			return nil
		}
		m.mode = modeTab
		if m.barSel >= 0 && m.barSel < len(m.tabs) {
			m.focusAsInput(m.tabs[m.barSel].ID)
		}
	case keys.Cancel:
		m.mode = modeTab
	}
	return nil
}

// plural is n things: "1 tab", "3 tabs".
func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// noForumHere is the notice for the forum key at the top level.
const noForumHere = "The top level has no forum"

// goToForum asks the server to move the window to its project's forum
// tab, opening it when it isn't open. The harness, dropped down over the
// tab, is put away first, as the window is leaving that tab.
func (m *Model) goToForum() { m.goToForumOf(m.project) }

// goToForumOf is goToForum for project, the window's or another.
func (m *Model) goToForumOf(project string) {
	if project == "" {
		m.notice = noForumHere
		return
	}
	m.openForum(project)
}

// openForum asks the server to move the window to project's forum tab. The
// harness, dropped down over the tab, is put away first, as the window is
// leaving that tab.
func (m *Model) openForum(project string) {
	if m.harnessUp {
		m.hideHarness()
		m.syncShow()
	}
	m.leaveSearch()
	m.send(protocol.Message{Type: protocol.TypeForum, Project: project})
}

// goToBoard goes to the window's project's board, as goToForum goes to its
// forum: the server opens the board tab when there isn't one.
func (m *Model) goToBoard() {
	if m.project == "" {
		return
	}
	if m.harnessUp {
		m.hideHarness()
		m.syncShow()
	}
	m.leaveSearch()
	m.send(protocol.Message{Type: protocol.TypeBoard, Project: m.project})
}

// goToRow goes to row r of a list: its tab, or into its project.
func (m *Model) goToRow(r barorder.Row) {
	if r.Project != "" {
		m.landProject(r.Project)
		return
	}
	m.goToTab(r.Tab)
}

// goToTab goes to tab id as a click on it does, from anywhere (the server
// moves the window into the tab's project), unfolding what hides it.
func (m *Model) goToTab(id string) {
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	m.setPanelFocus(false)
	m.focusAsInput(id)
	m.revealTab(id)
}

// landProject goes into project id, onto its first tab in the bar's
// order; a project with no tabs has the server switch the window to it.
func (m *Model) landProject(id string) {
	if tabs, _ := barorder.Tabs(m.allTabs, id); len(tabs) > 0 {
		m.goToTab(tabs[0].ID)
		return
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	m.setPanelFocus(false)
	m.send(protocol.Message{Type: protocol.TypeProject, Project: id})
}

// walk goes delta (1 or -1) rows round the list the window is in
// (barorder.Rows, column 2's), wrapping at the ends: a project's sessions
// (not its forum or main agent), or at the top level the loose tabs (not
// the harness or the projects, which column 1 numbers). It goes on from
// the focused tab. Until the
// server says the window is in a project a press went into (walkInto),
// presses quicker than its answer go round that project's list; a tab
// moved to another project some other way doesn't take them with it.
// From no row of the list next goes to the first and previous to the
// last. A project with no tabs has nothing to go round.
func (m *Model) walk(delta int) tea.Cmd {
	project := m.project
	if m.walkInto != "" && m.projectOf(m.focused) == m.walkInto {
		project = m.walkInto
	}
	rows := barorder.Rows(m.allTabs, m.projects, project)
	if len(rows) == 0 {
		return nil
	}
	at := slices.Index(rows, barorder.Row{Tab: m.focused})
	switch {
	case at >= 0:
		at = (at + delta + len(rows)) % len(rows)
	case delta > 0:
		at = 0
	default:
		at = len(rows) - 1
	}
	r := rows[at]
	m.goToRow(r)
	if r.Project != "" {
		m.walkInto = r.Project
	}
	return nil
}

// walkStep is 1 for next tab's key, -1 for previous tab's, else 0. In
// the tab bar and on Home they move the highlight.
func (m *Model) walkStep(k string) int {
	switch a, _ := m.keymap.Direct(k); a {
	case keys.NextTab:
		return 1
	case keys.PrevTab:
		return -1
	}
	return 0
}

// goBack is clicking Back, or Enter on it in the tab bar: out of project
// to the top level. With the tab bar open it stays open, its highlight on
// the project's row; otherwise Home opens with that row highlighted.
func (m *Model) goBack(project string) tea.Cmd {
	m.send(protocol.Message{Type: protocol.TypeProject, Project: ""})
	if m.mode == modeTabBar {
		m.headInBar("")
		m.barPick = barPick{project: project}
		return nil
	}
	m.openHome()
	m.homeSelectProject(project)
	m.homeSync()
	return m.homeFolders()
}

// headInBar shows project's list in the tab bar for the window going
// there (Back with the bar open). Until the server says the window is in
// it, the bar browses it and the server's answers on the way are let pass
// (see walkTo).
func (m *Model) headInBar(project string) {
	m.browseTo(project)
	if project == m.project {
		m.browsing, m.browse = false, ""
		m.walkTo, m.walkGoing = "", false
		return
	}
	m.walkTo, m.walkGoing = project, true
}
