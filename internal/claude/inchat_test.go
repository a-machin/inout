package claude

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAsksInChat(t *testing.T) {
	for name, tc := range map[string]struct{ reply, want string }{
		"nothing":                      {"The tests pass.", ""},
		"empty":                        {"", ""},
		"the last sentence":            {"The tests pass. Which port should it use?", "Which port should it use?"},
		"in bold":                      {"All done.\n\n**Which port should it use?**", "Which port should it use?"},
		"in quotes":                    {"It asks (\"Which port?\")", "It asks (\"Which port?"},
		"answered straight after":      {"Why did it fail? Because the file was gone.", ""},
		"further up, and for the user": {"Should I drop the old table? Nothing reads it now.", "Should I drop the old table?"},
		"after a list mark":            {"- Do you want the short one? It's quicker.\n- The rest is done.", "Do you want the short one?"},
		"in a quote":                   {"> Would you prefer blue? Say so.", "Would you prefer blue?"},
		"two in a list":                {"Before I start:\n1. Which port?\n2) **Which host?**\n\nThe rest is clear.", "Which port?"},
		"one in a list":                {"I looked at:\n- why is it slow?\n- the cache.\n\nBoth are fixed.", ""},
		"an offer to carry on":         {"That's step one. Shall I carry on?", ""},
		"an offer with a little more":  {"Done. Want me to continue with step two?", ""},
		"an offer of something":        {"Done. Want me to push it to the test server?", "Want me to push it to the test server?"},
		"an offer further up":          {"Should I proceed? I have what I need.", ""},
		"an offer that names code":     {"Done. Shall I go ahead and delete `users`, `orders`?", "Shall I go ahead and delete `users`, `orders`?"},
		"more after the code":          {"Should I proceed with dropping `users` now?", "Should I proceed with dropping `users` now?"},
		"carrying on with code":        {"Shall I carry on with `users`?", ""},
		"a question in code":           {"It prints `Should I water the beans?` when it's dry.", ""},
		"a question in code, last":     {"The last line is `Is it dry?`", ""},
		"in a code block":              {"Run this:\n```\n- really?\n- sure?\n```", ""},
		"in a code block left open":    {"Run this:\n```\nshould I stay?", ""},
		"in code":                      {"The pattern is `colou?`", ""},
		"after code":                   {"Is it `main` or `dev`?", "Is it `main` or `dev`?"},
		"starting with code":           {"Two names. `main` or `dev`?", "`main` or `dev`?"},
		"code after the question":      {"Is this it?\n```\nmake\n```", "Is this it?"},
		"code before the question":     {"Done. This runs it:\n```\nmake\n```\nWhich folder?", "This runs it:\n \nWhich folder?"},
		"an address":                   {"It's at example.com/a?b=c now.", ""},
		"after two lines":              {"Which one?\n\nThe first is quicker.", ""},
	} {
		if got := AsksInChat(tc.reply); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func stopWith(t *testing.T, reply string) Event {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"hook_event_name": "Stop", "session_id": "s1", "prompt_id": "p1", "last_assistant_message": reply})
	e, err := ParseEvent(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAStopSaysWhatItsReplyAsks(t *testing.T) {
	long := strings.Repeat("word ", 4000)
	e := stopWith(t, long+"end. Which port?")
	if e.InChat == nil || e.InChat.Question != "Which port?" || e.InChat.Prompt != "p1" || e.InChat.Key == "" {
		t.Fatalf("a question at the end of a long reply: %+v", e.InChat)
	}
	if !strings.HasSuffix(e.InChat.End, "end. Which port?") || len(e.InChat.End) != 4000 {
		t.Errorf("the end kept is %d characters: ...%q", len(e.InChat.End), e.InChat.End[len(e.InChat.End)-20:])
	}
	if e := stopWith(t, "All done."); e.InChat != nil {
		t.Errorf("a reply that asks nothing: %+v", e.InChat)
	}
	if e := stopWith(t, ""); e.InChat != nil {
		t.Errorf("a turn that ended with no text: %+v", e.InChat)
	}
	if stopWith(t, "Which one?").InChat.Key == stopWith(t, "Which two?").InChat.Key {
		t.Error("two replies have the same key")
	}
}
