package server

import (
	"encoding/json"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// stuckOn is the card srv has for tab id, nil for none.
func stuckOn(srv *Server, id string) *protocol.Stuck {
	for _, t := range srv.tabsMessage(srv.tabs.List()).Tabs {
		if t.ID == id {
			return t.Stuck
		}
	}
	return nil
}

// A session that flags its tab has a card, and going to the tab, which puts
// the flag out, leaves it: nothing is answered yet.
func TestAFlagMakesACardThatOutlivesAVisit(t *testing.T) {
	srv, ts, id, other, c := lookServer(t)
	lookCall(t, srv, id, "Which colour should the bell be?")
	if s := stuckOn(srv, id); s == nil || s.Flag != "Which colour should the bell be?" || s.At == 0 {
		t.Fatalf("the card is %+v", s)
	}
	c.show(id, 80, 24, id)
	eventually(t, 5*time.Second, "the look to clear", func() bool { line, _ := look(ts, id); return line == "" })
	c.show(other, 80, 24, other)
	if stuckOn(srv, id) == nil {
		t.Fatal("going there took the card away")
	}
	if _, fail := lookCall(t, srv, id, ""); fail != "" {
		t.Fatal(fail)
	}
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("settled, and the card is %+v", s)
	}
}

// One raised while the user is on the tab is shown there, and makes no card.
func TestAFlagInViewMakesNoCard(t *testing.T) {
	srv, _, _, other, _ := lookServer(t)
	eventually(t, 5*time.Second, "the flag to be shown", func() bool {
		got, _ := lookCall(t, srv, other, "Which colour?")
		return got == "shown"
	})
	if s := stuckOn(srv, other); s != nil {
		t.Fatalf("the card is %+v", s)
	}
}

// Dismissing takes the card and nothing else, and the same words again bring
// none. Other words do.
func TestADismissedCardStaysAway(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	lookCall(t, srv, id, "Which colour?")
	was := stuckOn(srv, id)
	srv.dismissStuck(id, "another card")
	if stuckOn(srv, id) == nil {
		t.Fatal("dismissing another card took this one")
	}
	srv.dismissStuck(id, was.ID)
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("dismissed, and the card is %+v", s)
	}
	if line, _ := look(ts, id); line != "Which colour?" {
		t.Fatalf("the flag is %q", line)
	}
	lookCall(t, srv, id, "Which colour?")
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("the same again brought %+v", s)
	}
	lookCall(t, srv, id, "Which shape?")
	if s := stuckOn(srv, id); s == nil || s.Flag != "Which shape?" {
		t.Fatalf("another question brought %+v", s)
	}
}

// The user's own prompt answers the flag. One an agent typed doesn't.
func TestTheUsersPromptSettlesTheCard(t *testing.T) {
	srv, hook, _ := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	lookCall(t, srv, id, "Which colour?")
	srv.tabs.typedFor(id, "The main agent says carry on with the rest")
	hook(hisPrompt("The main agent says carry on with the rest"))
	if stuckOn(srv, id) == nil {
		t.Fatal("an agent's message took the card away")
	}
	hook(hisPrompt("Red"))
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("answered, and the card is %+v", s)
	}
}

// While the user is talking to a session its card waits, and windows are sent it once
// five minutes have passed.
func TestACardWaitsWhileTheUserIsTalking(t *testing.T) {
	srv, hook, _ := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	now := time.Now()
	srv.setClock(func() time.Time { return now })
	hook(hisPrompt("Build the timer page"))
	lookCall(t, srv, id, "Which colour?")
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("just prompted, and the card is %+v", s)
	}
	if due := srv.stuckAgain.due(); !due.Equal(now.Add(talkingFor)) {
		t.Fatalf("it's looked at again at %v, want %v", due, now.Add(talkingFor))
	}
	later := now.Add(talkingFor)
	srv.setClock(func() time.Time { return later })
	if stuckOn(srv, id) == nil {
		t.Fatal("no card after five minutes")
	}
}

// A new conversation isn't stuck on what the last one was.
func TestAnotherConversationHasNoCard(t *testing.T) {
	s := claude.Session{ID: "one"}
	s.FlagStuck("Which colour?", "", time.Now())
	if s, _ := claude.Apply(s, claude.Event{Name: "SessionStart", SessionID: "one", Source: "resume"}, time.Now()); len(s.StuckFlags()) == 0 {
		t.Error("the same conversation resumed forgot it")
	}
	if s, _ := claude.Apply(s, claude.Event{Name: "SessionStart", SessionID: "two", Source: "clear"}, time.Now()); len(s.StuckFlags()) != 0 {
		t.Errorf("another is stuck on %+v", s.StuckFlags())
	}
}

// What a plugin says a tab can't go on without makes a card, each once.
func TestABlockingDecisionMakesACard(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{}, "")
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	attend := func(text string, about ...map[string]any) {
		t.Helper()
		if _, err := callAs(t, srv, "fake", "tab/attention", map[string]any{"tab": x, "text": text, "mark": "◆", "about": about}); err != nil {
			t.Fatal(err)
		}
	}
	bell := map[string]any{"id": "till/d4", "title": "Which colour the bell should be"}
	page := map[string]any{"id": "till/d5", "title": "Where the page lives"}
	attend("look here")
	if s := stuckOn(srv, x); s != nil {
		t.Fatalf("a plugin's call with nothing it's blocked on brought %+v", s)
	}
	attend("blocked on a decision", bell)
	if s := stuckOn(srv, x); s == nil || s.Decision != "Which colour the bell should be" || s.More != 0 {
		t.Fatalf("the card is %+v", s)
	}
	attend("blocked on 2 decisions", bell, page)
	both := stuckOn(srv, x)
	if both == nil || both.Decision != "Which colour the bell should be" || both.More != 1 {
		t.Fatalf("the card is %+v", both)
	}
	srv.dismissStuck(x, both.ID)
	attend("")
	attend("blocked on a decision", page) // the plugin again after a restart, say
	if s := stuckOn(srv, x); s != nil {
		t.Fatalf("a dismissed one came back as %+v", s)
	}
	attend("blocked on a decision", map[string]any{"id": "till/d6", "title": "How loud"}) // the same words
	if s := stuckOn(srv, x); s == nil || s.Decision != "How loud" {
		t.Fatalf("a new one brought %+v", s)
	}
	attend("")
	if s := stuckOn(srv, x); s != nil {
		t.Fatalf("answered, and the card is %+v", s)
	}
}

// A Decisions plugin that can't name what blocks a tab has a card in its own
// words, and a dismissed one stays away.
func TestAnOlderDecisionsPluginHasACard(t *testing.T) {
	srv, _, id, _, _ := lookServer(t)
	srv.setAttention(id, "decisions", "blocked on a decision", "")
	was := stuckOn(srv, id)
	if was == nil || was.Waits != "blocked on a decision" || was.Decision != "" {
		t.Fatalf("the card is %+v", was)
	}
	srv.dismissStuck(id, was.ID)
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("dismissed, and the card is %+v", s)
	}
	srv.setAttention(id, "decisions", "blocked on 2 decisions", "")
	if stuckOn(srv, id) == nil {
		t.Fatal("a second decision brought no card")
	}
}

// A card, and one that was dismissed, are as they were after a restart.
func TestCardsAreKept(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	lookCall(t, srv, id, "Which colour?")
	kept := func() *protocol.Stuck {
		data, err := json.Marshal(ts.Get(id).Record)
		if err != nil {
			t.Fatal(err)
		}
		var r store.TabRecord
		if err := json.Unmarshal(data, &r); err != nil {
			t.Fatal(err)
		}
		return stuckNow(r, nil)
	}
	was := stuckOn(srv, id)
	if s := kept(); s == nil || s.ID != was.ID {
		t.Fatalf("kept as %+v, was %+v", s, was)
	}
	srv.dismissStuck(id, was.ID)
	if s := kept(); s != nil {
		t.Fatalf("dismissed, and kept as %+v", s)
	}
}

// A session's own flag and a main agent's are kept apart: clearing its own
// leaves the other's card, or leaves it dismissed.
func TestClearingItsOwnFlagLeavesTheMainAgents(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	both := func() {
		t.Helper()
		for _, told := range []bool{false, true} {
			line := map[bool]string{false: "Which colour?", true: "Sign in to the shop"}[told]
			if _, err := srv.lookStuck(id, line, told); err != nil {
				t.Fatal(err)
			}
		}
	}
	both()
	if s := stuckOn(srv, id); s == nil || s.Flag != "Sign in to the shop · Which colour?" {
		t.Fatalf("the card is %+v", s)
	}
	ts.takeLook(id) // the user has been there
	lookCall(t, srv, id, "")
	if s := stuckOn(srv, id); s == nil || s.Flag != "Sign in to the shop" {
		t.Fatalf("after clearing its own, the card is %+v", s)
	}
	both()
	srv.dismissStuck(id, stuckOn(srv, id).ID)
	lookCall(t, srv, id, "")
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("a dismissed one came back as %+v", s)
	}
	both()
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("cleared and raised again in the same words, it came back as %+v", s)
	}
	srv.userPrompted(id, time.Now().Add(-time.Hour))
	both()
	if stuckOn(srv, id) == nil {
		t.Fatal("asked again after an answer, there's no card")
	}
}

// A flag raised while the user is on the tab is what the card says from then on.
func TestTheCardSaysTheLatestQuestion(t *testing.T) {
	srv, _, id, other, c := lookServer(t)
	lookCall(t, srv, id, "Which colour?")
	c.show(id, 80, 24, id)
	eventually(t, 5*time.Second, "the flag to be shown", func() bool {
		got, _ := lookCall(t, srv, id, "Which shape?")
		return got == "shown"
	})
	c.show(other, 80, 24, other)
	if s := stuckOn(srv, id); s == nil || s.Flag != "Which shape?" {
		t.Fatalf("the card is %+v", s)
	}
}

// Picking an answer in a question box sends no prompt, and is an answer.
func TestAnsweringAQuestionBoxSettlesTheCard(t *testing.T) {
	srv, hook, _ := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	lookCall(t, srv, id, "Which colour?")
	hook(claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	if stuckOn(srv, id) == nil {
		t.Fatal("another tool took the card away")
	}
	hook(claude.Event{Name: "PostToolUse", ToolName: "AskUserQuestion"})
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("answered, and the card is %+v", s)
	}
}

// An agent that isn't Claude tells InOut of no prompt: enter is the answer.
func TestEnterAnswersAnotherAgent(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	lookCall(t, srv, id, "Which colour?")
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	if stuckOn(srv, id) == nil {
		t.Fatal("enter in a tab with no such agent took the card away")
	}
	ts.update(id, func(r *store.TabRecord) bool { r.Kind = agentKind; return true })
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	if s := stuckOn(srv, id); s != nil {
		t.Fatalf("answered, and the card is %+v", s)
	}
}
