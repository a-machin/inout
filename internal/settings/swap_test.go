package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestRawValue(t *testing.T) {
	p := write(t, `{"vim":true,"theme":"nord","keyPopup":{"delayMs":300},"plugins":{"notes":{"askHours":4}},"view":null}`)
	for name, want := range map[string]string{
		"theme": `"nord"`, "keyPopup.delayMs": "300", "plugins.notes.askHours": "4", "view": "", "shell": "", "keyPopup.corner": "",
	} {
		if got, err := RawValue(p, name); err != nil || string(got) != want {
			t.Errorf("%s is %q, %v, not %q", name, got, err, want)
		}
	}
	if got, err := RawValue(filepath.Join(t.TempDir(), "none.json"), "vim"); err != nil || got != nil {
		t.Errorf("with no file it's %q, %v", got, err)
	}
}

func TestSwapPutsValuesBackInOneWrite(t *testing.T) {
	p := write(t, `{"zeta":1,"theme":"nord","vim":true}`)
	err := Swap(p, []Move{{"theme", raw(`"nord"`), raw(`"dark"`)}, {"vim", raw("true"), nil}, {"shell", nil, raw(`["zsh"]`)}}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := "{\n  \"zeta\": 1,\n  \"theme\": \"dark\",\n  \"shell\": [\n    \"zsh\"\n  ]\n}\n"
	if string(got) != want {
		t.Errorf("the file is %s", got)
	}
}

func TestSwapLeavesAFileThatMovedOn(t *testing.T) {
	text := `{"theme":"mine","vim":true}`
	p := write(t, text)
	err := Swap(p, []Move{{"vim", raw("true"), raw("false")}, {"theme", raw(`"nord"`), raw(`"dark"`)}}, func() error { return nil })
	var moved *MovedOn
	if !errors.As(err, &moved) || moved.Name != "theme" || string(moved.Now) != `"mine"` {
		t.Fatalf("the error is %#v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != text {
		t.Errorf("the file is %s", got)
	}
}

func TestSwapReadsSpacingAsTheSameValue(t *testing.T) {
	p := write(t, `{"shell":[ "zsh",  "-l" ]}`)
	if err := Swap(p, []Move{{"shell", raw(`["zsh","-l"]`), nil}}, func() error { return nil }); err != nil {
		t.Error(err)
	}
}

func TestPutSaysWhatItMoved(t *testing.T) {
	p := write(t, `{"theme":"nord","vim":true}`)
	made, err := Put(p, []Move{{Name: "theme", To: raw(`"dark"`)}, {Name: "vim", To: raw("true")}, {Name: "shell"}}, func([]Move) error { return nil })
	if err != nil || len(made) != 1 || made[0].Name != "theme" || string(made[0].From) != `"nord"` {
		t.Errorf("%+v, %v", made, err)
	}
	before, _ := os.Stat(p)
	if made, err := Put(p, []Move{{Name: "vim", To: raw("true")}}, func([]Move) error { return nil }); err != nil || made != nil {
		t.Errorf("with nothing to change: %+v, %v", made, err)
	}
	if after, _ := os.Stat(p); !os.SameFile(before, after) {
		t.Error("the file was written again")
	}
}

// What the file's reader passes over isn't a value here either.
func TestRawValueReadsAsTheReaderDoes(t *testing.T) {
	p := write(t, `{"vim":true,"vim":null,"keyPopup.delayMs":300}`)
	if got, _ := RawValue(p, "vim"); string(got) != "true" {
		t.Errorf("with a null after it, vim is %q", got)
	}
	if got, _ := RawValue(p, "keyPopup.delayMs"); got != nil {
		t.Errorf("a key with a dot in it counts: %s", got)
	}
}

func TestSameValueTellsLongNumbersApart(t *testing.T) {
	if SameValue(raw("1234567890123456780"), raw("1234567890123456781")) {
		t.Error("two different numbers are the same")
	}
}

// Every change to a file waits for the one before, from any program.
func TestWritersOfOneFileLoseNothing(t *testing.T) {
	p := write(t, `{}`)
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			if err := Set(p, fmt.Sprintf("plugins.tally.n%d", i), i); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := range 30 {
		if got, _ := RawValue(p, fmt.Sprintf("plugins.tally.n%d", i)); string(got) != fmt.Sprint(i) {
			t.Errorf("n%d is %q", i, got)
		}
	}
}

// A save doesn't wait for ever for another, and what its lock is on goes back
// when that one ends.
func TestASaveGivesUpWaiting(t *testing.T) {
	was := lockWait
	t.Cleanup(func() { lockWait = was })
	lockWait = 50 * time.Millisecond
	p := write(t, `{}`)
	other, err := os.Open(filepath.Dir(p))
	if err != nil {
		t.Fatal(err)
	}
	if err := Lock(other); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "vim", true); err == nil || !strings.Contains(err.Error(), "still saving settings") {
		t.Errorf("while it's locked: %v", err)
	}
	other.Close()
	if err := Set(p, "vim", true); err != nil {
		t.Errorf("once it's free: %v", err)
	}
}

func TestPutWritesThroughALink(t *testing.T) {
	real := write(t, `{"vim":true}`)
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Put(link, []Move{{Name: "vim", To: raw("false")}}, func([]Move) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	if got, _ := RawValue(real, "vim"); string(got) != "false" {
		t.Errorf("the real file has %s", got)
	}
}
