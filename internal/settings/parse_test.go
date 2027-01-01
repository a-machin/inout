package settings

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestParseTakesWhatAnAgentGives(t *testing.T) {
	for _, tc := range []struct{ name, text, as, want string }{
		{"vim", "on", "vim", "true"},
		{"VIM", "false", "vim", "false"},
		{"scrollback", " 5000 ", "scrollback", "5000"},
		{"theme", "nord", "theme", `"nord"`},
		{"theme", `{"light": "paper", "dark": "nord"}`, "theme", `{"light":"paper","dark":"nord"}`},
		{"edit", `["nvim", "-R"]`, "edit", `["nvim","-R"]`},
		{"keys", `{"new-tab": "ctrl+n"}`, "keys", `{"new-tab":"ctrl+n"}`},
		{"model", "5", "model", `"5"`},
		{"notifications.quiet", "22:00-07:00", "notifications.quiet", `"22:00-07:00"`},
		{"plugins.tally", `{"limit": 3}`, "plugins.tally", `{"limit":3}`},
		{"plugins.tally.limit", "3", "plugins.tally.limit", "3"},
		{"plugins.tally.word", "hello there", "plugins.tally.word", `"hello there"`},
	} {
		as, raw, err := Parse(tc.name, tc.text, nil)
		if err != nil || as != tc.as || !SameValue(raw, []byte(tc.want)) {
			t.Errorf("%s %q: %s, %s, %v", tc.name, tc.text, as, raw, err)
		}
	}
	for _, tc := range []struct{ name, text, want string }{
		{"vim", "maybe", "true or false"},
		{"scrollback", "lots", "whole number"},
		{"scrollback", "1", "has to be"},
		{"layout", "sideways", "layout"},
		{"edit", "nvim", "list of words"},
		{"thme", "nord", "did you mean theme"},
		{"keys.new-tab", "ctrl+n", "changed as a whole"},
		{"plugins.", "1", "changed as a whole"},
		{"notifications.quiet", "late", "24-hour"},
	} {
		if _, raw, err := Parse(tc.name, tc.text, nil); err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "is used") {
			t.Errorf("%s %q gave %s, %v, want %q", tc.name, tc.text, raw, err, tc.want)
		}
	}
}

// asksFirst and atOnce are every setting, each in one of them. A new one asks
// until it's in atOnce (parse.go), and this fails until it's here too: it goes in
// asksFirst when it stops agents doing something, starts a program, lets an agent
// do more, sends more to a model, or could leave the user without their keys.
var (
	asksFirst = []string{"notifications.click", "prefix", "keys", "agent", "shell", "view", "edit", "improvements.enabled", "improvements.excerpts", "lookForUpdates", "autoUpdate", "stopPkill", "stopServerCopies", "shareTools", "standingProjects", "plugins",
		"tokenUse", "askClosingQuestions", "whenStuck"}
	needntAsk = []string{"theme", "layout", "frames", "topBar", "keyHints", "motion", "tabIcons", "lineNumbers", "clock", "column1Width", "column2Width",
		"vim", "keyPopup.corner", "keyPopup.delayMs", "wheelLines",
		"notify", "notifications.needsYou", "notifications.finished", "notifications.stopped", "notifications.sound", "notifications.quiet", "memoryNotice", "goodMoments",
		"model", "reopenTabs", "scrollback", "sleepAfterHours", "archiveAfterHours", "harness.freshAfterMinutes", "contextWindows",
		"improvements.day", "improvements.time"}
	// Nothing in a project's own settings asks, so a new one has to be fit for that.
	projectsNeednt = []string{"about", "colour", "agent", "model", "notify", "sleepAfterHours", "archiveAfterHours",
		"weekBudget", "weekBudgetStop", // raising or clearing weekBudget asks, by what it was (the server's budget.go)
		"whenStuck"} // the server asks about this one every time (decides.go)
)

func TestEverySettingAsksFirstOrIsSaidNotTo(t *testing.T) {
	sorted := func(what string, list []Setting, names []string) {
		t.Helper()
		for _, s := range list {
			if n := count(names, s.Name); n != 1 {
				t.Errorf("%s %s is in the lists above %d times: say whether an agent's change to it asks the user first", what, s.Name, n)
			}
		}
		for _, name := range names {
			if !slices.ContainsFunc(list, func(s Setting) bool { return s.Name == name }) {
				t.Errorf("there's no %s %s", what, name)
			}
		}
	}
	sorted("setting", List(), slices.Concat(asksFirst, needntAsk))
	sorted("project's setting", ProjectList(), projectsNeednt)
	for _, s := range List() {
		if want := slices.Contains(asksFirst, s.Name); AsksFirst(s.Name, nil) != want {
			t.Errorf("%s asks: %v", s.Name, !want)
		}
		if s.Runs && !AsksFirst(s.Name, nil) {
			t.Errorf("%s starts a program and doesn't ask", s.Name)
		}
	}
	for _, name := range []string{"Edit", "STOPPKILL", "plugins.tally.n", "aNewSetting"} {
		if !AsksFirst(name, nil) {
			t.Errorf("%s doesn't ask", name)
		}
	}
}

func count(names []string, name string) (n int) {
	for _, had := range names {
		if had == name {
			n++
		}
	}
	return n
}

// Spending less is an agent's to choose, and spending more is the user's: an
// undo or a loaded setup back to high is asked about too.
func TestOnlyMoreTokenUseAsksFirst(t *testing.T) {
	for raw, want := range map[string]bool{`"low"`: false, `"high"`: true, ``: true, `null`: true, `"lots"`: true} {
		if got := AsksFirst("tokenUse", json.RawMessage(raw)); got != want {
			t.Errorf("tokenUse to %q asks: %v, want %v", raw, got, want)
		}
	}
}

// Somebody who set it and mistyped may have meant to save tokens.
func TestTokenUseThatIsntUnderstoodIsLowAtStart(t *testing.T) {
	for text, want := range map[string]string{`{}`: "high", `{"tokenUse": "low"}`: "low", `{"tokenUse": "Low"}`: "low", `{"tokenUse": "HIGH"}`: "high", `{"tokenUse": "lwo"}`: "low", `{"tokenUse": 3}`: "low"} {
		if got := load(t, text).TokenUse; got != want {
			t.Errorf("%s gives %q, want %q", text, got, want)
		}
	}
}
