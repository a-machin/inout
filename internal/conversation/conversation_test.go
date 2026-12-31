package conversation

import (
	"slices"
	"strings"
	"testing"
)

func TestFromInOut(t *testing.T) {
	for text, want := range map[string]bool{
		"You are `0A1 Shared reader`. Read the brief":            true,
		"New forum post for you from main, status: x":            true,
		"The user sent you card b3 from the project board.":      true,
		"Read memory.md in this folder, then wait for the user.": true,
		"You are `` odd":              false,
		"You are `half":               false,
		"You are `on\ntwo lines` odd": false,
		"You are right":               false,
		"what does New forum post for you from mean?": false,
		"": false,
	} {
		if got := FromInOut(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestWantKeeps(t *testing.T) {
	entry := func() *Entry {
		return &Entry{Typed: "hi", Usage: &Usage{Context: 1}, Parts: []Part{
			{Kind: Message}, {Kind: Interruption}, {Kind: ToolCall}, {Kind: Compaction}, {Kind: HookError}, {Kind: Other},
		}}
	}
	for _, c := range []struct {
		name  string
		want  Want
		kinds []Kind
		typed string
		usage bool
	}{
		{"everything", Everything, []Kind{Message, Interruption, ToolCall, Compaction, HookError, Other}, "hi", true},
		{"messages", Messages, []Kind{Message, Interruption}, "hi", false},
		{"calls", Calls, []Kind{ToolCall}, "", false},
		{"usage", Usages, nil, "", true},
		{"events and calls", Events | Calls, []Kind{ToolCall, Compaction, HookError}, "", false},
	} {
		e := entry()
		if !c.want.Keep(e) {
			t.Errorf("%s: not kept", c.name)
		}
		var kinds []Kind
		for _, p := range e.Parts {
			kinds = append(kinds, p.Kind)
		}
		if !slices.Equal(kinds, c.kinds) || e.Typed != c.typed || (e.Usage != nil) != c.usage {
			t.Errorf("%s: %v %q %v", c.name, kinds, e.Typed, e.Usage)
		}
	}
	if Results.Keep(entry()) {
		t.Error("an entry with nothing asked for is kept")
	}
	if !Everything.Keep(&Entry{Bad: true}) || Messages.Keep(&Entry{Bad: true}) || !Everything.Keep(&Entry{}) {
		t.Error("a record that can't be read, or with no parts, is for a caller of everything")
	}
	// Words beside a result aren't the person's: they come with the result.
	beside := func() *Entry { return &Entry{Parts: []Part{{Kind: ToolResult}, {Kind: Message}}} }
	if Messages.Keep(beside()) {
		t.Error("words beside a result were given as a message")
	}
	if e := beside(); !(Messages | Results).Keep(e) || len(e.Parts) != 2 {
		t.Error("words beside a result weren't given with it")
	}
}

func TestEntryWords(t *testing.T) {
	e := Entry{Parts: []Part{{Kind: Message, Text: "a"}, {Kind: ToolCall, Text: "no"}, {Kind: Interruption, Text: "b"}}}
	if e.Words() != "a\nb" || !e.Has(ToolCall) || e.Has(ToolResult) {
		t.Fatalf("%q", e.Words())
	}
}

func TestReadersNamed(t *testing.T) {
	r := Readers{"b": struct{ Reader }{}, "a": struct{ Reader }{}}
	if got, err := r.Named("a"); err != nil || got == nil {
		t.Fatal(got, err)
	}
	if _, err := r.Named("codex"); err == nil || !strings.Contains(err.Error(), `"codex", only a, b`) {
		t.Fatal(err)
	}
}
