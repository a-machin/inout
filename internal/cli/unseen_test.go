package cli

import (
	"bytes"
	"strings"
	"testing"
)

// Nothing a hook gives a session has anything in it that doesn't show.
func TestHooksGiveNothingHidden(t *testing.T) {
	const tags = "hello\U000e0072\U000e0075\U000e006e"
	for name, write := range map[string]func(*bytes.Buffer){
		"context":   func(b *bytes.Buffer) { writeOutput(b, "PostToolUse", "", hookAnswer{Context: tags}) },
		"a start":   func(b *bytes.Buffer) { writeOutput(b, "SessionStart", "", hookAnswer{Context: tags}) },
		"a stop":    func(b *bytes.Buffer) { writeOutput(b, "Stop", "", hookAnswer{Block: tags}) },
		"a refusal": func(b *bytes.Buffer) { writeRefusal(b, "PreToolUse", tags) },
		"a plugin's context": func(b *bytes.Buffer) {
			writePluginHookOutput(b, "SessionStart", []*hookReply{replyWith(t, `{"hookSpecificOutput":{"additionalContext":"`+tags+`"}}`)})
		},
		"a plugin's stop": func(b *bytes.Buffer) {
			writePluginHookOutput(b, "Stop", []*hookReply{replyWith(t, `{"decision":"block","reason":"`+tags+`"}`)})
		},
		"a plugin's refusal": func(b *bytes.Buffer) {
			writePluginHookOutput(b, "PreToolUse", []*hookReply{replyWith(t, `{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"`+tags+`"}}`)})
		},
	} {
		var b bytes.Buffer
		write(&b)
		if got := b.String(); strings.Contains(got, "\U000e0072") || !strings.Contains(got, "hello (3 hidden characters taken out)") {
			t.Errorf("%s: %+q", name, got)
		}
	}
}

func replyWith(t *testing.T, out string) *hookReply {
	t.Helper()
	r := parseHookReply([]byte(out))
	if r == nil {
		t.Fatalf("%s isn't a reply", out)
	}
	return r
}
