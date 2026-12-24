package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// Whatever row is gone into, its name and what it does are whole, in a big
// window and a small one, and it says what's in use. In the list its name is.
func wantWholeRows(t *testing.T, h *harness) {
	t.Helper()
	p := h.m.settingsPage
	squash := strings.NewReplacer("\n", "", " ", "")
	for _, r := range p.rows {
		h.m.placeGroup(groupOf(r))
		h.m.placeSelect(r.id())
		if value := strings.TrimSpace(h.m.placeValue(r)); value == "none" || value == "" && r.kind != rowOpens && r.kind != rowReset && r.kind != rowChange {
			t.Errorf("%q shows as %q", r.label, value)
		}
		if name, _ := placeCells(r, h.m.placeListValue(r), h.m.placeLayout().list.W); name != r.label && r.project == "" {
			t.Errorf("%dx%d: %q is cut to %q in the list", h.m.w, h.m.h, r.label, name)
		}
		// A form has that room once it's gone into in a small window, so what's
		// said is read before.
		f, ok := h.m.editorNow().(placeFills)
		p.inside = !(ok && f.Fills())
		l := h.m.placeLayout()
		text := ""
		for i, line := range h.m.placeDetail(l).lines {
			if i < l.detail.H {
				text += ansi.Strip(line.text) + "\n"
			}
		}
		if got := squash.Replace(text); !strings.Contains(got, squash.Replace(r.label)) || !strings.Contains(got, squash.Replace(r.about)) {
			t.Errorf("%dx%d: what %q does is cut:\n%s", h.m.w, h.m.h, r.label, text)
		}
		p.drop()
	}
}

func TestSettingsCutNothing(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
		h, _ := settingsPageHarness(t, `{"sleepAfterHours": 24}`)
		h.update(size)
		wantWholeRows(t, h)
	}
}

func TestProjectSettingsCutNothing(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
		for _, set := range [][]settings.Value{
			{own("agent", "codex"), ofMain("sleepAfterHours", float64(24)), ofMain("notify", false)},
			{own("notify", false), own("sleepAfterHours", float64(24)), own("model", "opus"), ofMain("agent", "codex")},
		} {
			h := projectPage(t, set...)
			h.update(size)
			wantWholeRows(t, h)
		}
	}
}

// In a small window's list, what a setting is now and its default show under
// it however many choices it has and however long its description.
func TestASmallWindowShowsWhatItIsNow(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"notifications": {"sound": "Sosumi"}}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, r := range h.m.settingsPage.rows {
		if r.project != "" || r.kind == rowOpens {
			continue
		}
		h.m.placeGroup(groupOf(r))
		h.m.placeSelect(r.id())
		l := h.m.placeLayout()
		text := ""
		for i, line := range h.m.placeDetail(l).lines {
			if i < l.detail.H {
				text += ansi.Strip(line.text) + "\n"
			}
		}
		if h.m.editor(r.project, r.key) != nil {
			// An editor draws under that, so its setting's own line has the value.
			label, value := strings.Fields(r.label), strings.Fields(h.m.placeValue(r))
			if !slices.ContainsFunc(strings.Split(h.plain(), "\n"), func(line string) bool {
				return strings.Contains(strings.Join(strings.Fields(line), " "), strings.Join(append(label, value...), " "))
			}) {
				t.Errorf("no line has %s, now %q", r.label, value)
			}
			continue
		}
		if !strings.Contains(text, h.m.placeValue(r)) || r.usual != "" && !strings.Contains(text, "Default") {
			t.Errorf("under %s:\n%s", r.label, text)
		}
	}
	goToRow(t, h, "Notification sound")
	wantSaid(t, "the sound", foot(t, h), "◉ Sosumi · 14 others, ⏎ to see them", "Use default")
	h.press("enter")
	wantSaid(t, "gone into", foot(t, h), "○ Basso", "○ Tink", "◉ Sosumi")
}

// A plugin's settings that it doesn't declare have rows, and those it does
// aren't there twice.
func TestExtraPluginSettingsHaveRows(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{"plugins": {"notes": {"recordModel": "sonnet"}, "garden": {"beds": 3}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	wantSaid(t, "the row", pageRow(t, h, "beds"), hiddenText)
	n := 0
	for _, r := range h.m.settingsPage.rows {
		if strings.HasSuffix(r.fileKey(), "recordModel") || strings.HasSuffix(r.item, "recordModel") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a declared one has %d rows", n)
	}
}

// A project's page speaks of that project, not of projects in general.
func TestProjectPageAgentAndModelAreItsOwn(t *testing.T) {
	h := projectPage(t)
	for _, label := range []string{"Agent for new sessions", "Model for new sessions"} {
		goToRow(t, h, label)
		wantSaid(t, label, foot(t, h), "this project's new sessions")
	}
	goToRow(t, h, "Desktop notifications")
	wantSaid(t, "notifications", foot(t, h), "this project's sessions")
}

// Someone typing ping wants less of one kind before none at all.
func TestPingHasTheKindsBeforeAllOfThem(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	typeText(h, "ping")
	p := h.m.settingsPage
	var keys []string
	for _, l := range p.list {
		if l.row >= 0 {
			keys = append(keys, p.rows[l.row].key)
		}
	}
	got := strings.Join(keys, " ")
	all := strings.Index(got+" ", "notify ")
	for _, kind := range []string{"notifications.needsYou", "notifications.finished", "notifications.stopped"} {
		if at := strings.Index(got, kind); at < 0 || at > all {
			t.Errorf("ping lists %s", got)
		}
	}
	h.press("ctrl+u")
	typeText(h, "desktop")
	if r := h.m.rowNow(); r.key != "notify" {
		t.Errorf("desktop is on %s", r.key)
	}
}
