// Package textbox is the one text box every field the window draws uses:
// the forum's post line, filters, and the boxes on the decisions screen. It
// edits the way Claude's own prompt does (cmd and option keys, several
// lines, pasted images as [Image #N]) and leaves the keys that belong to
// whatever is around it, such as enter and esc, to the caller.
package textbox

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// defaultMaxLines is how tall a multi-line box grows when MaxLines is not set.
const defaultMaxLines = 5

// Opts is how a box is made.
type Opts struct {
	SingleLine  bool   // one row: no new lines, and the keys a list uses are the caller's
	Prompt      string // drawn before the first row
	Placeholder string // shown while the box is empty
	MaxLines    int    // the most rows the box grows to; 0 means 5 (1 for SingleLine)
	ImageDir    string // where pasted image files are copied; "" pastes the path as text
}

// Box is a text box and what has been typed into it. images[N-1] is the path
// of the image the text shows as [Image #N].
type Box struct {
	ta     textarea.Model
	opts   Opts
	images []string
	width  int
}

// keymap is the textarea's keys as the box wants them. Keys reach the window
// re-encoded, so each motion takes every spelling: cmd+left arrives as
// super+left from a kitty terminal and meta+left elsewhere.
func keymap(single bool) textarea.KeyMap {
	k := textarea.DefaultKeyMap()
	k.LineStart = key.NewBinding(key.WithKeys("home", "ctrl+a", "meta+left", "super+left"))
	k.LineEnd = key.NewBinding(key.WithKeys("end", "ctrl+e", "meta+right", "super+right"))
	k.DeleteBeforeCursor = key.NewBinding(key.WithKeys("ctrl+u", "meta+backspace", "super+backspace"))
	k.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	if single {
		k.InsertNewline = key.NewBinding(key.WithDisabled())
	}
	k.Paste = key.NewBinding(key.WithDisabled())
	// The box draws plain text and can't show a selection, and typing over
	// one that can't be seen would delete text, so selecting is off.
	off := key.NewBinding(key.WithDisabled())
	k.SelectCharacterForward, k.SelectCharacterBackward = off, off
	k.SelectWordForward, k.SelectWordBackward = off, off
	k.SelectLineUp, k.SelectLineDown = off, off
	k.SelectAll, k.CopySelection = off, off
	return k
}

// New is an empty, focused box.
func New(o Opts) *Box {
	if o.SingleLine {
		o.MaxLines = 1
	} else if o.MaxLines <= 0 {
		o.MaxLines = defaultMaxLines
	}
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.Placeholder = o.Placeholder
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = o.MaxLines
	// The rows of text it takes, wrapped. Anything past it is cut without a
	// word, so it's above the textarea's own limit of 10,000 lines.
	ta.MaxContentHeight = 100_000
	ta.CharLimit = 0
	ta.KeyMap = keymap(o.SingleLine)
	plain := textarea.StyleState{
		Base:             lipgloss.NewStyle(),
		Text:             lipgloss.NewStyle(),
		LineNumber:       lipgloss.NewStyle(),
		CursorLineNumber: lipgloss.NewStyle(),
		CursorLine:       lipgloss.NewStyle(),
		EndOfBuffer:      lipgloss.NewStyle(),
		Placeholder:      lipgloss.NewStyle().Faint(true),
		Prompt:           lipgloss.NewStyle(),
		Selection:        lipgloss.NewStyle(),
	}
	st := ta.Styles()
	st.Focused, st.Blurred = plain, plain
	ta.SetStyles(st)
	ta.SetVirtualCursor(false)
	ta.Focus()
	return &Box{ta: ta, opts: o, width: 80}
}

// callers reports whether a key belongs to whatever surrounds the box.
func (b *Box) callers(k string) bool {
	switch k {
	case "enter", "ctrl+m", "esc", "ctrl+v":
		return true
	}
	if b.opts.SingleLine {
		switch k {
		case "shift+enter", "alt+enter", "tab", "shift+tab", "up", "down", "ctrl+j", "ctrl+k", "ctrl+n", "ctrl+p":
			return true
		}
	}
	return false
}

// Update handles one message. took is false for the keys the caller owns
// (enter, esc, and in a single-line box the list keys), which leave the
// value alone, and for messages that are not keys or pastes.
func (b *Box) Update(msg tea.Msg) (took bool, cmd tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		if b.callers(m.String()) {
			return false, nil
		}
		b.ta, cmd = b.ta.Update(m)
		return true, cmd
	case tea.PasteMsg:
		b.paste(m.Content)
		return true, nil
	}
	b.ta, cmd = b.ta.Update(msg)
	return false, cmd
}

// paste puts s in at the cursor: an image file dropped or copied as a path
// is copied into ImageDir and shows as [Image #N], anything else goes in as
// typed, with \r\n and \r as new lines (or spaces in a single-line box).
func (b *Box) paste(s string) {
	if b.opts.ImageDir != "" && isImagePath(s) {
		if p, err := copyIn(b.opts.ImageDir, droppedPath(s)); err == nil {
			b.images = append(b.images, p)
			b.ta.InsertString(fmt.Sprintf("[Image #%d]", len(b.images)))
			return
		}
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if b.opts.SingleLine {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	b.ta.InsertString(s)
}

// droppedPath is the file a terminal's drop names: quotes, file:// and
// escaped spaces removed.
func droppedPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	s = strings.TrimPrefix(s, "file://")
	return filepath.Clean(strings.ReplaceAll(s, `\ `, " "))
}

// isImagePath reports whether s, as a terminal drops a file, names an
// existing image file.
func isImagePath(s string) bool {
	p := droppedPath(s)
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// copyIn copies the file src into dir under a new name, keeping its
// extension, and returns the new path.
func copyIn(dir, src string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	rnd := make([]byte, 4)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	name := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(rnd) + strings.ToLower(filepath.Ext(src))
	dst := filepath.Join(dir, name)
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return "", err
	}
	return dst, nil
}

var imageLabel = regexp.MustCompile(`\[Image #(\d+)\]`)

// SendText is the text as it is sent: trimmed, and each [Image #N] whose
// image this box holds becomes [Image #N: <path>], so Claude can open it. A
// label typed for an image the box never had is left as it is.
func (b *Box) SendText() string {
	return imageLabel.ReplaceAllStringFunc(strings.TrimSpace(b.ta.Value()), func(l string) string {
		n, err := strconv.Atoi(imageLabel.FindStringSubmatch(l)[1])
		if err != nil || n < 1 || n > len(b.images) {
			return l
		}
		return fmt.Sprintf("[Image #%d: %s]", n, b.images[n-1])
	})
}

// Value is what has been typed, labels and all.
func (b *Box) Value() string { return b.ta.Value() }

// SetValue replaces the text, with the cursor at the end.
func (b *Box) SetValue(s string) { b.ta.SetValue(s) }

// Reset empties the box and forgets its images.
func (b *Box) Reset() {
	b.ta.Reset()
	b.images = nil
}

// Focus and Blur show and hide the cursor, and let the box take keys.
func (b *Box) Focus() { b.ta.Focus() }
func (b *Box) Blur()  { b.ta.Blur() }

// size lays the box out w columns across, prompt included. A message the
// textarea ignores still has it lay out its rows and scroll to the cursor,
// which SetValue and SetWidth leave undone.
func (b *Box) size(w int) {
	w = max(w, 1)
	pw := ansi.StringWidth(b.opts.Prompt)
	prompt := b.opts.Prompt
	b.ta.SetPromptFunc(pw, func(p textarea.PromptInfo) string {
		if p.LineNumber == 0 {
			return prompt
		}
		return strings.Repeat(" ", pw)
	})
	b.ta.SetWidth(max(w-1, 1)) // a column is left for the cursor
	b.ta, _ = b.ta.Update(nil)
	b.width = w
}

// Lines is how many rows the box takes drawn w columns across, at most
// MaxLines.
func (b *Box) Lines(w int) int {
	b.size(w)
	return b.rows()
}

func (b *Box) rows() int { return min(max(b.ta.Height(), 1), b.opts.MaxLines) }

// View draws the box w columns across: the prompt before the first row,
// later rows indented under it, and the cursor as ▏ at its place while the
// box is focused, empty or not.
func (b *Box) View(w int) string {
	b.size(w)
	rows := strings.Split(b.ta.View(), "\n")
	rows = rows[:min(len(rows), b.rows())]
	cx, cy := -1, -1
	if c := b.ta.Cursor(); c != nil && b.ta.Focused() {
		cx, cy = c.Position.X, c.Position.Y
	}
	for y, row := range rows {
		if y == cy {
			row = drawCursor(row, cx)
		}
		rows[y] = row
	}
	return strings.Join(rows, "\n")
}

// drawCursor puts ▏ in row at column x, ahead of the character there.
func drawCursor(row string, x int) string {
	return ansi.Cut(row, 0, x) + "▏" + ansi.Cut(row, x, ansi.StringWidth(row)+1)
}

// SetPrompt changes the prompt drawn before the first row; what has been
// typed, and its images, stay.
func (b *Box) SetPrompt(p string) { b.opts.Prompt = p }

// SetImageDir changes where pasted image files are copied; "" pastes paths
// as text.
func (b *Box) SetImageDir(dir string) { b.opts.ImageDir = dir }

// SetPlaceholder changes what's shown while the box is empty.
func (b *Box) SetPlaceholder(p string) { b.ta.Placeholder = p }

// SetMaxLines changes the most rows the box grows to.
func (b *Box) SetMaxLines(n int) {
	b.opts.MaxLines = max(n, 1)
	b.ta.MaxHeight = b.opts.MaxLines
}

// AtTop and AtBottom report whether the cursor is on the first or the last
// row of the text, where up and down have nowhere to go.
func (b *Box) AtTop() bool { return b.ta.Line() == 0 && b.ta.LineInfo().RowOffset == 0 }
func (b *Box) AtBottom() bool {
	li := b.ta.LineInfo()
	return b.ta.Line() == b.ta.LineCount()-1 && li.RowOffset >= li.Height-1
}

// ToStart puts the cursor before the first character.
func (b *Box) ToStart() { b.ta.MoveToBegin() }

// Scroll moves the cursor n rows down, or up for less than 0, and the text
// with it.
func (b *Box) Scroll(n int) {
	for ; n < 0; n++ {
		b.ta.CursorUp()
	}
	for ; n > 0; n-- {
		b.ta.CursorDown()
	}
}

// ClickAt puts the cursor at the character View last drew at column x of
// row y. Under the last row it's as if that had been clicked.
func (b *Box) ClickAt(x, y int) {
	at := 0
	if c := b.ta.Cursor(); c != nil {
		at = c.Position.Y
	}
	if y = max(min(y, b.rows()-1), 0); y == at {
		b.Click(x)
		return
	}
	b.Scroll(y - at)
	b.toColumn(x - ansi.StringWidth(b.opts.Prompt))
}

// Click puts the cursor at the character View last drew at column x of the
// row the cursor is on: before the first for a click on the prompt, after
// the last for one past the end.
func (b *Box) Click(x int) {
	x -= ansi.StringWidth(b.opts.Prompt)
	if x > b.ta.LineInfo().CharOffset {
		x-- // the cursor has a cell of its own, ahead of these
	}
	b.toColumn(x)
}

// toColumn puts the cursor at the character at cell x of its row.
func (b *Box) toColumn(x int) {
	li := b.ta.LineInfo()
	line := []rune(strings.Split(b.ta.Value(), "\n")[b.ta.Line()])
	end := min(li.StartColumn+li.Width, len(line))
	if li.RowOffset+1 < li.Height {
		end-- // past it is the start of the next row
	}
	col := li.StartColumn
	for ; col < end; col++ {
		if x -= ansi.StringWidth(string(line[col])); x < 0 {
			break
		}
	}
	b.ta.SetCursorColumn(col)
}
