package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	hourLine = `{"type":"assistant","message":{"usage":{"cache_creation":{"ephemeral_1h_input_tokens":900,"ephemeral_5m_input_tokens":0}}}}` + "\n"
	fiveLine = `{"type":"assistant","message":{"usage":{"cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":900}}}}` + "\n"
)

// asksClosing is the setting that has InOut ask by itself.
func asksClosing(ts *Tabs, on bool) {
	set := ts.cfg()
	set.AskClosingQuestions = on
	ts.setSettings(set)
}

// quietOne is a session that worked for half an hour, changed something, and
// finished 46 minutes ago, still cached.
func quietOne(t *testing.T) (srv *Server, ts *Tabs, id, transcript string) {
	t.Helper()
	srv, ts, id, transcript = sleeper(t)
	asksClosing(ts, true)
	if err := os.WriteFile(transcript, []byte(hourLine), 0o600); err != nil {
		t.Fatal(err)
	}
	changeClaude(ts, id, func(c *claude.Session) {
		c.Since = time.Now().Add(-46 * time.Minute)
		c.WorkFrom, c.Changed, c.LastPrompt = c.Since.Add(-30*time.Minute), true, "Build the till"
	})
	return srv, ts, id, transcript
}

func TestAQuietSessionIsAskedOnce(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	if got := srv.askQuiet(time.Now()); !slices.Equal(got, []string{id}) {
		t.Fatalf("asked %v, want %s", got, id)
	}
	eventually(t, 5*time.Second, "the questions to be typed", func() bool { return strings.Contains(screenOf(ts, id), "Closing questions from InOut") })
	before, pid := ts.Get(id).Record, ts.Get(id).Record.Claude.PID
	hook := func(e claude.Event) {
		t.Helper()
		e.SessionID = before.Claude.ID
		if !ts.Hook(id, pid, e) {
			t.Fatalf("%s wasn't taken", e.Name)
		}
	}
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	if c := srv.closingOf(ts.Get(id).Record); c == nil || !c.Asking {
		t.Fatalf("it doesn't say it's answering: %+v", c)
	}
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Fatalf("asked again while it answers: %v", got)
	}
	hook(claude.Event{Name: "Stop", Reply: "1. The refund, with password: hunter2horse\x1b[31m\n2. The old table is still read\n3. Nothing"})
	r := ts.Get(id).Record
	c := srv.closingOf(r)
	if c == nil || c.Asking || c.Worked || len(c.Answers) != 3 || c.Answers[1] != "The old table is still read" || c.Answers[2] != "" {
		t.Fatalf("kept %+v", c)
	}
	if strings.Contains(c.Answers[0], "hunter2horse") || strings.Contains(c.Answers[0], "\x1b") || !strings.Contains(c.Answers[0], "The refund") {
		t.Fatalf("not cleaned: %q", c.Answers[0])
	}
	// Nobody would know it had a turn.
	if r.Claude.State != claude.Done || !r.Claude.Since.Equal(before.Claude.Since) || r.Claude.LastPrompt != "Build the till" {
		t.Fatalf("it shows: %+v", r.Claude)
	}
	if n := srv.history.list(); len(n) != 0 {
		t.Fatalf("it's news: %+v", n)
	}
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Fatalf("asked again with nothing new: %v", got)
	}
	// They stay with a closed tab, and aren't another conversation's.
	if closedRecord(r).ClosingAnswers == nil {
		t.Error("lost when the tab closes")
	}
	r.Claude = &claude.Session{ID: "another"}
	if c := srv.closingOf(r); c != nil {
		t.Errorf("another conversation has them: %+v", c)
	}
}

func TestWhoIsntAskedClosingQuestions(t *testing.T) {
	since := func(ago time.Duration) func(*Server, *Tabs, string, string) {
		return func(_ *Server, ts *Tabs, id, _ string) {
			changeClaude(ts, id, func(c *claude.Session) {
				c.Since = time.Now().Add(-ago)
				c.WorkFrom = c.Since.Add(-30 * time.Minute)
			})
		}
	}
	its := func(change func(*claude.Session)) func(*Server, *Tabs, string, string) {
		return func(_ *Server, ts *Tabs, id, _ string) { changeClaude(ts, id, change) }
	}
	record := func(change func(*store.TabRecord)) func(*Server, *Tabs, string, string) {
		return func(_ *Server, ts *Tabs, id, _ string) {
			ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
		}
	}
	transcript := func(text string) func(*Server, *Tabs, string, string) {
		return func(_ *Server, _ *Tabs, _, file string) { _ = os.WriteFile(file, []byte(text), 0o600) }
	}
	for name, change := range map[string]func(*Server, *Tabs, string, string){
		"not quiet long":    since(40 * time.Minute),
		"too late":          since(56 * time.Minute),
		"a short job":       its(func(c *claude.Session) { c.WorkFrom = c.Since.Add(-9 * time.Minute) }),
		"changed nothing":   its(func(c *claude.Session) { c.Changed = false }),
		"an error":          its(func(c *claude.Session) { c.State = claude.Error }),
		"stopped with esc":  its(func(c *claude.Session) { c.State = claude.Paused }),
		"a question up":     its(func(c *claude.Session) { c.State = claude.NeedsYou }),
		"flagged":           its(func(c *claude.Session) { c.Look = "Which till?" }),
		"half typed":        record(func(r *store.TabRecord) { r.Draft = true }),
		"a main agent":      record(func(r *store.TabRecord) { r.Key = "main" }),
		"asked twice":       record(func(r *store.TabRecord) { r.ClosingAnswers = &store.ClosingAnswers{Asked: 2} }),
		"five-minute cache": transcript(fiveLine),
		"can't tell":        transcript(`{"type":"user"}` + "\n"),
		"the setting off":   func(_ *Server, ts *Tabs, _, _ string) { asksClosing(ts, false) },
		"token use low":     func(srv *Server, _ *Tabs, _, _ string) { srv.spend.Set(spend.Low) },
		"asked to finish up": func(srv *Server, _ *Tabs, id, _ string) {
			srv.finish.mu.Lock()
			srv.finish.rows = append(srv.finish.rows, &finishRow{Tab: id, Asked: time.Now()})
			srv.finish.mu.Unlock()
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, file := quietOne(t)
			change(srv, ts, id, file)
			if got := srv.askQuiet(time.Now()); len(got) != 0 {
				t.Fatalf("asked %v", got)
			}
			if strings.Contains(screenOf(ts, id), "Closing questions") {
				t.Fatal("typed it")
			}
		})
	}
}

// By hand it's asked on low, however long it has been and whatever it did.
func TestClosingQuestionsByHand(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	srv.spend.Set(spend.Low)
	changeClaude(ts, id, func(c *claude.Session) { c.Since, c.Changed = time.Now().Add(-3*time.Hour), false })
	if err := srv.askClosing(id, byAgent); err == nil {
		t.Fatal("an agent's asking isn't the user's, and went ahead on low")
	}
	if err := srv.askClosing(id, byUser); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the questions to be typed", func() bool { return strings.Contains(screenOf(ts, id), "Closing questions from InOut") })
	if c := ts.Get(id).Record.ClosingAnswers; c != nil {
		t.Errorf("it counts towards the two: %+v", c)
	}
	srv, ts, id, _ = quietOne(t)
	changeClaude(ts, id, func(c *claude.Session) { c.Since = time.Now().Add(-3 * time.Hour) })
	if err := srv.askClosing(id, byAgent); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("an agent asked one that isn't cached: %v", err)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State, c.TurnEnded, c.Background = claude.Working, c.Since, 1 })
	if err := srv.askClosing(id, byUser); err == nil {
		t.Error("asked one with work going in the background")
	}
}

// However the turn ends, that work isn't asked about again, and what came
// meanwhile isn't typed into it.
func TestClosingQuestionsArentRepeated(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	if got := srv.askQuiet(time.Now()); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Fatalf("asked again before its hook came: %v", got)
	}
	c := ts.Get(id).Record.Claude
	ts.Hook(id, c.PID, claude.Event{Name: "UserPromptSubmit", SessionID: c.ID, Prompt: claude.ClosingAsk})
	if srv.claimStart(id) {
		t.Fatal("something else may be typed in while it answers")
	}
	ts.Hook(id, c.PID, claude.Event{Name: "Interrupt", SessionID: c.ID, Source: "user"})
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Fatalf("asked again after esc: %v", got)
	}
	if !srv.claimStart(id) {
		t.Error("nothing can be typed in once it's over")
	}
}

// What the asking turn used is kept with its answers, with a closed tab too, and
// nothing when it can't be read or the turn went on to other work.
func TestClosingAnswersKeepTheirCost(t *testing.T) {
	line := func(at time.Time) string {
		return `{"type":"assistant","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `","message":{"id":"m","model":"claude-opus-5-6","stop_reason":"end_turn","usage":{"cache_read_input_tokens":60000,"cache_creation_input_tokens":100,"output_tokens":200,"cache_creation":{"ephemeral_1h_input_tokens":100}}}}` + "\n"
	}
	for name, tt := range map[string]struct{ written, worked, closes bool }{
		"read": {written: true}, "read as it closes": {written: true, closes: true}, "not there": {}, "other work too": {written: true, worked: true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, transcript := quietOne(t)
			if got := srv.askQuiet(time.Now()); len(got) != 1 {
				t.Fatalf("asked %v", got)
			}
			c := ts.Get(id).Record.Claude
			hook := func(e claude.Event) { e.SessionID = c.ID; ts.Hook(id, c.PID, e) }
			hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
			if tt.closes {
				srv.closeSoon(id, whyWindow, nil, false, nil)
			}
			if tt.worked {
				hook(claude.Event{Name: "PreToolUse", ToolName: "Edit"})
			}
			if tt.written {
				if err := os.WriteFile(transcript, []byte(hourLine+line(time.Now())), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. Nothing\n3. Nothing"})
			kept := func() *store.ClosingAnswers {
				if tab := ts.Get(id); tab != nil {
					return tab.Record.ClosingAnswers
				}
				for _, c := range ts.ClosedTabs() {
					if c.Record.ID == id {
						return c.Record.ClosingAnswers
					}
				}
				return nil
			}
			want := claude.ClosingCost{Read: 60000, Write: 100, Output: 200, About: 4200}
			if tt.written && !tt.worked {
				eventually(t, 5*time.Second, "the cost to be kept", func() bool {
					k := kept()
					return k != nil && k.Cost != nil && k.Cost.ClosingCost == want && k.Cost.At > 0
				})
			} else {
				time.Sleep(closingCostLooks*closingCostWait + 200*time.Millisecond)
				if k := kept(); k == nil || k.Cost != nil {
					t.Errorf("kept %+v", k)
				}
			}
			if tt.closes {
				eventually(t, 5*time.Second, "it to close", func() bool { return ts.Get(id) == nil })
				if k := kept(); k == nil || k.Cost == nil {
					t.Errorf("Closed tabs has %+v", k)
				}
			}
		})
	}
}

// A turn that ends with nothing said leaves the answers before it, and what they
// cost, alone.
func TestAnEmptyAnswerKeepsTheOldCost(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	old := &store.ClosingAnswers{Session: currentSession(ts.Get(id).Record), Answers: []string{"The refund", "", ""}, At: 5}
	ts.update(id, func(r *store.TabRecord) bool { r.ClosingAnswers = old; return true })
	if at := srv.closingAnswered(id, claude.Event{Closing: true}); at != 0 {
		t.Errorf("kept nothing at %d", at)
	}
	srv.closingCost(id, 0, claude.Event{Closing: true, Asked: time.Now()}, ts.Get(id).Record)
	if got := ts.Get(id).Record.ClosingAnswers; got.Cost != nil || got.At != 5 {
		t.Errorf("%+v", got)
	}
}

// One that's answering looks finished, but the list that closes the finished
// ones leaves it until it has.
func TestOneAnsweringIsntListedAsFinished(t *testing.T) {
	srv, ts, id, hook := answeringOne(t)
	const why = "it's giving its closing answers"
	if holds, _ := srv.leftInTab(ts.Get(id)); !slices.Contains(holds, why) {
		t.Errorf("held by %q", holds)
	}
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	if holds, _ := srv.leftInTab(ts.Get(id)); !slices.Contains(holds, why) {
		t.Errorf("held by %q once it has begun", holds)
	}
	hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. Nothing\n3. Nothing"})
	if holds, _ := srv.leftInTab(ts.Get(id)); slices.Contains(holds, why) {
		t.Errorf("held by %q after it answered", holds)
	}
}

// As InOut comes nobody is asked, and the user and an agent still can ask one.
func TestClosingQuestionsAreOffAsInOutComes(t *testing.T) {
	comes, err := settings.Load(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil || comes.AskClosingQuestions || comes.TokenUse != "high" {
		t.Fatalf("asks %v, token use %q, %v", comes.AskClosingQuestions, comes.TokenUse, err)
	}
	for name, by := range map[string]closingBy{"the user": byUser, "an agent": byAgent} {
		srv, ts, id, _ := quietOne(t)
		ts.setSettings(comes)
		if got := srv.askQuiet(time.Now()); len(got) != 0 {
			t.Fatalf("asked %v by itself", got)
		}
		if err := srv.askClosing(id, byItself); err == nil { // turned off since it was found due
			t.Fatal("typed by itself with the setting off")
		}
		if err := srv.askClosing(id, by); err != nil {
			t.Errorf("%s can't ask: it %v", name, err)
		}
	}
}
