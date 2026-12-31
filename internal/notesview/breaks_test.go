package notesview

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var errNoSpace = errors.New("no space left")

func paste(text string) tea.PasteMsg { return tea.PasteMsg{Content: text} }

// A file's line breaks stay as they were, each of them, and a new one is
// like those next to it.
func TestNotesKeepsLineBreaks(t *testing.T) {
	for _, c := range []struct {
		name, text string
		keys       []string
		want       string
	}{
		{"typing", "a\r\nb\r\n", []string{"x"}, "xa\r\nb\r\n"},
		{"a new line", "a\r\nb\r\n", []string{"end", "enter", "x"}, "a\r\nx\r\nb\r\n"},
		{"a new line at the end", "a\r\nb", []string{"down", "end", "enter", "x"}, "a\r\nb\r\nx"},
		{"a new line in a plain file", "a\nb", []string{"end", "enter", "x"}, "a\nx\nb"},
		{"a new line in an empty file", "", []string{"a", "enter", "b"}, "a\nb"},
		{"both kinds", "a\r\nb\nc\r\nd", []string{"x"}, "xa\r\nb\nc\r\nd"},
		{"both kinds, joining lines", "a\r\nb\nc\r\nd", []string{"down", "backspace"}, "ab\nc\r\nd"},
		{"both kinds, joining with delete", "a\nb\r\nc\nd", []string{"end", "delete"}, "ab\r\nc\nd"},
		{"both kinds, splitting", "ab\r\nc\nde\nf", []string{"right", "enter", "down", "down", "enter"}, "a\r\nb\r\nc\n\nde\nf"},
		{"only a break typed and taken back", "a\r\nb", []string{"end", "enter", "backspace", "x"}, "ax\r\nb"},
		{"a carriage return with no line feed", "a\rb\n", []string{"x"}, "xa\rb\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _, dir := onDisk(t, c.text)
			press(m, c.keys...)
			save(m)
			wantOnly(t, dir, c.want)
			if n := m.tabs[0]; len(n.crlf) != len(n.lines) {
				t.Fatalf("%d lines with %d breaks", len(n.lines), len(n.crlf))
			}
		})
	}
}

// Text pasted from Windows takes the notes' own line breaks.
func TestNotesPastedLineBreaks(t *testing.T) {
	for text, want := range map[string]string{"a\nb": "1\n2\na\nb", "a\r\nb": "1\r\n2\r\na\r\nb"} {
		m, _, dir := onDisk(t, text)
		m.paste(paste("1\r\n2\n"))
		save(m)
		wantOnly(t, dir, want)
	}
}

// Windows notes opened and typed in at the end, on the line under the text.
func TestNotesLineUnderWindowsText(t *testing.T) {
	f, dir := diskNotes(t, "a\r\nb", "")
	m := startOn(f)
	press(m, "x")
	m.FlushNow()
	if got := folder(t, dir)["notes.md"]; got != "a\r\nb\r\nx" {
		t.Fatalf("the file has %q", got)
	}
}

// Another program adds to Windows notes as the user types: all of it keeps its
// line breaks, and nothing is taken to have changed that hasn't.
func TestNotesWindowsTextChangedElsewhere(t *testing.T) {
	m, _, dir := onDisk(t, "a\r\nb\r\n")
	press(m, "x")
	putLater(t, dir, "notes.md", "a\r\nb\r\nc\r\n")
	save(m)
	wantOnly(t, dir, "xa\r\nb\r\nc\r\n")

	// Only the breaks changed: the file's are the ones kept.
	putLater(t, dir, "notes.md", "xa\nb\nc\n")
	press(m, "y", "backspace")
	save(m)
	press(m, "z")
	save(m)
	wantOnly(t, dir, "xza\nb\nc\n")
}

// Windows text that couldn't be saved is taken up as it was.
func TestNotesUnsavedWindowsText(t *testing.T) {
	m, f, dir := onDisk(t, "a\r\nb")
	f.writeErr = errNoSpace
	press(m, "x")
	m.FlushNow()
	f.writeErr = nil
	opened(f)
	if got := folder(t, dir)["notes.md"]; got != "xa\r\nb" {
		t.Fatalf("the file has %q", got)
	}
}

// A line that ends in a carriage return of its own doesn't get another.
func TestNotesCarriageReturnAtALineEnd(t *testing.T) {
	m, _, dir := onDisk(t, "x\ry")
	press(m, "right", "right", "enter")
	save(m)
	press(m, "z", "backspace")
	save(m)
	press(m, "z")
	save(m)
	wantOnly(t, dir, "x\r\nzy")
}
