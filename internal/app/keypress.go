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
	"github.com/AaronMachin/inout/internal/unseen"
)

// escAfter is how soon after esc has closed Settings another is one too many.
const escAfter = 500 * time.Millisecond

// escTooMany reports whether k is an esc pressed once too often on the way out
// of Settings. It takes up to three to close it, and the next would stop a
// session that's working. Any other key goes on at once.
func (m *Model) escTooMany(k string) bool {
	shut := m.settingsShut
	if k != "esc" {
		m.settingsShut = time.Time{}
		return false
	}
	return !shut.IsZero() && m.now().Sub(shut) < escAfter
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.link == linkReconnecting && m.keepForAgents(msg) {
		return nil // the list is asked for again once the server is back
	}
	if m.escTooMany(k) || k == "esc" && m.escDrag() {
		return nil
	}
	if m.link != linkUp {
		if m.link == linkUnreachable {
			mid := m.now().Sub(m.lastTyped.at) < typingPause
			if m.nowTyping(k); k == "q" && !mid { // else it's a word the user is in the middle of
				return tea.Quit
			}
			return nil
		}
		m.typedOffline(msg)
		return nil
	}
	if !m.opensAnew(k) && m.typingStopped(msg) {
		return nil
	}
	if m.secondEnter(k) {
		return nil
	}
	if m.closeHeldNow(k) {
		return nil
	}
	m.notice = m.heldLine()
	m.dropStopped()
	m.barChanged = time.Time{} // a click after a key isn't a double-click's second
	m.heldEnter = m.mayBeHeld(k)
	defer func() { m.heldEnter = false }()
	unread := m.answersUnread(k)
	m.pressed.keyed = true
	if unread {
		return nil
	}
	if m.keepForAgents(msg) {
		return nil
	}
	m.typedAway() // until the key turns out to be typing
	if m.scrolledBack() && !m.keepsScroll(k) {
		// Any key returns to the live screen, and still does what it does
		// there, except copy mode's keys: copy mode starts where you are. A
		// key for the side view leaves the session beside it as it is.
		m.toLive()
	}
	if m.scrolledBack() && m.mode == modeTab && !m.inSide() && (k == "[" || k == "]") && (m.openTabFloat() != nil || m.shell.float == nil && m.searching() == nil) {
		m.jumpPrompt(k == "[")
		return nil
	}
	if m.wordGoesOn(k) {
		return nil
	}
	switch m.mode {
	case modeCopy:
		cmd := m.copyKey(msg)
		if m.mode == modeCopy {
			m.nowTyping(k) // the session ending under it stops what follows
		}
		return cmd
	case modeOffer:
		return m.offerKey(k)
	case modeTabHistory:
		m.tabHistoryKey(k)
		return nil
	case modeOpened:
		return m.openedKey(k)
	case modeAgentPicker:
		m.agentPickerKey(k)
		return nil
	case modeProjectPicker:
		m.pickerKey(k)
		return nil
	case modePluginList:
		m.pluginListKey(k, msg.Text)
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
			typed, refused := m.input.Value(), ""
			if m.carrying != nil {
				refused = m.setCarry(typed)
			} else if m.budgeting != "" {
				refused = m.setBudget(m.budgeting, typed)
			} else if name := unseen.TypedLine(typed); name != "" {
				m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.renaming, Name: name})
			}
			if refused != "" {
				m.refused = refusal{typed, refused}
				return nil
			}
			m.mode, m.input, m.budgeting, m.carrying = modeTab, nil, "", nil
		case Cancelled:
			m.mode, m.input, m.budgeting, m.carrying = modeTab, nil, "", nil
		}
		return nil
	case modeSplitSide:
		m.splitSideKey(k)
		return nil
	case modeCard:
		return m.cardKey(k)
	case modeArrange:
		m.arrangeKey(k)
		return nil
	case modeGrab:
		cmd := m.grabKey(k)
		if m.mode == modeGrab {
			m.nowTyping(k) // as in copy mode
		}
		return cmd
	case modeCopyMenu:
		return m.copyMenuKey(k)
	case modePrefix:
		m.mode, m.popupShown = modeTab, false
		a, ok := m.keymap.AfterPrefix(k)
		if d, direct := m.keymap.Direct(k); a == keys.SendToTab && direct && k != m.keymap.Prefix() && d.InSplitOnly() && !m.inSplit() {
			ok = false // it's the program's without the prefix
		}
		if !ok {
			if k != "esc" { // esc is how you let go of the prefix
				m.notice = shortKey(m.keymap.Prefix()) + " " + shortKey(k) + " does nothing. " + m.keyOr(keys.Help) + " shows every key"
			}
			return nil
		}
		if m.stripKeyLeaves(a) {
			return nil
		}
		if a == keys.SendToTab {
			if m.dockKeys() {
				m.sendKeyTo(m.dock.tab, msg) // the strip has the keys
				return nil
			}
			if f := m.shell.float; f != nil && m.openTabFloat() == nil {
				_, cmd := f.Key(m, msg) // a float's own: never the terminal under it
				return cmd
			}
			if !m.keepForTab(msg) && !m.sideKeeps() {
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
	if m.dockKeys() {
		if a, ok := m.direct(k); k == "ctrl+shift+k" || (ok && a == keys.FocusUp) {
			m.dockLeave()
		} else if ok && m.stripKeyLeaves(a) {
			return nil
		} else if k == m.keymap.Prefix() {
			return m.startPrefix()
		} else if ok && a == keys.GoToNeedsYou {
			m.dockLeave()
			return m.do(a)
		} else if ok && !m.keymap.IsPlugin(a) && a != keys.FocusDown && a != keys.CopyMode && a != keys.CloseTab {
			// InOut's own keys work here as they do in a session. What moves
			// away leaves the strip, and a float closes back to it. Nothing is
			// below it, copying is for the chat, and a key set to close the
			// tab may be one that edits the answer.
			if a == keys.NextTab || a == keys.PrevTab {
				m.dockLeave() // with one session they land on it again
			}
			return m.do(a)
		} else if ok && m.keymap.IsPlugin(a) && m.pluginKeyHolds(m.contextTab(), string(a), k) {
			// The strip keeps the keys, so what this opens closes back
			// to it.
			return m.do(a)
		} else {
			m.sendKeyTo(m.dock.tab, msg)
			m.nowTyping(k) // an answer being typed there is typing too
		}
		return nil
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
	if a, ok := m.direct(k); ok {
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
	m.mode, m.pastPrefix = modePrefix, m.past == pastOn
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
// copy-mode key and one that goes to the side view, the same two after the
// prefix, the prefix itself, and any key while the palette or help is open
// over the tab or the side view has the keys.
func (m *Model) keepsScroll(k string) bool {
	if m.paletteUp() || m.helpUp() || m.inSide() {
		return true
	}
	switch m.mode {
	case modeTab:
		// [ and ] jump between A's prompts (see jumpPrompt), in a tab that has any.
		a, ok := m.keymap.Direct(k)
		jumps := (k == "[" || k == "]") && len(m.promptsOf(m.termID())) > 0
		return k == m.keymap.Prefix() || jumps || ok && (a == keys.CopyMode || m.toSide(a))
	case modePrefix:
		a, ok := m.keymap.AfterPrefix(k)
		return ok && (a == keys.CopyMode || a == keys.Grab || a == keys.CopyMenu || m.toSide(a))
	case modeGrab, modeCopyMenu:
		return true // they're on the rows the user is reading
	}
	return false
}

// sendKey sends a key to the focused terminal's program.
func (m *Model) sendKey(msg tea.KeyPressMsg) {
	if m.keysNowhere() {
		return // nothing open: never another project's session
	}
	m.sendKeyTo("", msg)
}

// sendKeyTo sends a key to tab id, "" for the focused terminal.
func (m *Model) sendKeyTo(id string, msg tea.KeyPressMsg) {
	if m.isPluginProgram(cmp.Or(id, m.termID())) {
		m.asksForJump()
	}
	pk := protocol.KeyFrom(uv.Key(msg))
	pk = m.alongTheLine(cmp.Or(id, m.termID()), msg.String(), pk)
	m.toProgram(id, protocol.Message{Type: protocol.TypeKey, Key: &pk})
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

// closePageFirst is said when a key is about the session that a page covers.
const closePageFirst = "Close this page first"

// underPage reports whether a page covers the open session, so that the user
// can't see which one a key would be about, and says so. Claude's record and the
// floats about one session say which it is.
func (m *Model) underPage() bool {
	switch m.shell.float.(type) {
	case *tourFloat, *looseFloat, *recordFloat:
		return false
	}
	if !isPage(m.bottomFloat()) {
		return false
	}
	m.notice = closePageFirst
	return true
}

// do runs an action on the focused tab.
func (m *Model) do(a keys.Action) tea.Cmd {
	if a == keys.Rewind {
		notice := m.notice
		defer func() { m.rewindStarted(notice) }()
	}
	if f := m.openScope(); f != nil && f.does(m, a) {
		return nil
	}
	if a.TabNumber() > 0 {
		m.dropFloats()
	}
	if was, asked := m.focused, m.forumAsked; m.searching() != nil && (movesWindow(a) || a == keys.GoToNeedsYou) {
		defer func() {
			if m.focused != was || m.forumAsked != "" && m.forumAsked != asked {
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
		case (a == keys.CopyMode || a == keys.Grab || a == keys.CopyMenu || a == keys.Rewind) && m.openTabFloat() != nil, a == keys.MoveTab && picker:
		case a == keys.ClearAgentNotes && m.isRecordUp():
		default:
			if isPage(m.bottomFloat()) {
				m.notice = closePageFirst
			}
			return nil
		}
	}
	if m.splitKey(a) {
		return nil
	}
	at := m.focusedIndex()
	if n := a.TabNumber(); n > 0 {
		// The window numbers as column 2 does: sessions only (barorder.Rows).
		if rows := barorder.Rows(m.allTabs, m.projects, m.viewed()); n <= len(rows) {
			m.goToTab(rows[n-1].Tab)
			m.Focus(BlockTerminal) // from a list too: what's typed next is for the session
			m.dockLeave()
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
		return m.fixedKey("notes")
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab:
		kind := "shell"
		if a == keys.NewClaudeTab {
			kind = "claude"
		}
		m.askNewTab(protocol.Message{Kind: kind})
	case keys.NewAgentTab:
		m.openAgentPicker()
	case keys.NextTab:
		return m.walk(1)
	case keys.PrevTab:
		return m.walk(-1)
	case keys.Overview:
		return m.togglePage(lrOverview)
	case keys.CatchUp:
		return m.togglePage(lrCatchUp)
	case keys.Away:
		return m.openAway()
	case keys.WhoWaits:
		return m.toggleWhoWaits()
	case keys.PrevSession:
		return m.previousSession()
	case keys.NextPlace:
		return m.walkPlaces(1)
	case keys.PrevPlace:
		return m.walkPlaces(-1)
	case keys.MoveTabEarlier, keys.MoveTabLater:
		m.moveAmongSiblings(at, a == keys.MoveTabLater)
	case keys.NewProject:
		return m.newProject()
	case keys.ProjectPicker:
		m.openProjectPicker()
	case keys.LastProject:
		return m.lastProject()
	case keys.MoveTab:
		return m.moveSession()
	case keys.CloseTab:
		m.closeTab(at)
	case keys.RenameTab:
		m.renameTab(at)
	case keys.SessionSummary:
		m.shell.session.open = !m.shell.session.open
	case keys.ClearAgentNotes:
		return m.clearAgentNotes(m.aboutTab())
	case keys.EndWait:
		return m.endWaits(m.aboutTab(), "")
	case keys.ReloadTab:
		m.reloadTab(at)
	case keys.ReloadAllTabs:
		m.reloadAll()
	case keys.StuckCard:
		m.useCard()
	case keys.StopPrograms:
		m.askStopPrograms()
	case keys.CarryOn:
		m.send(protocol.Message{Type: protocol.TypeCarryOn})
	case keys.FinishUp:
		return m.finishUp()
	case keys.SaveCommand:
		return m.saveCommandForm("")
	case keys.StartGoes:
		return m.startGoes()
	case keys.CompareGoes:
		return m.compareGoes()
	case keys.CarryOnAt:
		m.askCarry()
	case keys.UsageBudget:
		m.askBudget()
	case keys.Tour:
		if m.underPage() {
			return nil
		}
		return m.toggleTour(m.aboutTab())
	case keys.LooseEnds:
		if m.underPage() {
			return nil
		}
		return m.toggleLoose(m.aboutTab())
	case keys.ClosingQuestions:
		if m.underPage() {
			return nil
		}
		m.askClosing(m.aboutTab())
	case keys.FocusLeft:
		// A focus move from a float puts every float away first (and does
		// not go back to the earlier block), so the move isn't made
		// underneath it and lost when it closes.
		m.dropFloats()
		return m.moveFocus(dirLeft)
	case keys.FocusDown:
		if m.dockKeys() {
			return nil // nothing is below the strip, which is under every pane
		}
		if m.paneTowards(dirDown) == "" && m.dockEnter() {
			return nil
		}
		m.dropFloats()
		return m.moveFocus(dirDown)
	case keys.FocusUp:
		if m.dockLeave() {
			return nil
		}
		m.dropFloats()
		return m.moveFocus(dirUp)
	case keys.FocusRight:
		m.dropFloats()
		return m.moveFocus(dirRight)
	case keys.FocusList:
		m.dropFloats()
		m.focusList()
	case keys.SplitPane:
		return m.openSplitPicker()
	case keys.ArrangePanes:
		m.startArranging()
	case keys.SideView:
		if m.inSide() {
			m.Focus(BlockTerminal)
		} else {
			m.goToSide()
		}
	case keys.Detach:
		m.shell.list.quit(m)
		return tea.Quit
	case keys.QuitAll:
		m.ask("Close every tab and stop InOut?", "Every tab's program stops, and InOut's server with them.",
			"stop everything", "keep it", func() tea.Cmd {
				m.send(protocol.Message{Type: protocol.TypeShutdown})
				m.shell.list.quit(m)
				return tea.Quit
			})
	case keys.CopyMode:
		m.startCopy()
	case keys.Rewind:
		m.startRewind()
	case keys.Grab:
		m.startGrab()
	case keys.CopyMenu:
		m.openCopyMenu()
	case keys.Palette:
		return m.openPalette(false)
	case keys.Zoom:
		m.stopSlide()
		had := m.shellLayout().Mode
		m.zoomed = !m.zoomed
		if m.zoomed && !m.zoomSaid && m.shellLayout().Mode != had {
			m.zoomSaid = true // once a window: after that they know
			m.notice = m.columnsHidden()
		} else if m.notice == m.columnsHidden() {
			m.notice = ""
		}
		m.refocus()   // zoomed, the columns go
		m.takeSides() // as for a resize
		m.syncShow()
	case keys.GlobalFloat:
		return m.ToggleScope(GlobalFloat, "")
	case keys.Float:
		return m.ToggleScope(ProjectFloat, "")
	case keys.Harness:
		return m.fixedKey("harness")
	case keys.TopHarness:
		return m.ToggleScope(GlobalFloat, "harness")
	case keys.Forum:
		return m.fixedKey("forum")
	case keys.Board:
		return m.fixedKey("board")
	case keys.Timeline, keys.Changes:
		return m.openActivity(a)
	case keys.ImprovePrompt:
		return m.openImprove()
	case keys.Help:
		return m.openHelp()
	case keys.Search:
		return m.openSearch()
	case keys.GoToNeedsYou:
		return m.goToNeedsYou()
	case keys.FocusProject:
		m.focusProject()
	case keys.LeaveFocus:
		m.leaveFocus()
	case keys.StopMoments:
		m.stopMoments()
	case keys.GroupByStage:
		m.groupByStage()
	case keys.Decides:
		return m.openDecidesHere()
	case keys.SessionDecisions:
		m.dropFloats()
		if m.dockOpens() {
			m.Focus(BlockTerminal)
		}
		if !m.dockEnter() && !m.dock.in {
			m.notice = "No decisions for this session"
		}
		return nil
	case keys.ToggleMotion:
		return m.toggleMotion()
	case keys.ToggleTheme:
		return m.toggleTheme()
	case keys.ChangeLayout:
		return m.changeLayout()
	case keys.Return:
		return m.goBackHere()
	case keys.Notifications:
		return m.ToggleScope(GlobalFloat, notesTab)
	case keys.TabHistory:
		m.openTabHistory()
	case keys.Settings:
		return m.openSettings()
	case keys.ProjectSettings:
		return m.openProjectSettings(m.pageProject())
	case keys.Themes:
		return m.openThemes()
	case keys.ReopenTab:
		m.askReopen("")
	case keys.Pins:
		m.openPins()
	case keys.PinCopied:
		m.pinCopied()
	case keys.ReloadSettings:
		m.filesTaken = false // take them even when they're the same
		m.later(fileWork{then: func(m *Model, _ error) tea.Cmd {
			if m.settingsFile != "" && m.files.settings.Err() == nil {
				m.settingSaved(nil)
			}
			return nil
		}})
	case keys.SaveSetup:
		return m.openPlaceOn(settingRow{key: saveSetupKey}.id(), true)
	case keys.LoadSetup:
		return m.openPlaceOn(settingRow{key: loadSetupKey}.id(), true)
	case keys.UndoSetup:
		return m.openPlaceOn(settingRow{key: undoSetupKey}.id(), true)
	}
	return nil
}

// hasClaude reports whether a Claude is in tab: a Claude tab, or a shell tab
// one is running in (State is set while it runs and cleared when it ends).
func hasClaude(tab protocol.TabInfo) bool {
	return tab.Kind == "claude" || tab.State != "" && tab.OtherAgent == ""
}

// otherAgent reports whether the agent in tab isn't Claude: one InOut started,
// or one typed in a shell that has said what it's doing.
func otherAgent(tab protocol.TabInfo) bool {
	return startedAgent(tab) || tab.OtherAgent != "" && !hasClaude(tab)
}

// startedAgent reports whether InOut started an agent other than Claude in tab.
// Only those can carry on a conversation when the tab is opened again.
func startedAgent(tab protocol.TabInfo) bool { return tab.Kind == "agent" }

// agentCarriesOn is what closing such a tab leaves.
const agentCarriesOn = "Reopening the tab carries on the conversation if InOut can."

// unread is why what's read from Claude's conversations isn't there for tab,
// which has another agent.
func unread(tab protocol.TabInfo) string {
	name := cleanWhole(cmp.Or(tab.Agent, tab.OtherAgent))
	if name == "" {
		name = "this agent"
	}
	return "InOut can't read " + name + "'s conversations"
}

// closeTab closes tab at, asking first when something runs in it. A fixed
// tab stays (staysPut).
func (m *Model) closeTab(at int) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab := m.tabs[at]
	if m.staysPut(tab.ID) {
		if key := m.keymap.PrefixKeyFor(keys.ReloadTab); isView(tab) && key != "" {
			it := "it"
			if tab.Kind == "notes" {
				it = "them"
			}
			m.notice += ". " + shortPrefixKey(key) + " starts " + it + " again"
		}
		return
	}
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab.ID})
		return nil
	}
	if !tab.Running || closesSoon(tab) {
		close()
		return
	}
	m.askClose(tab, close)
}

// isView reports whether tab is a view of InOut's own that a reload starts again.
func isView(tab protocol.TabInfo) bool {
	return tab.Kind == "forum" || tab.Kind == "board" || tab.Kind == "notes"
}

// askClose asks whether to close tab, which has something running in it.
func (m *Model) askClose(tab protocol.TabInfo, close func() tea.Cmd) {
	body := "Its program stops. This can't be undone."
	if hasClaude(tab) {
		body = "Its program stops. The Claude session can be resumed later."
	} else if startedAgent(tab) {
		body = "Its program stops. " + agentCarriesOn
	} else if s, ok := m.serverIn(tab); ok {
		name := cleanLine(s.Name)
		body = "The project's dev server " + name + " stops, for every session using it. \"inout dev start " + name + "\" starts it again."
		if s.PerWorktree {
			body = strings.TrimSuffix(body, ".") + ", from its own worktree."
		}
	}
	says := append(closeWaits(tab, m.waitedFor(tab)), body)
	if asksUser(tab) {
		says = slices.Insert(says, 0, "It has "+unanswered+".")
	}
	body = strings.Join(says, " ")
	m.ask("Close "+cleanLine(tab.Name)+"?", body, "close", "keep it", close)
	m.askAbout(tab.ID)
}

// reloadTab moves tab at onto the build now installed, asking first. A
// holder too old to swap itself has its program started again, and the
// question says so.
func (m *Model) reloadTab(at int) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab := m.tabs[at]
	m.askReload(tab, "Update tab "+strconv.Itoa(m.tabNumber(tab.ID))+" to the newest InOut?", false)
}

// askReload is reloadTab for tab, with title as its question. plugins is
// whether it's a plugin's permanent tab.
func (m *Model) askReload(tab protocol.TabInfo, title string, plugins bool) {
	body := "It moves onto the newer InOut build and keeps running."
	if tab.OldHolder {
		body = "Its program is from an older InOut and has to restart."
	}
	switch {
	case isView(tab):
		body = "It starts again on the InOut now installed, unless something is half written in it."
	case plugins:
		body = "Its program starts again, as it's now installed. Anything typed there that it hasn't kept is lost."
	}
	if hasClaude(tab) {
		body += " Claude resumes the same session."
	} else if startedAgent(tab) && tab.OldHolder {
		body += " It carries on the conversation if InOut can, else the tab is a shell."
	}
	m.ask(title, body, "update it", "not now", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReload, Tab: tab.ID})
		return nil
	})
	m.askAbout(tab.ID)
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
	if slices.ContainsFunc(m.allTabs, isView) {
		what += ". Forum, board and notes tabs start again, unless something is half written"
	}
	// Floats are counted apart: the bar doesn't show them.
	count := plural(len(m.allTabs), "tab")
	if n := len(m.floats); n > 0 {
		count += " and " + plural(n, "floating terminal")
	}
	m.ask("Update "+count+" to the newest InOut?", upperFirst(what)+".", "update them", "not now", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeReloadAll})
		return nil
	})
}

// olderTabs is how many of the tabs reloadAll moves are on an older build.
func (m *Model) olderTabs() int {
	n := 0
	for _, t := range append(slices.Clone(m.allTabs), m.floats...) {
		if t.Stale {
			n++
		}
	}
	return n
}

func (m *Model) renameTab(at int) {
	if at < 0 || at >= len(m.tabs) || m.staysPut(m.tabs[at].ID) {
		return
	}
	m.mode = modeRename
	m.renaming, m.budgeting, m.carrying, m.refused = m.tabs[at].ID, "", nil, refusal{}
	m.input = NewInput(m.tabs[at].Name, m.set.Vim)
}

// ask puts a y/n question in a popup over the dimmed screen: title and body
// say what will happen, yesLabel and noLabel what the keys do.
func (m *Model) ask(title, body, yesLabel, noLabel string, yes func() tea.Cmd) {
	m.mode = modeConfirm
	m.confirm = &confirmation{title: title, body: body, yesLabel: yesLabel, noLabel: noLabel, yes: yes, shown: m.now()}
	m.startEaseIn()
}

// askAbout is that the question just asked is about tab id, so g goes there,
// unless it's on screen already.
func (m *Model) askAbout(id string) {
	if _, open := m.tabInfo(id); open && id != m.here() {
		m.confirm.goes = id
	}
}

// upperFirst is s with its first letter a capital.
func upperFirst(s string) string {
	_, n := utf8.DecodeRuneInString(s)
	return strings.ToUpper(s[:n]) + s[n:]
}

// confirmKey is a key while a y/n question shows: dead for offerArm so a key
// already being typed can't answer it, then y says yes, n and Esc say no, g goes to
// the session it's about and anything else does nothing.
func (m *Model) confirmKey(k string) tea.Cmd {
	if m.confirm.asked != "" {
		return m.askKey(k)
	}
	if m.now().Sub(m.confirm.shown) < offerArm {
		return nil
	}
	switch k {
	case "y":
		c := m.confirm
		if c.yes == nil {
			return nil
		}
		m.mode, m.confirm = modeTab, nil
		return c.yes()
	case "g":
		if c := m.confirm; c.goes != "" {
			m.mode, m.confirm = modeTab, nil
			return m.goToWaitingTab(c.goes)
		}
	case "m":
		if c := m.confirm; c.main != nil {
			m.mode, m.confirm = modeTab, nil
			return c.main()
		}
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

// askTab asks the server to have project's forum, board or notes tab, or the
// main harness, ready to go to, as kind says, and remembers that A is on the
// way there. An older server moves the window to the first three itself, and
// answers nothing: that counts as the tab being here (see TypeScreen in
// fromServer). The id isn't one a float has (harnessSeq).
func (m *Model) askTab(kind, project string) {
	m.askSeq++
	m.forumAsked, m.forumAt = kind+"-tab-"+strconv.Itoa(m.askSeq), m.now()
	m.forumKind, m.forumOf, m.forumTaken = kind, project, false
	m.shell.places.from = ""
	m.tabAsked(m.forumAsked)
	m.send(protocol.Message{Type: kind, ID: m.forumAsked, Project: project, Stay: kind != protocol.TypeHarness})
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
