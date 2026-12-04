package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// pinTabs is a Tabs whose view program is tail -f, which shows a file and
// keeps running, so a pin's float stays open.
func pinTabs(t *testing.T) *Tabs {
	t.Helper()
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, View: []string{"/usr/bin/tail", "-f"}, ReopenTabs: true})
	t.Cleanup(ts.CloseAll)
	return ts
}

// savedRecord is tab id's record in tabs.json, once a save has it.
func savedRecord(t *testing.T, id string, ok func(store.TabRecord) bool) store.TabRecord {
	t.Helper()
	var got store.TabRecord
	eventually(t, 5*time.Second, "the saved record", func() bool {
		for _, r := range saved(t) {
			if r.ID == id && ok(r) {
				got = r
				return true
			}
		}
		return false
	})
	return got
}

func TestAddPinSavedOnOwner(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	f, err := ts.NewFloat(owner.Record.ID, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	text := "\n  first \x1b[31mred\x1b[0m line\x00\nsecond\nthird\n"
	if err := ts.AddPin(f.Record.ID, text); err != nil {
		t.Fatal(err)
	}
	if pins := ts.Get(f.Record.ID).Record.Pins; len(pins) != 0 {
		t.Fatalf("the float has pins %+v; they belong to its owner", pins)
	}
	rec := savedRecord(t, owner.Record.ID, func(r store.TabRecord) bool { return len(r.Pins) == 1 })
	p := rec.Pins[0]
	if p.Text != text || p.ID == "" || p.At == 0 || p.First != "first red line" || p.Lines != 3 {
		t.Fatalf("saved pin %+v", p)
	}
	infos := newServer(ts, "").tabsMessage(ts.List()).Tabs
	for _, info := range infos {
		if info.ID != owner.Record.ID {
			continue
		}
		want := []protocol.PinInfo{{ID: p.ID, First: "first red line", Lines: 3, At: p.At}}
		if !slices.Equal(info.Pins, want) {
			t.Fatalf("tab info pins %+v, want %+v", info.Pins, want)
		}
		return
	}
	t.Fatal("no tab info for the owner")
}

func TestPinRefusesBlankAndHuge(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	for _, text := range []string{"", "  \n\t\n", strings.Repeat("x", 1<<20+1)} {
		if err := ts.AddPin(owner.Record.ID, text); err == nil {
			t.Fatalf("a pin of %d bytes was taken", len(text))
		}
	}
	if err := ts.AddPin(owner.Record.ID, strings.Repeat("x", 1<<20)); err != nil {
		t.Fatalf("a pin of exactly 1 MB: %v", err)
	}
	if err := ts.AddPin("nosuchtab", "text"); err == nil {
		t.Fatal("a pin on no tab was taken")
	}
	if n := len(ts.Get(owner.Record.ID).Record.Pins); n != 1 {
		t.Fatalf("%d pins, want 1", n)
	}
}

// A tab holds at most 100 pins; the next is refused with how to make room.
func TestPinCap(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	for i := range maxPins {
		if err := ts.AddPin(owner.Record.ID, "pin"); err != nil {
			t.Fatalf("pin %d: %v", i+1, err)
		}
	}
	err := ts.AddPin(owner.Record.ID, "one too many")
	if want := "this tab has 100 pins already; delete some with d in the pins list"; err == nil || err.Error() != want {
		t.Fatalf("the 101st pin: %v, want %q", err, want)
	}
	if n := len(ts.Get(owner.Record.ID).Record.Pins); n != 100 {
		t.Fatalf("%d pins, want 100", n)
	}
}

// Tab info takes a pin's first line and line count from the pin as made,
// and works them out for a pin saved before they were kept.
func TestPinInfosUseStoredSummary(t *testing.T) {
	got := pinInfos([]store.Pin{
		{ID: "a", Text: "text\nas typed", At: 1, First: "kept first", Lines: 7},
		{ID: "b", Text: "\n older\npin\n\n", At: 2},
	})
	want := []protocol.PinInfo{{ID: "a", First: "kept first", Lines: 7, At: 1}, {ID: "b", First: "older", Lines: 2, At: 2}}
	if !slices.Equal(got, want) {
		t.Fatalf("pinInfos = %+v, want %+v", got, want)
	}
}

func TestRemovePin(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ts.AddPin(owner.Record.ID, "one")
	ts.AddPin(owner.Record.ID, "two")
	pins := ts.Get(owner.Record.ID).Record.Pins
	ts.RemovePin(owner.Record.ID, pins[0].ID)
	ts.RemovePin(owner.Record.ID, "nosuchpin")
	if got := ts.Get(owner.Record.ID).Record.Pins; len(got) != 1 || got[0].Text != "two" {
		t.Fatalf("pins %+v, want only two", got)
	}
	savedRecord(t, owner.Record.ID, func(r store.TabRecord) bool { return len(r.Pins) == 1 })
}

func TestOpenPinOnce(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	text := "a long first line of the pin, well over thirty characters\nmore\n"
	ts.AddPin(owner.Record.ID, text)
	pin := ts.Get(owner.Record.ID).Record.Pins[0].ID

	f, err := ts.OpenPin(owner.Record.ID, pin)
	if err != nil {
		t.Fatal(err)
	}
	r := f.Record
	file := pinFile(pin)
	if r.FloatOf != owner.Record.ID || r.Pin != pin || r.Kind != "command" || !slices.Equal(r.Argv, []string{"/usr/bin/tail", "-f", file}) {
		t.Fatalf("pin float %+v", r)
	}
	if want := "a long first line of the pin,"; r.Name != want {
		t.Fatalf("named %q, want %q", r.Name, want)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != text {
		t.Fatalf("pin file has %q, %v", got, err)
	}
	again, err := ts.OpenPin(owner.Record.ID, pin)
	if err != nil || again.Record.ID != r.ID {
		t.Fatalf("opening it again gave %v, %v; want the same float", again, err)
	}
	if n := len(floatsOf(ts)); n != 1 {
		t.Fatalf("%d floats, want 1", n)
	}
	if _, err := ts.OpenPin(owner.Record.ID, "nosuchpin"); err == nil {
		t.Fatal("a float for no pin was made")
	}

	ts.Close(r.ID)
	eventually(t, 5*time.Second, "the pin's float to go", func() bool { return ts.Get(r.ID) == nil })
	eventually(t, 5*time.Second, "the pin's file to go", func() bool {
		_, err := os.Stat(file)
		return os.IsNotExist(err)
	})
	if n := len(ts.Get(owner.Record.ID).Record.Pins); n != 1 {
		t.Fatalf("closing the float took the pin: %d left", n)
	}
}

// A pin's float comes back after a restart when its holder has gone (the
// Mac restarted), as long as its file is still there; without the file it
// is dropped.
func TestPinFloatAfterRestart(t *testing.T) {
	dir := setup(t)
	view := []string{"/usr/bin/tail", "-f"}
	if err := os.MkdirAll(filepath.Dir(pinFile("00000000000000a1")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pinFile("00000000000000a1"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{
		{ID: "o1", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Order: 0,
			Pins: []store.Pin{{ID: "00000000000000a1", Text: "kept", At: 1}, {ID: "00000000000000a2", Text: "lost", At: 2}}},
		{ID: "f1", Kind: "command", Cwd: dir, Argv: append(slices.Clone(view), pinFile("00000000000000a1")), Name: "kept", Renamed: true,
			FloatOf: "o1", Pin: "00000000000000a1", Order: 1},
		{ID: "f2", Kind: "command", Cwd: dir, Argv: append(slices.Clone(view), pinFile("00000000000000a2")), Name: "lost", Renamed: true,
			FloatOf: "o1", Pin: "00000000000000a2", Order: 2},
	}
	ts := pinTabs(t)
	Start(ts, recs)
	back := ts.Get("f1")
	if back == nil || back.Record.Kind != "command" || back.Record.Pin != "00000000000000a1" || !slices.Equal(back.Record.Argv, recs[1].Argv) {
		t.Fatalf("the kept pin's float after Start: %+v", back)
	}
	if ts.Get("f2") != nil {
		t.Fatal("the pin's float whose file went came back")
	}
	if n := len(ts.Get("o1").Record.Pins); n != 2 {
		t.Fatalf("the owner has %d pins after Start, want 2", n)
	}
}

// A pin id that isn't one newID makes (from a hand-edited tabs.json, say)
// never names a file: its float isn't brought back, and closing it removes
// nothing.
func TestPinIDMustBeOurs(t *testing.T) {
	dir := setup(t)
	view := []string{"/usr/bin/tail", "-f"}
	victim := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, err := filepath.Rel(filepath.Dir(pinFile("x")), strings.TrimSuffix(victim, ".txt"))
	if err != nil {
		t.Fatal(err)
	}
	if pinFile(bad) != victim {
		t.Fatalf("the test's bad id %q doesn't reach the victim: %s", bad, pinFile(bad))
	}
	recs := []store.TabRecord{
		{ID: "o1", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Order: 0},
		{ID: "f1", Kind: "command", Cwd: dir, Argv: append(slices.Clone(view), victim), Name: "bad", Renamed: true,
			FloatOf: "o1", Pin: bad, Order: 1},
	}
	ts := pinTabs(t)
	Start(ts, recs)
	if ts.Get("f1") != nil {
		t.Fatal("a float whose pin id isn't ours came back")
	}
	removePinFile(store.TabRecord{Pin: bad})
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("a bad pin id removed a file outside pins: %v", err)
	}
	for id, want := range map[string]bool{newID(): true, "": false, "p1": false, "00000000000000A1": false, "0000000000000a1": false, bad: false} {
		if got := validPinID(id); got != want {
			t.Errorf("validPinID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestPinOverTheProtocol(t *testing.T) {
	setup(t)
	ts := pinTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	owner, _ := ts.New("command", os.TempDir(), "", []string{"sleep", "60"})
	id := owner.Record.ID
	c := pipeClient(t, srv)
	c.hello()

	c.send(protocol.Message{Type: protocol.TypePin, Tab: id, Text: "pinned\ntext"})
	var pin string
	c.next("tabs with the pin", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.ID == id && len(tab.Pins) == 1 {
				pin = tab.Pins[0].ID
			}
		}
		return m.Type == protocol.TypeTabs && pin != ""
	})

	c.send(protocol.Message{Type: protocol.TypeNew, FloatOf: id, Pin: pin, Another: true})
	c.next("tabs with the pin's float", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.FloatOf == id && tab.Pin == pin {
				return true
			}
		}
		return false
	})

	c.send(protocol.Message{Type: protocol.TypePin, Tab: id, Text: "   "})
	if m := c.next("an error", isType(protocol.TypeError)); !strings.Contains(m.Text, "nothing to pin") {
		t.Fatalf("error %q", m.Text)
	}

	c.send(protocol.Message{Type: protocol.TypeUnpin, Tab: id, Pin: pin})
	c.next("tabs without the pin", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.ID == id {
				return len(tab.Pins) == 0
			}
		}
		return false
	})
}
