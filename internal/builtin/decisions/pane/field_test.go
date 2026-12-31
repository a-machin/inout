package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
)

func typeInto(f field, keys ...tea.KeyPressMsg) (field, fieldDone) {
	var done fieldDone
	for _, k := range keys {
		f, done = f.press(k)
	}
	return f, done
}

func letters(s string) []tea.KeyPressMsg {
	var out []tea.KeyPressMsg
	for _, r := range s {
		if r == ' ' {
			out = append(out, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			continue
		}
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

// Keys as Bubble Tea reads them.
var (
	kCtrlA      = tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	kCtrlE      = tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
	kCtrlU      = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	kCtrlW      = tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}
	kCtrlJ      = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
	kCtrlM      = tea.KeyPressMsg{Code: 'm', Mod: tea.ModCtrl}
	kCtrlV      = tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
	kMetaLeft   = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModMeta}
	kMetaRight  = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModMeta}
	kSuperLeft  = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModSuper}
	kSuperRight = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModSuper}
	kAltLeft    = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	kAltRight   = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt}
	kAltB       = tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt}
	kAltF       = tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt}
	kAltBksp    = tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt}
	kMetaBksp   = tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModMeta}
	kSuperBksp  = tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModSuper}
	kShiftEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
	kAltEnter   = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	kEnter      = tea.KeyPressMsg{Code: tea.KeyEnter}
	kEsc        = tea.KeyPressMsg{Code: tea.KeyEscape}
	kUp         = tea.KeyPressMsg{Code: tea.KeyUp}
	kLeft       = tea.KeyPressMsg{Code: tea.KeyLeft}
	kRight      = tea.KeyPressMsg{Code: tea.KeyRight}
	kBksp       = tea.KeyPressMsg{Code: tea.KeyBackspace}
)

func TestEveryDecisionHasItsOwnFieldKeys(t *testing.T) {
	one := Decision{ID: "d1", Folder: "/f/a"}
	two := Decision{ID: "d2", Folder: "/f/a"}
	other := Decision{ID: "d1", Folder: "/f/b"}
	if answerKey(one) == answerKey(two) || answerKey(one) == answerKey(other) {
		t.Error("two decisions share an answer box")
	}
	if askKey(one) == askKey(two) || askKey(one) == answerKey(one) {
		t.Error("two decisions share an ask box")
	}
	eq(t, "ask key", isAskKey(askKey(one)), true)
	eq(t, "an option", isAskKey("opt:2"), false)
}

func TestAnEmptyOrBlankTextIsBlank(t *testing.T) {
	eq(t, "empty", isBlank(""), true)
	eq(t, "blank", isBlank("  \n "), true)
	eq(t, "text", isBlank(" a "), false)
}

func TestTypingEditsTheFieldAndEnterSubmits(t *testing.T) {
	f, done := typeInto(newField(""), letters("half é")...)
	eq(t, "typed", f.text(), "half é")
	eq(t, "still typing", done, fieldTyping)
	f, _ = typeInto(f, kBksp)
	eq(t, "backspace takes one character", f.text(), "half ")
	f, _ = typeInto(f, kCtrlU)
	eq(t, "ctrl+u clears it", f.text(), "")
	f, done = typeInto(f, append(letters("yes"), kEnter)...)
	eq(t, "submitted", done, fieldSubmit)
	eq(t, "with its text", f.text(), "yes")
	_, done = typeInto(f, kEsc)
	eq(t, "esc", done, fieldCancel)
	_, done = typeInto(f, kUp)
	eq(t, "up", done, fieldUp)
}

func TestTwoFieldsKeepTheirOwnDrafts(t *testing.T) {
	d := Decision{ID: "d5", Folder: "/f"}
	e := Decision{ID: "d6", Folder: "/f"}
	m := Model{drafts: map[string]string{}}
	m.drafts[askKey(d)] = "one"
	m.drafts[askKey(e)] = "two"
	eq(t, "d5", m.openField(askKey(d)).text(), "one")
	eq(t, "d6", m.openField(askKey(e)).text(), "two")
}

func TestNewFieldStartsWithTheCursorAtTheEnd(t *testing.T) {
	f := newField("hello")
	eq(t, "text", f.text(), "hello")
	eq(t, "column", f.ta.Column(), 5)
}

// cmd+left and cmd+right arrive as ctrl+a and ctrl+e in the panel and as
// meta+left and meta+right in the docked pane; super is the kitty name.
func TestCmdLeftRightBothEncodings(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kCtrlA, kMetaLeft, kSuperLeft} {
		f, done := newField("hello world").press(k)
		eq(t, k.String()+" column", f.ta.Column(), 0)
		eq(t, k.String()+" done", done, fieldTyping)
	}
	for _, k := range []tea.KeyPressMsg{kCtrlE, kMetaRight, kSuperRight} {
		f, _ := typeInto(newField("hello world"), kCtrlA, k)
		eq(t, k.String()+" column", f.ta.Column(), 11)
	}
}

// option+left and option+right arrive as alt+b and alt+f in the panel and
// as alt+left and alt+right in the docked pane.
func TestOptionWordMovesBothEncodings(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kAltLeft, kAltB} {
		f, _ := newField("hello world").press(k)
		eq(t, k.String()+" column", f.ta.Column(), 6)
	}
	for _, k := range []tea.KeyPressMsg{kAltRight, kAltF} {
		f, _ := typeInto(newField("hello world"), kCtrlA, k)
		eq(t, k.String()+" column", f.ta.Column(), 5)
	}
}

func TestOptionBackspaceDeletesWord(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kAltBksp, kCtrlW} {
		f, _ := newField("hello world").press(k)
		eq(t, k.String(), f.text(), "hello ")
	}
}

// cmd+backspace is ctrl+u in Ghostty by default, or super+backspace.
func TestCmdBackspaceDeletesToLineStart(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kCtrlU, kMetaBksp, kSuperBksp} {
		f, _ := typeInto(newField("hello world"), kCtrlA, kAltRight)
		eq(t, "after hello", f.ta.Column(), 5)
		f, _ = f.press(k)
		eq(t, k.String(), f.text(), " world")
	}
}

func TestTypingInTheMiddle(t *testing.T) {
	f, _ := typeInto(newField("hllo"), kCtrlA, kRight)
	f, _ = typeInto(f, letters("e")...)
	eq(t, "text", f.text(), "hello")
}

func TestNewLineKeys(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kShiftEnter, kAltEnter, kCtrlJ} {
		f, done := newField("a").press(k)
		eq(t, k.String()+" done", done, fieldTyping)
		f, _ = typeInto(f, letters("b")...)
		eq(t, k.String(), f.text(), "a\nb")
	}
}

func TestEnterSubmits(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kEnter, kCtrlM} {
		f, done := newField("yes").press(k)
		eq(t, k.String()+" done", done, fieldSubmit)
		eq(t, k.String()+" text", f.text(), "yes")
	}
}

func TestEscCancels(t *testing.T) {
	f, done := newField("draft").press(kEsc)
	eq(t, "done", done, fieldCancel)
	eq(t, "text kept", f.text(), "draft")
}

func TestCtrlVAsksForPaste(t *testing.T) {
	f, done := newField("x").press(kCtrlV)
	eq(t, "done", done, fieldPaste)
	eq(t, "text unchanged", f.text(), "x")
}

func TestUpLeavesOnlyFromFirstRow(t *testing.T) {
	f := newField("a\nb")
	eq(t, "starts on row 1", f.ta.Line(), 1)
	f, done := f.press(kUp)
	eq(t, "up from row 1", done, fieldTyping)
	eq(t, "now on row 0", f.ta.Line(), 0)
	_, done = f.press(kUp)
	eq(t, "up from row 0", done, fieldUp)
}

func TestUpOnASoftWrappedRowStaysInTheBox(t *testing.T) {
	f := newField(strings.Repeat("word ", 20))
	f.ta.SetWidth(20)
	if f.ta.LineInfo().RowOffset == 0 {
		t.Fatal("the text did not wrap")
	}
	_, done := f.press(kUp)
	eq(t, "up from a wrapped row", done, fieldTyping)
}

func TestPasteText(t *testing.T) {
	f, _ := typeInto(newField("[]"), kCtrlA, kRight)
	f = f.paste("one\r\ntwo", t.TempDir(), time.Now())
	eq(t, "text", f.text(), "[one\ntwo]")
	f = newField("").paste("a\rb", t.TempDir(), time.Now())
	eq(t, "lone \\r", f.text(), "a\nb")
}

func TestPasteManyLinesKeepsAll(t *testing.T) {
	var ls []string
	for i := range 40 {
		ls = append(ls, "line "+string(rune('a'+i%26)))
	}
	f := newField("").paste(strings.Join(ls, "\n"), t.TempDir(), time.Now())
	eq(t, "lines", len(strings.Split(f.text(), "\n")), 40)
}

func TestPasteImagePathBecomesLabel(t *testing.T) {
	src := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(src, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	f := newField("").paste(src, data, time.Now())
	eq(t, "text", f.text(), "[Image #1]")
	eq(t, "one image", len(f.images), 1)
	if filepath.Dir(f.images[0]) != images.Dir(data) {
		t.Errorf("image at %q, want inside %q", f.images[0], images.Dir(data))
	}
}

// A terminal drops a file quoted or with its spaces escaped.
func TestPasteDroppedImagePathWithSpaces(t *testing.T) {
	src := filepath.Join(t.TempDir(), "my shot.png")
	if err := os.WriteFile(src, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"'" + src + "'", strings.ReplaceAll(src, " ", `\ `), "file://" + src} {
		f := newField("").paste(s, t.TempDir(), time.Now())
		eq(t, s, f.text(), "[Image #1]")
	}
}

func TestImageLabelsTurnIntoPaths(t *testing.T) {
	f := newField("").addImage("/x/a.png")
	f, _ = typeInto(f, letters(" and ")...)
	f = f.addImage("/x/b.png")
	eq(t, "sent", f.sendText(), "[Image #1: /x/a.png] and [Image #2: /x/b.png]")
}

func TestUnknownLabelLeftAlone(t *testing.T) {
	f, _ := typeInto(newField(""), letters("see [Image #3]")...)
	eq(t, "sent", f.sendText(), "see [Image #3]")
}

func TestDeletedLabelSendsNothing(t *testing.T) {
	f := newField("").addImage("/x/a.png")
	for range len("[Image #1]") {
		f, _ = f.press(kBksp)
	}
	if strings.Contains(f.sendText(), "/x/a.png") {
		t.Errorf("sent %q", f.sendText())
	}
}

func segText(row []Seg) string {
	var b strings.Builder
	for _, s := range row {
		b.WriteString(s.Text)
	}
	return b.String()
}

func TestLinesDrawsLabelAndCursor(t *testing.T) {
	rows := newField("hi").lines("Your answer ", 30, false)
	eq(t, "rows", len(rows), 1)
	eq(t, "label", rows[0][0].Text, "Your answer ")
	eq(t, "label dim", rows[0][0].Style.Dim, true)
	eq(t, "text", segText(rows[0][1:]), "hi█")
	for _, s := range rows[0][1:] {
		eq(t, "text not dim", s.Style.Dim, false)
	}
	dim := newField("hi").lines("Your answer ", 30, true)
	eq(t, "dim text", dim[0][1].Style.Dim, true)
}

func TestLinesEmptyBox(t *testing.T) {
	rows := newField("").lines("> ", 30, false)
	eq(t, "rows", len(rows), 1)
	eq(t, "drawn", segText(rows[0]), "> █")
}

func TestLinesWrapsUnderLabel(t *testing.T) {
	label := "Only if "
	rows := newField(strings.Repeat("word ", 12)+"end").lines(label, 20, false)
	if len(rows) < 3 {
		t.Fatalf("%d rows, want several", len(rows))
	}
	eq(t, "first row", strings.HasPrefix(segText(rows[0]), label), true)
	pad := strings.Repeat(" ", len(label))
	for i, r := range rows[1:] {
		s := segText(r)
		if !strings.HasPrefix(s, pad) {
			t.Errorf("row %d %q not indented under the label", i+1, s)
		}
		if DisplayWidth(s) > 20 {
			t.Errorf("row %d %q wider than 20", i+1, s)
		}
		if s != strings.TrimRight(s, " ") {
			t.Errorf("row %d %q has trailing spaces", i+1, s)
		}
	}
	if !strings.HasSuffix(segText(rows[len(rows)-1]), "end█") {
		t.Errorf("last row %q", segText(rows[len(rows)-1]))
	}
}

// The cursor on a wide character covers both its columns, so the row
// keeps its width.
func TestLinesCursorWithWideChars(t *testing.T) {
	f, _ := newField("héllo 👍").press(kLeft)
	rows := f.lines("> ", 30, false)
	eq(t, "rows", len(rows), 1)
	got := segText(rows[0])
	at, _ := SplitAtColumns(got, DisplayWidth("> héllo "))
	eq(t, "before the cursor", at, "> héllo ")
	eq(t, "cursor where the thumb was", strings.HasPrefix(got[len(at):], "█"), true)
	plain := DisplayWidth("> héllo 👍")
	if w := DisplayWidth(got); w != plain && w != plain+1 {
		t.Errorf("width %d, plain row is %d", w, plain)
	}
}

// A row the text fills exactly still fits the room with the cursor drawn.
func TestLinesNeverWiderThanTheRoom(t *testing.T) {
	for n := 15; n <= 25; n++ {
		rows := newField(strings.Repeat("x", n)).lines("> ", 20, false)
		for i, r := range rows {
			if w := DisplayWidth(segText(r)); w > 20 {
				t.Errorf("%d x's: row %d %q is %d wide", n, i, segText(r), w)
			}
		}
	}
}

// Past eight rows the box scrolls to keep the cursor in view.
func TestLinesScrollToTheCursor(t *testing.T) {
	rows := newField(strings.Repeat("line\n", 20)+"end").lines("> ", 20, false)
	eq(t, "rows", len(rows), 8)
	eq(t, "last row", segText(rows[7]), "  end█")
	f, _ := typeInto(newField(strings.Repeat("line\n", 20)+"end"), kUp, kUp)
	rows = f.lines("> ", 20, false)
	if !strings.Contains(segText(rows[len(rows)-1])+segText(rows[len(rows)-2])+segText(rows[len(rows)-3]), "█") {
		t.Error("cursor scrolled out of view")
	}
}

// A selection can't be drawn in the box, so the selection keys are off:
// typing after one never deletes text the user can't see was selected.
func TestShiftLeftThenTypingDeletesNothing(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{
		{Code: tea.KeyLeft, Mod: tea.ModShift},
		{Code: tea.KeyLeft, Mod: tea.ModShift | tea.ModAlt},
		{Code: tea.KeyUp, Mod: tea.ModShift},
	} {
		f, _ := typeInto(newField("hello"), k, k)
		f, _ = typeInto(f, letters("x")...)
		if got := f.text(); len(got) != len("hellox") || !strings.Contains(got, "x") {
			t.Errorf("%s then x: %q", k.String(), got)
		}
	}
	f, _ := typeInto(newField("hello"), tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	f, _ = f.press(kBksp)
	eq(t, "shift+left then backspace", f.text(), "hell")
}

func TestCtrlGThenALetterKeepsTheDraft(t *testing.T) {
	f, _ := typeInto(newField("hello"), tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	f, _ = typeInto(f, letters("z")...)
	eq(t, "text", f.text(), "helloz")
}

// With no data folder a pasted image path goes in as typed.
func TestPasteImagePathWithNoDataFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	src := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(src, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newField("").paste(src, "", time.Now())
	eq(t, "text", f.text(), src)
	eq(t, "no images", len(f.images), 0)
	if _, err := os.Stat("images"); err == nil {
		t.Fatal("./images was made")
	}
}
