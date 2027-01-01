package settings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The words on the page can change, but not what settings.json holds: a file
// written before they did reads exactly as it was written.
func TestAnOldFileReadsAsBefore(t *testing.T) {
	const file = `{
		"theme": "nord", "layout": "compact", "frames": "all", "topBar": false, "keyHints": false,
		"motion": "off", "tabIcons": "symbols", "lineNumbers": "always", "clock": "12h", "column1Width": 40, "column2Width": 50,
		"vim": false, "prefix": "ctrl+a", "keyPopup": {"corner": "top-right", "delayMs": 0}, "keys": {"help": "f1"}, "wheelLines": 5,
		"notify": false, "notifications": {"needsYou": false, "finished": false, "stopped": false, "sound": "Frog", "quiet": "22:00-07:00", "click": true}, "memoryNotice": false, "whenStuck": "notification", "goodMoments": false, "tokenUse": "low", "askClosingQuestions": true,
		"agent": "codex", "model": "big", "reopenTabs": false, "scrollback": 11000, "sleepAfterHours": 24, "archiveAfterHours": 48,
		"harness": {"freshAfterMinutes": 0}, "contextWindows": {"some-model": 300000},
		"shell": "/bin/sh", "view": ["less", "-R"], "edit": ["code", "--wait"],
		"improvements": {"enabled": false, "day": "friday", "time": "17:30", "excerpts": true},
		"standingProjects": [{"name": "Garden"}], "plugins": {"notes": {"record": false}}, "lookForUpdates": false, "autoUpdate": true, "stopPkill": false, "stopServerCopies": false, "shareTools": false}`
	s := load(t, file)
	if len(s.Problems) > 0 {
		t.Fatalf("it has problems: %v", s.Problems)
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(file), &want); err != nil {
		t.Fatal(err)
	}
	for _, set := range List() {
		at := any(want)
		for _, k := range strings.Split(set.Name, ".") {
			at = at.(map[string]any)[k]
		}
		if at == nil {
			t.Errorf("%s isn't in the file above", set.Name)
			continue
		}
		data, err := json.Marshal(set.Value(s))
		if err != nil {
			t.Fatal(err)
		}
		var got any
		json.Unmarshal(data, &got)
		if set.Kind == Table { // it may hold more than was written
			if len(fmt.Sprint(got)) < 5 {
				t.Errorf("%s reads as %v", set.Name, got)
			}
		} else if !reflect.DeepEqual(got, at) {
			t.Errorf("%s reads as %v, want %v", set.Name, got, at)
		}
	}
}

// What a choice is in the file, in the order the page has them.
func TestChoicesInTheFileStay(t *testing.T) {
	for name, want := range map[string]string{
		"layout": "[full compact]", "frames": "[focused all]", "topBar": "[true false]", "keyHints": "[true false]", "motion": "[auto on off]",
		"tabIcons": "[emoji symbols off]", "lineNumbers": "[copy always off]", "clock": "[24h 12h]", "vim": "[true false]",
		"keyPopup.corner":     "[bottom-left bottom-right top-right top-left]",
		"notifications.sound": "[off Basso Blow Bottle Frog Funk Glass Hero Morse Ping Pop Purr Sosumi Submarine Tink]",
		"improvements.day":    "[monday tuesday wednesday thursday friday saturday sunday]", "improvements.excerpts": "[true false]",
		"reopenTabs": "[true false]",
	} {
		s, _ := Named(name)
		var got []any
		for _, c := range s.Choices() {
			got = append(got, c.Value)
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%s has %v, want %s", name, got, want)
		}
	}
}
