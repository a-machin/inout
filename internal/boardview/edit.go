package boardview

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// This file is the editor: a card's title and notes on a page of the board's
// tab, for a new card and for one that's there. Esc never loses what was
// typed: it saves an edit, and keeps a new card as a draft (see drafts.go).

const (
	titleRows   = 4   // the most rows the title takes
	editorWide  = 100 // the most cells a row of text takes, as in the reader
	editorPad   = 1
	countFrom   = board.MaxNotes * 3 / 4 // how many characters of notes before the count shows
	theirsBelow = "--- changed by someone else while you were editing. Keep what you want of it: ---"
)

// editor is what is being typed.
type editor struct {
	ref          string // the card, "" for a new one
	began        int64  // when a new one was begun, which tells it from others
	project      string // whose it is, and for a new one the column too
	col          int
	was          board.Text // the card as the edit began, or as A was last told it is
	shown        board.Text // was as the boxes have it: a tab in one is spaces
	title, notes *textbox.Box
	inNotes      bool
	saving       bool // there's a draftMsg to come

	titleY, notesY, notesEnd int // where View last drew them
}

func (e *editor) text() board.Text {
	return board.Text{Title: strings.TrimSpace(e.title.Value()), Notes: strings.TrimSpace(e.notes.Value())}
}

// changed reports whether there's something in it that isn't on the card.
func (e *editor) changed() bool { return e.text() != e.shown }

// from has the edit be one to was.
func (e *editor) from(was board.Text) { e.was, e.shown = was, asBoxed(was) }

// asBoxed is t as the editor's boxes give it back when nothing is typed.
func asBoxed(t board.Text) board.Text {
	notes := textbox.New(textbox.Opts{MaxLines: 1})
	notes.SetValue(t.Notes)
	return board.Text{Title: strings.Join(strings.Fields(t.Title), " "), Notes: strings.TrimSpace(notes.Value())}
}

func (e *editor) draft() Draft {
	_, id := board.SplitRef(e.ref)
	return Draft{Project: e.project, ID: id, Title: e.title.Value(), Notes: e.notes.Value(), Was: e.was, Began: e.began}
}

// box is the one the cursor is in.
func (e *editor) box() *textbox.Box {
	if e.inNotes {
		return e.notes
	}
	return e.title
}

// goTo puts the cursor in the notes, or in the title.
func (e *editor) goTo(notes bool) {
	e.inNotes = notes
	e.title.Blur()
	e.notes.Blur()
	e.box().Focus()
}

// typing reports whether what A types goes in a box.
func (m *Model) typing() bool { return m.box != nil || m.edit != nil }

// begin opens the editor on text.
func (m *Model) begin(e *editor, text board.Text) {
	e.title = textbox.New(textbox.Opts{MaxLines: titleRows})
	e.notes = textbox.New(textbox.Opts{MaxLines: 1})
	e.title.SetValue(strings.Join(strings.Fields(text.Title), " "))
	e.notes.SetValue(text.Notes)
	e.goTo(false)
	m.edit = e
}

// addCard opens the editor for a new card where the cursor is, with the first
// one left as a draft if there is one.
func (m *Model) addCard() {
	l := m.laneAt()
	if l == nil || l.Err != "" { // there's nothing to say whose the card would be
		if m.dropped = m.now(); m.failed == "" { // what's typed next is for the card
			m.status = "A card can't be added until the board has been read."
		}
		return
	}
	e := &editor{col: m.col, project: l.Project, began: m.beginning()}
	d, ok := m.newDraft()
	if ok {
		e.began = d.Began
	}
	m.begin(e, board.Text{Title: d.Title, Notes: d.Notes})
	if ok && d.Project != e.project { // it is this project's from now on
		m.keepDraft()
		m.Drafts.Drop(d)
	}
}

// editCard opens the editor for c, with what was left typed for it.
func (m *Model) editCard(c entry) {
	was := board.Text{Title: c.Title, Notes: c.Notes}
	project, _ := board.SplitRef(c.ref)
	e, text := &editor{ref: c.ref, project: project}, was
	e.from(was)
	if d, ok := m.kept[c.ref]; ok {
		e.from(d.Was)
		text = board.Text{Title: d.Title, Notes: d.Notes}
	}
	m.begin(e, text)
}

// closeEditor takes the editor down. What was in it has been seen to.
func (m *Model) closeEditor() { m.edit, m.discard = nil, false }

// editKey does what a key does in the editor.
func (m *Model) editKey(msg tea.KeyPressMsg) tea.Cmd {
	e := m.edit
	switch k := msg.String(); k {
	case "esc":
		if e.ref == "" {
			m.keepDraft()
			m.closeEditor()
			return nil
		}
		return m.save()
	case "ctrl+s", "ctrl+enter":
		return m.save()
	case "tab", "shift+tab":
		e.goTo(!e.inNotes)
		return nil
	case "enter", "shift+enter", "alt+enter", "ctrl+j":
		switch {
		case e.inNotes:
			msg = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl} // a new line, as the box has it
		case k == "enter":
			return m.save()
		default:
			e.goTo(true)
			return nil
		}
	case "down":
		if !e.inNotes && e.title.AtBottom() {
			e.notes.ToStart()
			e.goTo(true)
			return nil
		}
	case "up":
		if e.inNotes && e.notes.AtTop() {
			e.goTo(false)
			return nil
		}
	}
	e.box().Update(msg)
	return m.typedSome()
}

// editPaste puts what was pasted at the cursor. In the title only the first
// line of it goes there, and the rest starts the notes.
func (m *Model) editPaste(msg tea.PasteMsg) tea.Cmd {
	e := m.edit
	text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(msg.Content)
	if first, rest, more := strings.Cut(strings.TrimLeft(text, "\n"), "\n"); !e.inNotes {
		e.title.Update(tea.PasteMsg{Content: first})
		if rest = strings.Trim(rest, "\n"); more && rest != "" {
			if after := e.notes.Value(); after != "" {
				rest += "\n" + after
			}
			e.notes.SetValue(rest)
			e.goTo(true)
		}
		return m.typedSome()
	}
	e.notes.Update(tea.PasteMsg{Content: text})
	return m.typedSome()
}

// save puts what was typed on the card, or on the board for a new one. What
// can't be saved stays in the editor, with why.
func (m *Model) save() tea.Cmd {
	e := m.edit
	text := e.text()
	text.Title = strings.Join(strings.Fields(text.Title), " ")
	if e.ref != "" && !e.changed() {
		m.dropDraft(e.draft())
		m.closeEditor()
		return nil
	}
	// The board would cut what's over, so it's refused while A still has it.
	switch {
	case text.Title == "":
		m.status = "A card needs a title."
		e.goTo(false)
		return nil
	case utf8.RuneCountInString(text.Title) > board.MaxTitle:
		m.status = "Not saved: a title holds " + strconv.Itoa(board.MaxTitle) + " characters."
		return nil
	case utf8.RuneCountInString(text.Notes) > board.MaxNotes:
		m.status = fmt.Sprintf("Not saved: notes hold %d characters, and these are %d.", board.MaxNotes, utf8.RuneCountInString(text.Notes))
		return nil
	}
	if e.ref == "" {
		// An add that wasn't answered may have gone through.
		if ref, ok := m.added(e.draft()); ok {
			m.status, m.focus = "It's on the board already, as "+m.say(ref)+".", ref
			m.dropDraft(e.draft())
			m.closeEditor()
			return nil
		}
		return m.add(e, text)
	}
	now, there := m.card(e.ref)
	if !there {
		m.status = m.say(e.ref) + " was deleted while you were editing. Saving again adds this as a new card."
		old := e.draft()
		e.ref, e.began, e.col = "", m.beginning(), m.col
		e.from(board.Text{})
		m.keepDraft()
		m.dropDraft(old)
		return nil
	}
	// Only what A changed is sent, so what others changed meanwhile stays.
	var t, n *string
	if text.Title != e.shown.Title && text.Title != now.Title {
		if t = &text.Title; now.Title != e.was.Title {
			m.status = "Its title is now “" + clean(now.Title) + "”. Saving again puts yours in its place."
			e.from(board.Text{Title: now.Title, Notes: e.was.Notes})
			m.keepDraft()
			return nil
		}
	}
	if text.Notes != e.shown.Notes && text.Notes != strings.TrimSpace(now.Notes) {
		if now.Notes != e.was.Notes {
			theirs := asBoxed(board.Text{Notes: now.Notes}).Notes
			both, ok := bothNotes(e.shown.Notes, text.Notes, theirs)
			e.from(board.Text{Title: e.was.Title, Notes: now.Notes})
			if !ok || utf8.RuneCountInString(both) > board.MaxNotes {
				e.notes.SetValue(text.Notes + "\n\n" + theirsBelow + "\n" + theirs)
				e.goTo(true)
				m.status = "These notes changed while you were editing. The other version is under yours: keep what you want, then save."
				m.keepDraft()
				return nil
			}
			text.Notes = both
			e.notes.SetValue(both) // so a save that fails has them both still
		}
		n = &text.Notes
	}
	if t == nil && n == nil { // someone else made the same change
		m.dropDraft(e.draft())
		m.closeEditor()
		return nil
	}
	m.keepDraft() // it's there until the card has it
	ref, was := e.ref, board.Text{Title: now.Title, Notes: now.Notes}
	return m.call("", func() (string, error) {
		_, err := m.srv.Edit(ref, was, t, n)
		if err != nil && strings.Contains(err.Error(), board.ErrChanged.Error()) {
			err = errors.New("The card changed as you saved. Save again to go on.")
		}
		return ref, err
	})
}

// add puts the new card on the board.
func (m *Model) add(e *editor, text board.Text) tea.Cmd {
	m.keepDraft()
	col, project, filter, multi := board.Columns[e.col], e.project, m.filter, m.multi()
	m.busy = true
	return func() tea.Msg {
		c, err := m.srv.Add(project, text.Title, text.Notes, col)
		if errors.Is(err, errNoAnswer) {
			err = errors.New("InOut didn't answer in time, so it may be on the board. Saving again adds it only if it isn't.")
		}
		status, ref, name := "", refOf(project, c.ID), c.ID
		if multi {
			name = ref
		}
		if !board.Matches(c, filter) {
			status = "Added " + name + ", hidden by the search."
		}
		return doneMsg{err: err, status: status, id: ref}
	}
}

// bothNotes is mine and theirs, two changes to was, as one, when one of them
// only added lines at the end: an agent saying how it went, most often. ok is
// false when they can't be told to fit together.
func bothNotes(was, mine, theirs string) (both string, ok bool) {
	was, mine, theirs = strings.TrimSpace(was), strings.TrimSpace(mine), strings.TrimSpace(theirs)
	added := func(to string) (string, bool) {
		if was == "" {
			return "\n" + to, true
		}
		rest, ok := strings.CutPrefix(to, was)
		return rest, ok && strings.HasPrefix(rest, "\n")
	}
	if rest, ok := added(theirs); ok {
		return strings.TrimSpace(mine + rest), true
	}
	if rest, ok := added(mine); ok {
		return strings.TrimSpace(theirs + rest), true
	}
	return "", false
}

// discardKey answers whether to throw away what was typed.
func (m *Model) discardKey(k string) {
	m.discard = false
	if k == "y" {
		m.dropDraft(m.edit.draft())
		m.closeEditor()
	}
}

// editRows is the editor in w cells by h rows: which card, the title, the
// notes, and a line at the bottom as the reader has.
func (m *Model) editRows(w, h int) []string {
	e := m.edit
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	text := lipgloss.NewStyle().Foreground(m.colour("text"))
	border := lipgloss.NewStyle().Foreground(m.colour("border"))
	pad := strings.Repeat(" ", editorPad)
	inner := max(min(w-2*editorPad, editorWide), 1)

	what := "new " + board.Columns[e.col] + " card"
	if e.ref != "" {
		what = "editing " + clean(m.say(e.ref))
	}
	if l := m.laneOf(e.project); m.multi() && l != nil {
		what += " in " + laneName(l)
	}
	rows := []string{pad + muted.Render(ansi.Truncate(what, inner, "…"))}
	put := func(b *textbox.Box, hint string) {
		if b.Value() == "" && b != e.box() {
			rows = append(rows, pad+muted.Render(ansi.Truncate(hint, inner, "")))
			return
		}
		for _, l := range strings.Split(b.View(inner), "\n") {
			rows = append(rows, pad+text.Render(l))
		}
	}
	e.title.SetMaxLines(max(min(titleRows, h-5), 1))
	e.titleY = len(rows)
	put(e.title, "title")
	rows = append(rows, border.Render(strings.Repeat("─", max(w, 0))))
	e.notesY = len(rows)
	e.notes.SetMaxLines(max(h-len(rows)-1, 1))
	put(e.notes, "notes")
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	e.notesEnd = len(rows)
	label := ""
	if n := utf8.RuneCountInString(strings.TrimSpace(e.notes.Value())); n >= countFrom {
		label = ansi.Truncate(fmt.Sprintf(" %d of %d characters ", n, board.MaxNotes), max(w-2, 0), "")
	}
	rows = append(rows, border.Render(strings.Repeat("─", max(min(2, w), 0)))+muted.Render(label)+
		border.Render(strings.Repeat("─", max(w-2-ansi.StringWidth(label), 0))))
	return slices.Clip(rows[:max(min(len(rows), h), 0)])
}

// editMouse puts the cursor where a click is, and the wheel moves it.
func (m *Model) editMouse(msg tea.Msg) {
	e := m.edit
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			e.notes.Scroll(-wheelstep.Lines())
		case tea.MouseWheelDown:
			e.notes.Scroll(wheelstep.Lines())
		}
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return
		}
		switch {
		case msg.Y >= e.titleY && msg.Y < e.notesY-1:
			e.goTo(false)
			e.title.ClickAt(msg.X-editorPad, msg.Y-e.titleY)
		case msg.Y >= e.notesY && msg.Y < e.notesEnd:
			e.goTo(true)
			e.notes.ClickAt(msg.X-editorPad, msg.Y-e.notesY)
		}
	}
}
