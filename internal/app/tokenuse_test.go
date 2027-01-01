package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
)

// onLow has h's window on low token use.
func onLow(h *harness) {
	s := h.m.set
	s.TokenUse = "low"
	h.m.applySettings(s)
}

// With an older summary the block says when it's from and why it's no newer,
// with none it says it's off, and an agent's own record is as it was.
func TestBlockSaysSummariesAreOff(t *testing.T) {
	facts := func(f func(*protocol.TabInfo)) sessionFacts {
		out := drawing()
		out.SummariesOff = true
		out.Tab = withTab(out.Tab, f)
		return out
	}
	older := facts(func(t *protocol.TabInfo) {
		t.Record, t.Auto = nil, &protocol.SessionRecord{Summary: "The box work", UpdatedAt: clock}
	})
	none := facts(func(t *protocol.TabInfo) { t.Record, t.Auto, t.LastPrompt = nil, nil, "" })
	own := facts(func(*protocol.TabInfo) {})
	text := func(f sessionFacts) string { return strings.Join(lineTexts(f, 60), "\n") }
	if got := text(older); !strings.Contains(got, "The box work") || !strings.Contains(got, "Not updated: token use is low") {
		t.Errorf("with an older summary:\n%s", got)
	}
	long := facts(func(t *protocol.TabInfo) {
		t.Record, t.Auto = nil, &protocol.SessionRecord{Summary: strings.Repeat("The box work goes on. ", 20), UpdatedAt: clock}
	})
	if got := text(long); !strings.Contains(got, "Not updated: token use is low") {
		t.Errorf("with a summary that fills its rows:\n%s", got)
	}
	if got := text(none); !strings.Contains(got, "Summary off: token use is low") || strings.Contains(got, "No summary yet") {
		t.Errorf("with none:\n%s", got)
	}
	if got := text(own); strings.Contains(got, "token use") {
		t.Errorf("with the agent's own:\n%s", got)
	}
	none.SummariesOff = false
	if got := text(none); strings.Contains(got, "token use") || !strings.Contains(got, "No summary yet") {
		t.Errorf("on high:\n%s", got)
	}
}

func TestSummariesTurnedOffByHandArentTokenUses(t *testing.T) {
	s := settings.Settings{TokenUse: "low"}
	if !summariesOff(s) {
		t.Error("low doesn't stop them")
	}
	s.Plugins = map[string]json.RawMessage{"notes": json.RawMessage(`{"record": false}`)}
	if summariesOff(s) {
		t.Error("the user's own choice is put down to token use")
	}
	if summariesOff(settings.Settings{TokenUse: "high"}) {
		t.Error("high stops them")
	}
}

// Clicking where it says so opens Settings on the setting.
func TestOffOpensTheSetting(t *testing.T) {
	h := sessionWindow(t, "k", autoTab())
	onLow(h)
	h.m.Focus(BlockSession)
	clickSession(h, "Not updated")
	if !h.m.placeShowing() {
		t.Fatal("Settings didn't open")
	}
	if r, ok := h.m.settingsPage.row(); !ok || r.key != tokenUseSetting {
		t.Errorf("it opened on %q", r.key)
	}
}

// The record says it's off, and r asks for one.
func TestRecordSummarisesOnce(t *testing.T) {
	h := recordWindow(t, "k", autoTab())
	onLow(h)
	h.m.plugins.Commands = append(h.m.plugins.Commands, protocol.PluginCommand{ID: refreshCommand, Plugin: "notes"})
	h.m.OpenRecord("k")
	if got := recordWords(h); !strings.Contains(got, "token use is low. r summarises it once.") {
		t.Fatalf("the record says:\n%s", got)
	}
	h.srv.take()
	h.press("r")
	if m := h.srv.last(t, protocol.TypeCommand); m.Name != refreshCommand || m.Tab != "k" {
		t.Errorf("r sent %+v", m)
	}
}

func TestOwnUseInWords(t *testing.T) {
	if got := ownUse(spend.Mean{}); got != "" {
		t.Errorf("with no full day: %q", got)
	}
	got := ownUse(spend.Mean{Calls: 912, Tokens: 4_130_000, Days: 5})
	for _, want := range []string{"the last 5 days", "910 calls", "4.1 million tokens"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q hasn't %q", got, want)
		}
	}
	for n, want := range map[int]string{0: "0", 7: "7", 37: "37", 104: "100", 995: "1,000", 4249: "4,200", 1_260_000: "1.3 million"} {
		if got := roughly(n); got != want {
			t.Errorf("roughly(%d) is %q, want %q", n, got, want)
		}
	}
}

// On low a session's question can be missed, so Catch me up doesn't say flatly
// that nothing needs you.
func TestCatchUpSaysAQuestionCanBeMissed(t *testing.T) {
	h := sessionWindow(t, "k", autoTab())
	h.m.openCatchUp()
	if got := h.plain(); !strings.Contains(got, "Nothing needs you.") {
		t.Fatalf("on high:\n%s", got)
	}
	if onLow(h); !strings.Contains(h.plain(), "can miss a question while token use is low") {
		t.Errorf("on low:\n%s", h.plain())
	}
}

// On low, what InOut wrote about a session says it isn't updated wherever it's
// drawn, and what the session's own agent keeps up is as it was.
func TestNothingOutOfDateLooksCurrentOnLow(t *testing.T) {
	const words = "the box work"
	at := col1Now.Add(-time.Hour).Unix()
	for name, tc := range map[string]struct {
		auto, own *protocol.SessionRecord
		marked    bool
	}{
		"its summary":            {&protocol.SessionRecord{Summary: words, UpdatedAt: at}, nil, true},
		"its now line":           {&protocol.SessionRecord{Summary: "other", Now: words, UpdatedAt: at}, nil, true},
		"the agent's":            {&protocol.SessionRecord{Summary: "other", UpdatedAt: at}, &protocol.SessionRecord{Summary: "mine", Now: words, UpdatedAt: at}, false},
		"now under the agent's":  {&protocol.SessionRecord{Now: words, UpdatedAt: at}, &protocol.SessionRecord{Summary: "other", UpdatedAt: at}, true},
		"the same in both of it": {&protocol.SessionRecord{Summary: words, UpdatedAt: at}, &protocol.SessionRecord{Summary: words, UpdatedAt: at}, false},
	} {
		tabs := []protocol.TabInfo{{ID: "m", Name: "main", Kind: "claude", Role: "harness", ProjectID: "p", State: "done", Running: true, Auto: tc.auto, Record: tc.own},
			{ID: "top", Name: "top", Kind: "claude", Role: "harness", State: "done", Running: true, Order: 1, Auto: tc.auto, Record: tc.own}}
		h := col1Window(t, []protocol.ProjectInfo{{ID: "p", Name: "Plugins", Main: "m"}}, tabs, "m")
		text := func(rows []listRow) string {
			var out []string
			for _, r := range rows {
				out = append(out, r.Left)
			}
			return strings.Join(out, " ")
		}
		places := map[string]func() string{
			"Overview":             func() string { return (&overviewPage{}).card(h.m, "m", 90, false) },
			"a peek":               func() string { return (&peekFloat{ids: []string{"m"}}).View(h.m, 90, 30) },
			"Catch me up":          func() string { return h.m.catchupLine(h.m.allTabs[0]) },
			"the project's column": func() string { return text((&listBlock{}).projectRows(h.m, 90)) },
			"everything's column":  func() string { return text((&listBlock{}).everythingRows(h.m, 90)) },
			"the short block": func() string {
				var out []string
				for _, l := range shortLines(h.m.theme, h.m.factsOf(h.m.allTabs[0]), 90, false) {
					out = append(out, l.text())
				}
				return strings.Join(out, " ")
			},
			"the session's block": func() string { return strings.Join(lineTexts(h.m.factsOf(h.m.allTabs[0]), 90), " ") },
			"Claude's record":     func() string { h.m.OpenFloat(&recordFloat{tab: "m"}); defer h.m.CloseFloat(); return h.plain() },
			"the palette's session": func() string {
				h.m.palette = &palette{}
				defer func() { h.m.palette = nil }()
				return h.m.palettePreview([]palItem{{kind: palSession, project: "p", tabID: "m", label: "main"}}).text()
			},
		}
		for place, draw := range places {
			// The project's summary says what its one agent is doing, and never what
			// a session is for.
			quiet := place == "the palette's session" || place == "the project's column" && accountOf(h.m.allTabs[0]).Now == ""
			if got := ansi.Strip(draw()); !strings.Contains(got, words) && !quiet || strings.Contains(strings.ToLower(got), "not updated") {
				t.Errorf("%s in %s on high:\n%s", name, place, got)
			}
		}
		onLow(h)
		for place, draw := range places {
			got := ansi.Strip(draw())
			if !strings.Contains(got, words) {
				continue
			}
			if said := strings.Contains(strings.ToLower(got), "not updated"); said != tc.marked {
				t.Errorf("%s in %s on low, marked %v:\n%s", name, place, said, got)
			}
		}
	}
}

// Claude's record has InOut's own plan and details beside what the session's
// agent wrote, and says on low that they're not updated.
func TestTheRecordMarksWhatInOutWroteBesideTheAgents(t *testing.T) {
	tabs := autoTab()
	tabs[3].Record = &protocol.SessionRecord{Summary: "The agent's own words"}
	h := sessionWindow(t, "k", tabs)
	f := &recordFloat{tab: tabs[3].ID, detail: autoDetail}
	said := func() string {
		var out []string
		for _, r := range f.rows(h.m, 90) {
			out = append(out, r.line.text())
		}
		return strings.Join(out, "\n")
	}
	if got := said(); !strings.Contains(got, "The agent's own words") || !strings.Contains(got, "DECIDED") || strings.Contains(got, "Not updated") {
		t.Fatalf("on high:\n%s", got)
	}
	if onLow(h); !strings.Contains(said(), "Not updated: token use is low") {
		t.Errorf("on low:\n%s", said())
	}
}
