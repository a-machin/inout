package pane

import (
	"path/filepath"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func draftPair(t *testing.T, over ...func(*Decision)) (tea.Model, tea.Model, Decision) {
	t.Helper()
	dir := t.TempDir()
	s := panelSnap(append([]func(*Decision){impact("hard-to-undo"), func(d *Decision) { d.Session = "A"; d.Folder = dir }}, over...)...)
	d := s.Overlay.Groups[0].Decisions[0]
	global, _ := inPanel(t, s)
	strip, _ := stripModel(t, Snapshot{Tab: s.Overlay.Groups[0].Tab, Session: "A", Decisions: []Decision{d}})
	return strip, global, d
}

func TestDraftMovesBetweenOpenViews(t *testing.T) {
	strip, global, d := draftPair(t, noPick)
	strip = press(t, strip, "t", "w", "h", "y")
	global, _ = ovPress(t, global, "t", "?")
	if got := global.(OverlayModel).panel.Draft; got != "why?" {
		t.Fatalf("question in global: %q", got)
	}
	strip = stripStep(strip, tea.FocusMsg{})
	if got := strip.(Model).openField(askKey(d)).text(); got != "why?" {
		t.Fatalf("question after return: %q", got)
	}
	global, _ = ovPress(t, global, "esc", "c", "x", "y")
	strip = stripStep(strip, key("enter"))
	strip = press(t, strip, "4", "z")
	global, _ = global.Update(tea.FocusMsg{})
	if got := global.(OverlayModel).panel.Draft; got != "xyz" {
		t.Fatalf("answer after return: %q", got)
	}
	global, _ = ovPress(t, global, "esc", "t")
	if got := global.(OverlayModel).panel.Draft; got != "" {
		t.Fatalf("sent question reappeared: %q", got)
	}
}

func TestDraftConditionAndReasonFollowTheOption(t *testing.T) {
	strip, global, d := draftPair(t)
	global, _ = ovPress(t, global, "1", "c", "a", "b", "enter", "r", "s", "esc")
	strip = press(t, strip, "2", "c")
	if got := strip.(Model).drafts[conditionField(2)+":"+pendingKey(d.Folder, d.ID)]; got != "" {
		t.Fatal("condition from another option")
	}
	strip = press(t, strip, "esc", "1", "enter")
	if box := strip.(Model).dv.box; box == nil || box.kind != "condition" {
		t.Fatal("unfinished condition bypassed")
	}
	strip = press(t, strip, "c", "enter")
	key, ok := strip.(Model).activeField()
	if !ok || strip.(Model).openField(key).text() != "rs" {
		t.Fatalf("missing reason in strip %q", view(strip))
	}
	strip = press(t, strip, "!", "esc")
	global, _ = ovPress(t, global, "1", "c")
	if got := global.(OverlayModel).panel.Draft; got != "abc" {
		t.Fatalf("condition: %q", got)
	}
	global, _ = ovPress(t, global, "enter")
	if got := global.(OverlayModel).panel.Draft; got != "rs!" {
		t.Fatalf("reason: %q", got)
	}
	global, _ = ovPress(t, global, "enter")
	if got, _ := readDrafts(filepath.Join(d.Folder, d.ID+".draft.json")); len(got) != 0 {
		t.Fatalf("sent fields left behind: %v", got)
	}
}

func TestDraftWritersMergeFields(t *testing.T) {
	d := Decision{Folder: t.TempDir(), ID: "d1"}
	var wg sync.WaitGroup
	for _, k := range []string{askKey(d), answerKey(d)} {
		wg.Go(func() { writeDraft(k, "kept", nil) })
	}
	wg.Wait()
	got, ok := readDrafts(filepath.Join(d.Folder, "d1.draft.json"))
	if !ok || got["ask"] != "kept" || got["answer"] != "kept" {
		t.Fatal(got)
	}
}
