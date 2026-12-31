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

// The user's own post comes to a session as they wrote it, beside others' that don't.
func TestAHookLeavesTheUsersWordsAlone(t *testing.T) {
	var b bytes.Buffer
	writeOutput(&b, "PostToolUse", "", hookAnswer{Context: "a\u200bb. mine\u200b.", Own: []string{"mine\u200b."}})
	if got := b.String(); !strings.Contains(got, "ab. mine\u200b. (1 hidden character taken out)") {
		t.Errorf("it gave %+q", got)
	}
}

// A post is the user's by its author, and one of a session called A isn't.
func TestAHooksPostsOfTheUsersAreLeftAlone(t *testing.T) {
	forumServerSays(t, `{"project":"till","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"mine\u200b."},{"id":"p2","from":{"key":"A","tab":"t9"},"kind":"note","text":"theirs\u200b."}]}`, 0)
	if got := runHook("PostToolUse"); !strings.Contains(got, "mine\u200b.") || !strings.Contains(got, "theirs. (1 hidden character taken out)") {
		t.Errorf("it gave %+q", got)
	}
}

// A name with a terminal code in it that has no end takes no post with it.
func TestAHooksCodeEndsWithItsPiece(t *testing.T) {
	forumServerSays(t, `{"project":"till\u001b]0;","posts":[{"id":"p1","from":{"key":"1B1\u001b]0;"},"kind":"note\u001b]0;","text":"one\u001b]0;"},{"id":"p2","from":{"key":"1B2"},"kind":"note","text":"two"}],"corrected":[{"project":"till","ids":["p3"],"text":"three\u001b]0;"},{"project":"till","ids":["p4"],"text":"four"}]}`, 0)
	got := runHook("PostToolUse")
	for _, piece := range []string{"till", "1B1", "one", "1B2", "two", "three", "four"} {
		if !strings.Contains(got, piece) {
			t.Errorf("no %s in %+q", piece, got)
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
