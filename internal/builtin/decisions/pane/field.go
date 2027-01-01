package pane

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	keys "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	hidden "github.com/AaronMachin/inout/internal/unseen"
)

// A text box on the decision screen: the answer box (Something else, a
// question's answer, a condition), the ask box, and the box for overruling
// one of Claude's calls with typed words. What the user has
// typed into each is kept by the box's key until it is sent, so leaving a
// box and coming back finds the draft.

// field is a box and what has been typed into it, on a textarea so it has
// a cursor, cmd and option keys and more than one line. images[N-1] is the
// path of the image the text shows as [Image #N], "" for one it doesn't have.
type field struct {
	ta     textarea.Model
	images []string
	// start is what an edit's box opened on, and from the same as the box has
	// it, "" on any other box (editBox).
	start, from string
}

// fieldDone is what a key did to a box.
type fieldDone int

const (
	fieldTyping fieldDone = iota
	fieldSubmit           // enter
	fieldCancel           // esc
	fieldUp               // ↑ on the first row, out of the ask box to the options
	fieldPaste            // ctrl+v: the caller reads the clipboard and pastes
)

// fieldKeys is the textarea's keys as the box wants them. Both places
// re-encode the user's keys: cmd+left reaches the
// panel as ctrl+a and the docked pane as meta+left (super+left from a kitty
// terminal), so each motion takes every spelling. enter sends, so it is
// off new line, and ctrl+v is ours, since the textarea's own paste reads
// only text.
func fieldKeys() textarea.KeyMap {
	k := textarea.DefaultKeyMap()
	k.LineStart = keys.NewBinding(keys.WithKeys("home", "ctrl+a", "meta+left", "super+left"))
	k.LineEnd = keys.NewBinding(keys.WithKeys("end", "ctrl+e", "meta+right", "super+right"))
	k.DeleteBeforeCursor = keys.NewBinding(keys.WithKeys("ctrl+u", "meta+backspace", "super+backspace"))
	k.InsertNewline = keys.NewBinding(keys.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	k.Paste = keys.NewBinding(keys.WithDisabled())
	// The box draws in Segs and can't show a selection, and typing over an
	// unseen one would delete text, so selecting and copying are off.
	off := keys.NewBinding(keys.WithDisabled())
	k.SelectCharacterForward, k.SelectCharacterBackward = off, off
	k.SelectWordForward, k.SelectWordBackward = off, off
	k.SelectLineUp, k.SelectLineDown = off, off
	k.SelectAll, k.CopySelection = off, off
	return k
}

// newField is a box holding text, focused, with the cursor at the end.
func newField(text string) field {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Placeholder = ""
	ta.Prompt = ""
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = 8
	ta.MaxContentHeight = 1000
	ta.CharLimit = 0
	ta.KeyMap = fieldKeys()
	plain := textarea.StyleState{
		Base:             lipgloss.NewStyle(),
		Text:             lipgloss.NewStyle(),
		LineNumber:       lipgloss.NewStyle(),
		CursorLineNumber: lipgloss.NewStyle(),
		CursorLine:       lipgloss.NewStyle(),
		EndOfBuffer:      lipgloss.NewStyle(),
		Placeholder:      lipgloss.NewStyle(),
		Prompt:           lipgloss.NewStyle(),
		Selection:        lipgloss.NewStyle(),
	}
	st := ta.Styles()
	st.Focused, st.Blurred = plain, plain
	ta.SetStyles(st)
	ta.SetVirtualCursor(false)
	ta.SetWidth(ta.Width()) // the prompt is gone, so the text gets its columns
	ta.Focus()
	ta.SetValue(text)
	return field{ta: ta}
}

// press is one key in the box.
func (f field) press(k tea.KeyPressMsg) (field, fieldDone) {
	switch k.String() {
	case "enter", "ctrl+m":
		return f, fieldSubmit
	case "esc":
		return f, fieldCancel
	case "ctrl+v":
		return f, fieldPaste
	case "up":
		if f.ta.Line() == 0 && f.ta.LineInfo().RowOffset == 0 {
			return f, fieldUp
		}
	}
	f.ta, _ = f.ta.Update(k)
	return f, fieldTyping
}

// text is what has been typed, labels and all.
func (f field) text() string { return f.ta.Value() }

// paste puts s in at the cursor: an image file dropped or copied as a path
// is copied into the plugin's data and shows as [Image #N], anything else
// goes in as typed, with \r\n and \r as new lines.
func (f field) paste(s, data string, now time.Time) field {
	if images.IsImagePath(s) {
		if p, err := images.CopyIn(data, droppedPath(s), now); err == nil {
			return f.addImage(p)
		}
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	f.ta.InsertString(s)
	return f
}

// droppedPath is the file a terminal's drop names: the same unwrapping as
// images.IsImagePath (quotes, file://, escaped spaces).
func droppedPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	s = strings.TrimPrefix(s, "file://")
	return filepath.Clean(strings.ReplaceAll(s, `\ `, " "))
}

// addImage keeps path as the next image and puts its label at the cursor.
func (f field) addImage(path string) field {
	// After every label already in the text, one from a draft that kept no
	// images included, so no two name the same image.
	last := len(f.images)
	for _, l := range imageLabel().FindAllStringSubmatch(f.text(), -1) {
		if n, err := strconv.Atoi(l[1]); err == nil && n < 100 {
			last = max(last, n)
		}
	}
	pics := make([]string, last, last+1)
	copy(pics, f.images)
	f.images = append(pics, path)
	f.ta.InsertString(fmt.Sprintf("[Image #%d]", len(f.images)))
	return f
}

var imageLabel = onuse.Pattern(`\[Image #(\d+)\]`)

// sendText is the text as it is sent: trimmed, and each [Image #N] whose
// image this box holds becomes [Image #N: <path>], so Claude can open it.
// A label the user typed for an image the box never had is left as it is.
func (f field) sendText() string {
	text := strings.TrimSpace(f.text())
	if f.from != "" {
		text = kinds.Tidy(f.text()) // an edit's first line can be indented
	}
	return imageLabel().ReplaceAllStringFunc(text, func(l string) string {
		n, err := strconv.Atoi(imageLabel().FindStringSubmatch(l)[1])
		if err != nil || n < 1 || n > len(f.images) || f.images[n-1] == "" {
			return l
		}
		return fmt.Sprintf("[Image #%d: %s]", n, f.images[n-1])
	})
}

// sized is the box drawn room columns across with label before its first
// row. Keys move the cursor by the rows as drawn (↑ leaves only from the
// first), so a caller sizes the box it keeps as well as drawing it.
func (f field) sized(label string, room int) field {
	lw := DisplayWidth(label)
	f.ta.SetPromptFunc(lw, func(p textarea.PromptInfo) string {
		if p.LineNumber == 0 {
			return label
		}
		return ""
	})
	f.ta.SetWidth(room)
	// A message the textarea ignores still has it lay out its rows and
	// scroll to the cursor, which SetValue and SetWidth leave undone.
	f.ta, _ = f.ta.Update(nil)
	return f
}

// lines draws the box room columns across: label (dim) before the first
// row, later rows indented under it, the text dim when dim, and the cursor
// as █ over the character it is on.
func (f field) lines(label string, room int, dim bool) [][]Seg {
	f = f.sized(label, room)
	lw := DisplayWidth(label)
	rows := strings.Split(ansi.Strip(f.ta.View()), "\n")
	rows = rows[:min(len(rows), f.ta.Height())]
	cx, cy := -1, -1
	if c := f.ta.Cursor(); c != nil {
		cx, cy = c.Position.X-lw, c.Position.Y
	}
	var out [][]Seg
	for y, row := range rows {
		prompt, text := splitPrompt(row, lw)
		text = strings.TrimRight(text, " ")
		if y == cy {
			text = drawCursor(text, cx)
		}
		var segs []Seg
		switch {
		case strings.TrimSpace(prompt) != "":
			segs = append(segs, Seg{Text: prompt, Style: Style{Dim: true}})
		case text != "":
			segs = append(segs, Seg{Text: prompt})
		}
		if text != "" {
			segs = append(segs, Seg{Text: text, Style: Style{Dim: dim}})
		}
		out = append(out, segs)
	}
	return out
}

// splitPrompt cuts a drawn row into the prompt's lw columns and the text.
func splitPrompt(row string, lw int) (string, string) {
	if lw == 0 {
		return "", row
	}
	return SplitAtColumns(row, lw)
}

// drawCursor puts █ over the character at column x of text, or after its
// end. A wide character keeps its columns, so the row does not shift.
func drawCursor(text string, x int) string {
	if x < 0 {
		return text
	}
	before, after := "", text
	if x > 0 {
		before, after = SplitAtColumns(text, x)
		if DisplayWidth(before) > x { // the first character is wider than x
			before, after = "", text
		}
	}
	before += strings.Repeat(" ", max(0, x-DisplayWidth(before)))
	if after == "" {
		return before + "█"
	}
	// The character under the cursor and any marks that sit on it, wide or
	// not: SplitAtColumns always takes the first.
	under, rest := SplitAtColumns(after, 1)
	return before + "█" + strings.Repeat(" ", max(0, DisplayWidth(under)-1)) + rest
}

// Each box's key names its decision, folder and all, since two
// repositories' decisions can share an id: what was typed on one decision
// never shows on another.
func answerKey(d Decision) string { return "answer:" + d.Folder + "/" + d.ID }
func askKey(d Decision) string    { return "ask:" + d.Folder + "/" + d.ID }
func overruleKey(d Decision) string {
	return "overrule:" + d.Folder + "/" + d.ID
}

// isAskKey is whether a ring stop is a decision's ask box.
func isAskKey(ring string) bool { return strings.HasPrefix(ring, "ask:") }

// isBlank is whether a submitted text is no answer or question at all.
func isBlank(text string) bool { return strings.TrimSpace(text) == "" }

// openField is the box under key: the one the user last left, or a new one
// holding its draft.
func (m Model) openField(key string) field {
	d, edit := m.dv.dec, m.screen == screenDecision && isEdit(m.dv.dec) && key == answerKey(m.dv.dec)
	if f, ok := m.boxes[key]; ok && !(edit && f.stale(d)) {
		return f
	}
	if edit {
		return editBox(d, m.drafts[key])
	}
	return newBox(key, m.drafts[key])
}

// keepField keeps f as the box under key, and its text as the draft. An
// empty box with no images is forgotten.
func (m Model) keepField(key string, f field) Model {
	if m.boxes == nil {
		m.boxes = map[string]field{}
	}
	if f.text() == "" && len(f.images) == 0 && f.from == "" {
		delete(m.boxes, key)
	} else {
		m.boxes[key] = f
	}
	return m.setDraft(key, f.draft(), f.images)
}

// dropField forgets the box under key and its draft, once it is sent or
// cleared.
func (m Model) dropField(key string) Model {
	delete(m.boxes, key)
	return m.setDraft(key, "", nil)
}

// sizedField is the box under key sized as it is drawn, so ↑ is judged by
// the rows the user sees.
func (m Model) sizedField(key string) field {
	label, room := m.fieldShape(key)
	return m.openField(key).sized(label, room)
}

// fieldShape is the label and width the box under key is drawn with.
func (m Model) fieldShape(key string) (string, int) {
	switch {
	case m.screen == screenCalls && m.overruleWhy != nil:
		return "", overruleRoom(m.width)
	case m.screen == screenCalls && m.overruling != nil:
		return overruleLabel(*m.overruling), overruleRoom(m.width)
	case m.editing() && m.cfg.Strip:
		return boxPrompt, editRoom(m.questionWidth())
	case m.screen == screenDecision && m.dv.box != nil:
		return answerBoxLabel(m.dv.dec, *m.dv.box), answerRoom(m.questionWidth())
	}
	return "", askRoom(m.questionWidth())
}

// The reason box: going against Claude's pick (another option, the user's own
// words, or overruling one of Claude's calls) asks why on one line before
// the answer goes. Enter with nothing typed skips it; backspace with nothing
// typed goes back to the decision with nothing answered, as esc does (in the
// decisions tab esc keeps the reason typed).

// reasonPrompt labels the one-line box that asks why the user went against
// Claude's pick.
const reasonPrompt = "Why not Claude's pick? (enter to skip)"

// withdrawPrompt labels the one-line box x opens.
const withdrawPrompt = "Why isn't it needed? (enter to skip)"

func reasonKey(d Decision) string { return "reason:" + d.Folder + "/" + d.ID }

// isReasonKey is whether a box's key is a one-line reason box's: the panel's
// "reason" or "withdraw", or the pane's with :<folder>/<id> after.
func isReasonKey(key string) bool {
	kind, _, _ := strings.Cut(key, ":")
	return kind == "reason" || kind == "withdraw"
}

// newBox is a new box for key holding text: the reason box is one line,
// with no new line key; every other box is newField.
func newBox(key, text string) field {
	f := newField(text)
	if isReasonKey(key) {
		f.ta.MaxHeight = 1
		f.ta.KeyMap.InsertNewline = keys.NewBinding(keys.WithDisabled())
	}
	return f
}

// claudesPick is the option Claude recommends on d, 0 when there is none
// to go against: a question, or a decision with no recommendation (a task,
// an old decision).
func claudesPick(d Decision) int {
	if d.Kind == "question" || d.Recommendation == nil || !hasOption(d, d.Recommendation.Option) {
		return 0
	}
	return d.Recommendation.Option
}

// backsOut is whether k in a reason box goes back to the decision: backspace
// with nothing typed.
func (f field) backsOut(k tea.KeyPressMsg) bool {
	s := k.String()
	return (s == "backspace" || s == "ctrl+h") && f.text() == ""
}

// notSureLabel is the option the tools add last to a finding (tools'
// notSure), which asks Claude to explain. Picking it isn't going against
// Claude's pick.
const notSureLabel = "Not sure, explain more"

func isNotSure(d Decision, option int) bool {
	for _, o := range d.Options {
		if o.ID == option {
			return o.Label == notSureLabel
		}
	}
	return false
}

// asksWhy is whether answering d with option (any other number, such as 0
// or Something else's, for the user's own words) goes against Claude's pick.
func asksWhy(d Decision, option int) bool {
	pick := claudesPick(d)
	return pick != 0 && option != pick && !isNotSure(d, option)
}

// overruleAsksWhy is whether overruling Claude's call d with option (0 for
// typed words) goes against it: anything but the option Claude took, or Not
// sure.
func overruleAsksWhy(d Decision, option int) bool {
	if isNotSure(d, option) {
		return false
	}
	return option == 0 || d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != option
}

// reasonText is the reason as it is sent: one line, and otherwise as typed.
func reasonText(f field) string { return hidden.TypedLine(f.sendText()) }
