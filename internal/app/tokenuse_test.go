package app

import (
	"encoding/json"
	"strings"
	"testing"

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
