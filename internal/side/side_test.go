package side

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var now = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func clean(t *testing.T, text string) string {
	t.Helper()
	v, err := New("t", text, Text, now)
	if err != nil {
		t.Fatal(err)
	}
	return v.Text
}

func TestNewCleans(t *testing.T) {
	if got := clean(t, "a\x1b[31mb\x1b]0;t\x07\r\n\tc‮\xff"); got != "ab\n    c�\n\n(7 hidden characters taken out)" {
		t.Errorf("got %q", got)
	}
}

func TestNewKeepsIndentation(t *testing.T) {
	in := "  x\n    y"
	if got := clean(t, in); got != in {
		t.Errorf("got %q", got)
	}
}

func TestNewLineBreaks(t *testing.T) {
	if got := clean(t, "a b c\rd\r\ne"); got != "a\nb\nc\nd\ne" {
		t.Errorf("got %q", got)
	}
}

// Nothing that starts an escape sequence may survive, whole, split or
// unterminated, and removing characters must not join what is left into one.
func TestNewLeavesNoEscape(t *testing.T) {
	for _, in := range []string{
		"\x1b[31mred\x1b[0m",
		"x\x1b]52;c;ZXZpbA==\x07y",
		"x\x1b]52;c;ZXZpbA==\x1b\\y",
		"x\x1b]52;c;ZXZpbA==",
		"x\x1bP1$rpayload\x1b\\y",
		"x\x1bPpayload",
		"x\u009b31my",
		"x\u009d52;c;ZXZpbA==\u009cy",
		"x\u0090payload\u009cy",
		"\x1b\x1b[31m",
		"\x1b\x01[31m",
		"\x1b​[31m",
		"\x1b‮]0;t\x07",
		"\x1b[31",
		"\x1b",
		"\x1b[",
		"\x1b[\x1b[31m1m",
		"\x1b [31m",
		"\x1b\r[31m",
		"\x1b\xff[31m",
		"\x9b31m",
		"\xc2\x1b\x9b31m",
	} {
		got := clean(t, in)
		for _, r := range got {
			if r == '\x1b' || (r >= 0x7f && r < 0xa0) || (r < 0x20 && r != '\n') {
				t.Errorf("%q kept %U: %q", in, r, got)
			}
		}
		if !utf8.ValidString(got) {
			t.Errorf("%q gave invalid UTF-8: %q", in, got)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	for _, title := range []string{"", "  \n\t "} {
		if _, err := New(title, "x", Text, now); err == nil || err.Error() != "give it a title" {
			t.Errorf("title %q: %v", title, err)
		}
	}
	if _, err := New("t", strings.Repeat("a", MaxText+1), Text, now); err == nil || !strings.Contains(err.Error(), "256 KB") {
		t.Errorf("long text: %v", err)
	}
	if _, err := New("t", strings.Repeat("a", MaxText), Text, now); err != nil {
		t.Errorf("text of exactly MaxText: %v", err)
	}
	if _, err := New("t", "x", "html", now); err == nil || err.Error() != "format is markdown or text" {
		t.Errorf("format: %v", err)
	}
}

func TestNewCutsTheTitle(t *testing.T) {
	v, err := New(strings.Repeat("a", 100)+"\n"+strings.Repeat("b", 100), "x", Markdown, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(v.Title, "\n") || utf8.RuneCountInString(v.Title) > 80 {
		t.Errorf("title %q", v.Title)
	}
}

func TestNewSetsRev(t *testing.T) {
	v, _ := New("t", "x", Markdown, now)
	if v.Rev != now.UnixNano() || !v.At.Equal(now) || v.Format != Markdown {
		t.Errorf("got %+v", v)
	}
}
