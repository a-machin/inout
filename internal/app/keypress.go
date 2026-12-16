package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/barorder"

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
	if !m.opensAnew(k) && m.typingStopped() {
		return nil
	}
	m.stoppedAt = time.Time{}
	m.notice = ""
	m.typedAway() // until the key turns out to be typing
	if m.scrolledBack() && !m.keepsScroll(k) {
		// Any key returns to the live screen, and still does what it does
		// there, except copy mode's keys: copy mode starts where you are.
		m.toLive()
	}
	if m.scrolledBack() && m.mode == modeTab && (k == "[" || k == "]") && (m.openTabFloat() != nil || m.shell.float == nil && m.searching() == nil) {
		m.jumpPrompt(k == "[")
		return nil
	}
	switch m.mode {
	case modeCopy:
		return m.copyKey(msg)
	case modeOffer:
		return m.offerKey(k)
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
			m.mode, m.input = modeTab, nil
		case Cancelled:
			m.mode, m.input = modeTab, nil
		}
		return nil
	case modePrefix:
		m.mode, m.popupShown = modeTab, false
		a, ok := m.keymap.AfterPrefix(k)
		if !ok {
			return nil
		}
		if a == keys.SendToTab {
			if f := m.shell.float; f != nil && m.openTabFloat() == nil {
				_, cmd := f.Key(m, msg) // a float's own: never the terminal under it
				return cmd
			}
			if !m.keepForTab(msg) {
				m.sendKey(msg)
			}
			return nil
		}
		if a == keys.Palette {
			return m.openPalette(k == ":")
		}
		if m.keymap.IsPlugin(a) && !m.pluginKeyHolds(m.contextTab(), string(a), "prefix "+k) {
			return nil // keys after the prefix never reach the tab
		}
		return m.do(a)
	}
	if f := m.shell.float; f != nil {
		return m.floatKey(f, msg)
	}
	if k == m.keymap.Prefix() {
		return m.startPrefix()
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
			if m.keepForTab(msg) {
				return nil
			}
			if blk != nil {
				return m.listKey(blk, msg)
			}
			m.sendKey(msg) // not its place here: the tab gets it
			return nil
		}
		return m.do(a)
	}
	if m.keepForTab(msg) {
		return nil
	}
	if blk != nil {
		return m.listKey(blk, msg)
	}
	m.nowTyping(k)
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
	if m.nothingOpenTerm() {
		return // nothing open: never another project's session
	}
	m.sendKeyTo("", msg)
}

// sendKeyTo sends a key to tab id, "" for the focused terminal.
func (m *Model) sendKeyTo(id string, msg tea.KeyPressMsg) {
	pk := protocol.KeyFrom(uv.Key(msg))
	pk = m.alongTheLine(cmp.Or(id, m.termID()), msg.String(), pk)
	m.sendTo(id, protocol.Message{Type: protocol.TypeKey, Key: &pk})
}

// sendTo sends a key or paste to tab id, "" for the focused terminal.
func (m *Model) sendTo(id string, msg protocol.Message) {
	if id == "" {
		m.toTerm(msg)
		return
	}
	msg.Tab = id
	m.send(msg)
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
	if f := m.openFloatSpace(); f != nil && f.does(m, a) {
		return nil
	}
	if movesWindow(a) {
		m.dropFloats()
	}
	if was := m.focused; m.searching() != nil && (movesWindow(a) || a == keys.GoToNeedsYou) {
		defer func() {
			if m.focused != was {
				m.leaveSearch() // with nowhere to go it stays up
			}
		}()
	}
	if m.shell.float == nil && aboutOpenTab(a) && m.forTab() {
		return nil // A has asked for another session since
	}
	if f := m.shell.float; f != nil && aboutOpenTab(a) {
		// What's in front is the float, never the session behind it. Copy
		// mode works in a float, and the move picker's key puts it away.
		_, picker := f.(*movePicker)
		space := m.openSpaceFloat()
		switch {
		case a == keys.CloseTab && space != nil:
			m.closeSpaceTab(space)
			return nil
		case a == keys.CloseTab:
			return m.CloseFloat()
		case a == keys.CopyMode && m.openTabFloat() != nil, a == keys.MoveTab && picker:
		default:
			return nil
		}
	}
	at := m.focusedIndex()
	if n := a.TabNumber(); n > 0 {
		// The window numbers as column 2 does: sessions only (barorder.Rows).
		if rows := barorder.Rows(m.allTabs, m.projects, m.project); n <= len(rows) {
			m.goToTab(rows[n-1].Tab)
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
	if a == keys.Notes {
		m.goToNotes()
		return nil
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab:
		kind := "shell"
		if a == keys.NewClaudeTab {
			kind = "claude"
		}
		m.askNewTab(protocol.Message{Kind: kind})
	case keys.NextTab:
		return m.walk(1)
	case keys.PrevTab:
		return m.walk(-1)
	case keys.MoveTabEarlier, keys.MoveTabLater:
		m.moveAmongSiblings(at, a == keys.MoveTabLater)
	case keys.ProjectPicker:
		m.openProjectPicker()
	case keys.MoveTab:
		return m.moveSession()
	case keys.CloseTab:
		m.closeTab(at)
	case keys.RenameTab:
		m.renameTab(at)
	case keys.ReloadTab:
		m.reloadTab(at)
	case keys.ReloadAllTabs:
		m.reloadAll()
	case keys.FocusLeft:
		// A focus move from a float puts every float away first (and does
		// not go back to the earlier block), so the move isn't made
		// underneath it and lost when it closes.
		m.dropFloats()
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
		m.focusList()
	case keys.Detach:
		m.shell.list.quit(m)
		return tea.Quit
	case keys.QuitAll:
		m.ask("Close every tab and stop InOut?", "Every tab's program stops, and InOut's server with them.",
			"stop everything", "cancel", func() tea.Cmd {
				m.send(protocol.Message{Type: protocol.TypeShutdown})
				m.shell.list.quit(m)
				return tea.Quit
			})
	case keys.CopyMode:
		m.startCopy()
	case keys.Palette:
		return m.openPalette(false)
	case keys.Zoom:
		m.stopSlide()
		m.zoomed = !m.zoomed
		m.refocus() // zoomed, the columns go
		m.syncShow()
	case keys.Float:
		return m.toggleFloatSpace()
	case keys.Harness:
		return m.projectHarnessKey()
	case keys.TopHarness:
		return m.ToggleHarness("")
	case keys.Forum:
		m.goToForum()
	case keys.Board:
		m.goToBoard()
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
		m.askReopen("")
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

// hasClaude reports whether a Claude is in tab: a Claude tab, or a shell tab
// one is running in (State is set while it runs and cleared when it ends).
func hasClaude(tab protocol.TabInfo) bool { return tab.Kind == "claude" || tab.State != "" }

// closeTab closes tab at, asking first when something runs in it.
func (m *Model) closeTab(at int) {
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
	m.ask("Close "+tab.Name+"?", body, "close", "keep it", close)
}

// reloadTab moves tab at onto the build now installed, asking first. A
// holder too old to swap itself has its program started again, and the
// question says so.
func (m *Model) reloadTab(at int) {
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
	m.ask("Reload tab "+n+"?", body, "reload", "keep it", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReload, Tab: tab.ID})
		return nil
	})
}

// reloadAll moves every tab, floating terminals included, onto the build
// now installed, asking first.
func (m *Model) reloadAll() {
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
	m.ask("Reload "+count+"?", upperFirst(what)+".", "reload", "cancel", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReloadAll})
		return nil
	})
}

func (m *Model) renameTab(at int) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	m.mode = modeRename
	m.renaming = m.tabs[at].ID
	m.input = NewInput(m.tabs[at].Name, m.set.Vim)
}

// ask puts a y/n question in a popup over the dimmed screen: title and body
// say what will happen, yesLabel and noLabel what the keys do.
func (m *Model) ask(title, body, yesLabel, noLabel string, yes func() tea.Cmd) {
	m.mode = modeConfirm
	m.confirm = &confirmation{title: title, body: body, yesLabel: yesLabel, noLabel: noLabel, yes: yes, shown: m.now()}
	m.startEaseIn()
}

// upperFirst is s with its first letter a capital.
func upperFirst(s string) string {
	_, n := utf8.DecodeRuneInString(s)
	return strings.ToUpper(s[:n]) + s[n:]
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
		m.mode, m.confirm = modeTab, nil
		return c.yes()
	case "n", "esc":
		m.mode, m.confirm = modeTab, nil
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

// noBoardHere is the same for the board key.
const noBoardHere = "The top level has no board"

// goToForum asks the server to move the window to its project's forum
// tab, opening it when it isn't open.
func (m *Model) goToForum() { m.goToForumOf(m.project) }

// goToForumOf is goToForum for project, the window's or another.
func (m *Model) goToForumOf(project string) {
	if project == "" {
		m.notice = noForumHere
		return
	}
	m.openForum(project)
}

// openForum asks the server to move the window to project's forum tab. An
// open float closes when the server's answer comes.
func (m *Model) openForum(project string) {
	m.askTab(protocol.TypeForum, project)
}

// askTab asks the server to move the window to project's forum, board or notes tab,
// which kind says, and notes that A is on the way there.
func (m *Model) askTab(kind, project string) {
	m.leaveSearch()
	m.askSeq++
	m.forumAsked, m.forumAt = kind+"-"+strconv.Itoa(m.askSeq), m.now()
	m.forumKind, m.forumOf, m.forumTaken = kind, project, false
	m.tabAsked(m.forumAsked)
	m.send(protocol.Message{Type: kind, ID: m.forumAsked, Project: project})
}

// goToBoard goes to the window's project's board, as goToForum goes to its
// forum: the server opens the board tab when there isn't one.
func (m *Model) goToBoard() {
	if m.project == "" {
		m.notice = noBoardHere
		return
	}
	m.askTab(protocol.TypeBoard, m.project)
}

// goToNotes goes to the window's project's notes, or the top level's: the
// server opens their tab when there isn't one. They're gone to to be typed
// in, so what's typed from now is for them, wherever the keys were: an open
// float closes and a column gives them up.
func (m *Model) goToNotes() {
	m.closeFloats()
	m.askTab(protocol.TypeNotes, m.project)
	if !m.typing() {
		m.Focus(BlockTerminal)
	}
}

// goToTab goes to tab id as a click on it does, from anywhere (the server
// moves the window into the tab's project).
func (m *Model) goToTab(id string) {
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	m.focusAsInput(id)
}

// landProject goes into project id, onto the first of its tabs in
// their order; a project with no tabs has the server switch the window to it.
func (m *Model) landProject(id string) {
	if tabs, _ := barorder.Tabs(m.allTabs, id); len(tabs) > 0 {
		m.goToTab(tabs[0].ID)
		return
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	m.askProject(id)
}

// walk goes delta (1 or -1) rows round the list the window is in
// (barorder.Rows, column 2's), wrapping at the ends: a project's sessions
// (not its forum or main agent), or at the top level the loose tabs (not
// the harness or the projects, which column 1 numbers). It goes on from
// the focused tab. From no row of the list next goes to the first and
// previous to the last. A project with no tabs has nothing to go round.
func (m *Model) walk(delta int) tea.Cmd {
	rows := barorder.Rows(m.allTabs, m.projects, m.project)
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
	m.goToTab(rows[at].Tab)
	return nil
}
