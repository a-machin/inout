package server

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"

	uv "github.com/charmbracelet/ultraviolet"
)

// budgetServer is a server with the project Recipe app, which has one working
// session and a budget of n, stopping as how says.
func budgetServer(t *testing.T, n, how string) (srv *Server, ts *Tabs, project, one, out string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	p, err := srv.work.Create("Recipe app", "", time.Now())
	must(t, err)
	must(t, os.MkdirAll(paths.ProjectDir(p.ID), 0o700))
	one, out = sessionTab(t, ts, dir, "1B1", claude.Working)
	inThe(ts, one, p.ID)
	srv.budgets.ready.Store(true)
	setBudget(t, srv, p.ID, budgetHow, how)
	setBudget(t, srv, p.ID, budgetName, n)
	return srv, ts, p.ID, one, out
}

func inThe(ts *Tabs, tab, project string) {
	ts.update(tab, func(r *store.TabRecord) bool { r.ProjectID = project; return true })
}

func setBudget(t *testing.T, srv *Server, project, name, to string) {
	t.Helper()
	if _, err := srv.setForProjectAs(project, name, to, false, by{"Sam", ""}); err != nil {
		t.Fatal(err)
	}
	srv.checkBudgets()
}

// week gives the figure and has the budgets looked at before it returns.
func week(t *testing.T, srv *Server, gone float64, resets time.Time) {
	t.Helper()
	if fail := giveUsage(srv, gone, resets); fail != "" {
		t.Fatal(fail)
	}
	srv.checkBudgets()
}

func TestBudgetFinishesUpCloseToIt(t *testing.T) {
	srv, ts, project, one, _ := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	if got := srv.budgetSays(project); got != "Budget of 85% of account usage: InOut can't see your usage yet" {
		t.Errorf("with no figure it says %q", got)
	}
	week(t, srv, 82.9, resets)
	if _, asked := finishRowOf(srv, one); asked || srv.budgetSays(project) != "" {
		t.Fatalf("under it: asked %v, says %q", asked, srv.budgetSays(project))
	}
	week(t, srv, 83, resets)
	if _, asked := finishRowOf(srv, one); !asked {
		t.Fatal("close to it, nobody was asked")
	}
	if got := srv.budgetSays(project); got != "The week is at 83%. Stopping for your budget of 85%." {
		t.Errorf("close to it: %q", got)
	}
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != finishText {
		t.Errorf("it was told %q", got.Context)
	}
	week(t, srv, 85, resets)
	if got := srv.budgetSays(project); got != "The week is at 85%. Stopped by your budget." {
		t.Errorf("at it: %q", got)
	}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != "" {
		t.Errorf("told again: %q", got.Context)
	}
}

// Once the user lets them carry on, this week's budget is done with. Next
// week's isn't.
func TestBudgetLifted(t *testing.T) {
	srv, _, project, one, _ := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	week(t, srv, 86, resets)
	srv.finishUndo()
	week(t, srv, 87, resets)
	if _, asked := finishRowOf(srv, one); asked || srv.budgetSays(project) != "" {
		t.Errorf("carried on, asked %v, says %q", asked, srv.budgetSays(project))
	}
	then := resets.Add(time.Hour)
	srv.setClock(func() time.Time { return then })
	week(t, srv, 1, then.Add(6*24*time.Hour))
	if _, asked := finishRowOf(srv, one); asked {
		t.Error("asked as the new week began")
	}
	week(t, srv, 85, then.Add(6*24*time.Hour))
	if _, asked := finishRowOf(srv, one); !asked {
		t.Error("the new week has no budget")
	}
}

func TestRaisingABudgetCarriesOn(t *testing.T) {
	for _, to := range []string{"95", "0"} {
		srv, ts, project, one, out := budgetServer(t, "85", "finish")
		week(t, srv, 86, time.Now().Add(48*time.Hour))
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
		setBudget(t, srv, project, budgetName, to)
		eventually(t, busy, "it to carry on", func() bool { return typed(out) == "carry on\n" })
		if got := srv.budgetSays(project); got != "" {
			t.Errorf("to %s: it says %q", to, got)
		}
	}
}

// At once sends esc and tells it nothing. One with a question up is left.
func TestBudgetAtOnce(t *testing.T) {
	srv, ts, project, one, out := budgetServer(t, "85", "now")
	question, questionOut := sessionTab(t, ts, t.TempDir(), "1C1", claude.NeedsYou)
	inThe(ts, question, project)
	resets := time.Now().Add(48 * time.Hour)
	week(t, srv, 84, resets)
	if _, asked := finishRowOf(srv, one); asked {
		t.Fatal("stopped before the budget")
	}
	week(t, srv, 85, resets)
	eventually(t, busy, "esc", func() bool {
		return strings.Contains(lastLines(ts.Get(one).Term, 40), "^[") || strings.Contains(typed(out), "\x1b")
	})
	if got := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"}); got.Context != "" {
		t.Errorf("it was told %q", got.Context)
	}
	if _, asked := finishRowOf(srv, question); asked || typed(questionOut) != "" {
		t.Errorf("the one with a question: %v, %q", asked, typed(questionOut))
	}
}

// What stopped is still known after a restart, so nobody is asked twice.
func TestBudgetAcrossARestart(t *testing.T) {
	srv, _, project, _, _ := budgetServer(t, "85", "finish")
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	eventually(t, busy, "it to be saved", func() bool {
		var next Server
		next.loadUsage()
		return next.budgets.stops[project].Budget == 85
	})
}

// An agent raising or clearing a budget asks the user, and one lowering or
// setting it doesn't.
func TestAnAgentChangingABudget(t *testing.T) {
	srv, _, project, one, _ := budgetServer(t, "85", "finish")
	set := func(args string, answer string) (asked []questionArgs, err error) {
		_, err = srv.settingsCall(one, json.RawMessage(args), func(q questionArgs) (string, error) {
			asked = append(asked, q)
			return answer, nil
		})
		return asked, err
	}
	is := func(want int) {
		t.Helper()
		if n, _ := srv.projectSettings(project).OwnNumber(budgetName); n != want {
			t.Errorf("the budget is %d, want %d", n, want)
		}
	}
	week(t, srv, 40, time.Now().Add(48*time.Hour))
	if asked, err := set(`{"project":"this","name":"weekBudget","value":"80"}`, askNo); err != nil || len(asked) != 0 {
		t.Errorf("lowering it asked %+v, %v", asked, err)
	}
	is(80)
	for _, args := range []string{`{"project":"this","name":"weekBudget","value":"95"}`, `{"project":"this","name":"weekBudget","value":"0"}`, `{"project":"this","name":"weekBudget","clear":true}`} {
		if asked, err := set(args, askNo); err == nil || len(asked) != 1 {
			t.Errorf("%s asked %+v, %v", args, asked, err)
		}
		is(80)
	}
	if _, err := set(`{"project":"this","name":"weekBudget","value":"95"}`, askYes); err != nil {
		t.Error(err)
	}
	is(95)
}

// An agent can't stop a project's sessions with a budget unless the user says
// yes: with a first one, however it's set, one the week has reached, or a change
// to how it stops.
func TestAnAgentCantStopAProjectWithABudgetUnasked(t *testing.T) {
	for name, c := range map[string]struct {
		now  string // the budget and how it stops, before
		how  string
		week float64 // 0 for not seen
		args string
		says string
	}{
		"a first one":            {"", "", 40, `"name":"weekBudget","value":"1"`, "stop straight away"},
		"a first one, far off":   {"", "", 40, `"name":"weekBudget","value":"90"`, "Its sessions stop once 90%"},
		"a first one, if empty":  {"", "now", 40, `"name":"weekBudget","value":"1","ifEmpty":true`, "as esc does"},
		"lowered to where it is": {"85", "now", 40, `"name":"weekBudget","value":"40"`, "stop straight away"},
		"lowered, usage unseen":  {"85", "now", 0, `"name":"weekBudget","value":"60"`, "can't see your usage"},
		"now it finishes sooner": {"85", "now", 84, `"name":"weekBudgetStop","value":"finish"`, "stop straight away"},
		"how it stops":           {"85", "finish", 40, `"name":"weekBudgetStop","value":"now"`, "as esc does"},
		"how, cleared":           {"85", "now", 84, `"name":"weekBudgetStop","clear":true`, "finishes its step"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, project, one, _ := budgetServer(t, cmp.Or(c.now, "0"), cmp.Or(c.how, "finish"))
			if c.now == "" {
				if _, err := srv.setForProjectAs(project, budgetName, "", true, by{"Sam", ""}); err != nil {
					t.Fatal(err)
				}
			}
			if c.week != 0 {
				week(t, srv, c.week, time.Now().Add(48*time.Hour))
			}
			was, wasFinish := srv.budgetSet(project)
			var asked []questionArgs
			_, err := srv.settingsCall(one, json.RawMessage(`{"project":"this",`+c.args+`}`), func(q questionArgs) (string, error) {
				asked = append(asked, q)
				return askNo, nil
			})
			if err == nil || len(asked) != 1 || !strings.Contains(asked[0].Body, c.says) {
				t.Errorf("a no gave %v, asked %+v", err, asked)
			}
			srv.checkBudgets()
			if n, finish := srv.budgetSet(project); n != was || finish != wasFinish || srv.stopsNow(project) {
				t.Errorf("after a no it's %d, finish %v, stopped %v", n, finish, srv.stopsNow(project))
			}
		})
	}
}

// What an agent's change to a budget would do is asked about as it is: after last
// week's stop, after the user let the project carry on, and where nothing starts.
func TestWhatTheBudgetQuestionSays(t *testing.T) {
	later := time.Now().Add(48 * time.Hour)
	for name, c := range map[string]struct {
		set  func(srv *Server, project string)
		args string
		says string // "" for not asked
	}{
		"last week's stop, nothing seen since": {func(srv *Server, _ string) {
			at := later.Add(time.Hour)
			srv.setClock(func() time.Time { return at })
		}, `"name":"weekBudget","value":"1"`, "may be straight away"},
		"lower while it's stopped": {nil, `"name":"weekBudget","value":"40"`, ""},
		"raised, but not past it":  {nil, `"name":"weekBudget","value":"55"`, "stay stopped"},
		"raised past it":           {nil, `"name":"weekBudget","value":"90"`, "carry on"},
		"cleared, when it can't be read": {func(srv *Server, project string) {
			must(t, os.WriteFile(paths.ProjectSettings(project), []byte(`{"weekBudget":"50%"}`), 0o600))
			srv.projectSetMu.Lock()
			srv.projectSettingsMoved(project)
			srv.projectSetMu.Unlock()
		}, `"name":"weekBudget","clear":true`, "isn't a number"},
		"if empty, and it isn't":    {nil, `"name":"weekBudget","value":"90","ifEmpty":true`, ""},
		"a way to stop there isn't": {nil, `"name":"weekBudgetStop","value":"later"`, ""},
		"lower after carrying on": {func(srv *Server, _ string) { srv.liftBudgets(nil) },
			`"name":"weekBudget","value":"40"`, "stop straight away"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, project, one, _ := budgetServer(t, "50", "now")
			week(t, srv, 60, later)
			if !srv.budgetStopped(project) {
				t.Fatal("it isn't stopped")
			}
			if c.set != nil {
				c.set(srv, project)
			}
			var asked []questionArgs
			_, err := srv.settingsCall(one, json.RawMessage(`{"project":"this",`+c.args+`}`), func(q questionArgs) (string, error) {
				asked = append(asked, q)
				return askNo, nil
			})
			if c.says == "" && len(asked) != 0 || c.says != "" && (len(asked) != 1 || err == nil || !strings.Contains(asked[0].Body, c.says)) {
				t.Errorf("asked %+v, %v", asked, err)
			}
		})
	}
	srv, _, project, _, _ := budgetServer(t, "85", "now")
	week(t, srv, 58, later)
	p, _ := srv.work.Get(project)
	srv.askBudget(func(q questionArgs) (string, error) {
		if !strings.Contains(q.Body, "From 58%") || !strings.Contains(q.Body, "The week is at 58%, so") {
			t.Errorf("close to it, it says %q", q.Body)
		}
		return askNo, nil
	}, p, 60, true)
}

// Another project's sessions are none of a budget's business.
func TestABudgetIsOneProjects(t *testing.T) {
	srv, ts, project, _, _ := budgetServer(t, "85", "finish")
	other, _ := sessionTab(t, ts, t.TempDir(), "2A1", claude.Working)
	inThe(ts, other, "")
	week(t, srv, 90, time.Now().Add(48*time.Hour))
	if r, asked := finishRowOf(srv, other); asked {
		t.Errorf("it was asked: %+v", r)
	}
	var says []string
	for _, p := range srv.tabsMessage(ts.forWindows()).Projects {
		if p.Budget != "" {
			says = append(says, p.ID)
		}
	}
	if len(says) != 1 || says[0] != project {
		t.Errorf("these say why: %v", says)
	}
}

// Only raising it starts them: changing how it stops doesn't, and nor does
// raising it start one the user asked to stop by hand.
func TestWhatABudgetDoesntStart(t *testing.T) {
	srv, ts, project, one, out := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	stop := func() {
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	}
	week(t, srv, 84, resets)
	stop()
	setBudget(t, srv, project, budgetHow, "now")
	if _, asked := finishRowOf(srv, one); !asked || !srv.budgetStopped(project) {
		t.Error("changing how it stops let it carry on")
	}
	srv.finishUp() // asks nobody new, but now it's by hand
	setBudget(t, srv, project, budgetName, "95")
	if _, asked := finishRowOf(srv, one); !asked || typed(out) != "" {
		t.Errorf("raising it started one stopped by hand: %q", typed(out))
	}
}

// Undoing a lower budget raises it, so that asks too.
func TestUndoingALowerBudgetAsks(t *testing.T) {
	srv, _, project, one, _ := budgetServer(t, "85", "finish")
	c, err := srv.setForProjectAs(project, budgetName, "60", false, by{"Sam", ""})
	must(t, err)
	var asked []questionArgs
	_, err = srv.settingsCall(one, json.RawMessage(`{"undo":"`+c.ID+`"}`), func(q questionArgs) (string, error) {
		asked = append(asked, q)
		return askNo, nil
	})
	if n, _ := srv.projectSettings(project).OwnNumber(budgetName); err == nil || n != 60 || len(asked) != 1 || !strings.Contains(asked[0].Title, "85%") {
		t.Errorf("a no gave %v, a budget of %d, asked %+v", err, n, asked)
	}
}

// One the user asked by hand, and that the budget then paused, is still theirs:
// raising the budget doesn't start it.
func TestABudgetLeavesWhatWasAskedByHand(t *testing.T) {
	srv, ts, project, one, out := budgetServer(t, "85", "now")
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Interrupt", Source: "user"})
	setBudget(t, srv, project, budgetName, "95")
	if _, asked := finishRowOf(srv, one); !asked || strings.Contains(typed(out), carryOnText) {
		t.Errorf("raising it started one stopped by hand: %q", typed(out))
	}
}

// Before every tab is back nothing is looked at, or a project would count as
// stopped with nobody asked.
func TestBudgetsWaitForTheTabs(t *testing.T) {
	srv, _, project, one, _ := budgetServer(t, "85", "finish")
	srv.budgets.ready.Store(false)
	week(t, srv, 90, time.Now().Add(48*time.Hour))
	if _, asked := finishRowOf(srv, one); asked || srv.budgetStopped(project) {
		t.Error("it was looked at too soon")
	}
	srv.budgets.ready.Store(true)
	srv.checkBudgets()
	if _, asked := finishRowOf(srv, one); !asked {
		t.Error("nobody was asked once they were back")
	}
}

// A budget holds its own project's sessions, even with none working when it's
// reached, and no other's.
func TestStopsNowForABudget(t *testing.T) {
	srv, ts, project, one, _ := budgetServer(t, "85", "finish")
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	if _, asked := finishRowOf(srv, one); asked {
		t.Fatal("one that had finished was asked")
	}
	if !srv.stopsNow(project) || srv.stopsNow("another") || srv.stopsNow("") {
		t.Errorf("its own %v, another %v, the top level %v", srv.stopsNow(project), srv.stopsNow("another"), srv.stopsNow(""))
	}
	setBudget(t, srv, project, budgetName, "95")
	if srv.stopsNow(project) {
		t.Error("raising it still holds them")
	}
}

// Asking by hand after a budget has stopped a project doesn't hold the others
// when nobody new was asked.
func TestAskingNobodyHoldsNoOtherProject(t *testing.T) {
	srv, ts, project, one, _ := budgetServer(t, "85", "finish")
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	if n := srv.finishUp(); n != 0 || srv.stopsNow("another") || !srv.stopsNow(project) {
		t.Errorf("asked %d, another held %v, its own %v", n, srv.stopsNow("another"), srv.stopsNow(project))
	}
}

// One the user pauses, or starts again and lets finish, after a budget asked it
// is theirs: raising the budget types nothing into it.
func TestABudgetLeavesWhatTheUserTookOver(t *testing.T) {
	for name, takes := range map[string]func(srv *Server, ts *Tabs, one string){
		"paused": func(srv *Server, ts *Tabs, one string) {
			finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Interrupt", Source: "user"})
		},
		"started again": func(srv *Server, ts *Tabs, one string) {
			finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
			srv.keyTyped(one, uv.Key{Code: uv.KeyEnter})
			finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "now the bread"})
			finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, project, one, out := budgetServer(t, "85", "finish")
			week(t, srv, 85, time.Now().Add(48*time.Hour))
			finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
			takes(srv, ts, one)
			setBudget(t, srv, project, budgetName, "95")
			if strings.Contains(typed(out), carryOnText) || srv.stopsNow(project) {
				t.Errorf("typed %q, still held %v", typed(out), srv.stopsNow(project))
			}
		})
	}
}

// The first figure takes "can't see your usage yet" out of the windows, though
// no budget is reached.
func TestTheFirstFigureReachesTheWindows(t *testing.T) {
	srv, _, project, _, _ := budgetServer(t, "85", "finish")
	c := pipeClient(t, srv)
	c.hello()
	says := func(want string) func(protocol.Message) bool {
		return func(m protocol.Message) bool {
			return slices.ContainsFunc(m.Projects, func(p protocol.ProjectInfo) bool { return p.ID == project && p.Budget == want })
		}
	}
	c.next("no figure yet", says("Budget of 85% of account usage: InOut can't see your usage yet"))
	week(t, srv, 60, time.Now().Add(48*time.Hour))
	c.next("nothing to say", says(""))
}

// A budget holds nothing once its week is over, though every session is stopped
// and so none has given the new week's figure.
func TestABudgetsHoldEndsWithItsWeek(t *testing.T) {
	srv, ts, project, one, _ := budgetServer(t, "85", "finish")
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	if !srv.stopsNow(project) {
		t.Fatal("not held in its week")
	}
	srv.budgets.mu.Lock()
	st := srv.budgets.stops[project]
	st.Resets = time.Now().Add(-time.Minute).Unix()
	srv.budgets.stops[project] = st
	srv.budgets.mu.Unlock()
	if srv.stopsNow(project) {
		t.Error("held after its week")
	}
	if _, asked := finishRowOf(srv, one); !asked {
		t.Error("the session it stopped is no longer on the page")
	}
}

// A notification is cut at its end, so what has happened comes first.
func TestABudgetsNotificationSaysItFirst(t *testing.T) {
	srv, _, _, _, _ := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	said := func(want string) {
		t.Helper()
		if !slices.ContainsFunc(srv.history.list(), func(n protocol.Notification) bool { return n.Text == want }) {
			t.Errorf("no %q in %+v", want, srv.history.list())
		}
	}
	week(t, srv, 83, resets)
	said("Recipe app is stopping: the week is at 83%, and its budget is 85%")

	at, _, project, _, _ := budgetServer(t, "85", "now")
	week(t, at, 86, resets)
	if !slices.ContainsFunc(at.history.list(), func(n protocol.Notification) bool {
		return n.Text == "Recipe app has stopped: the week is at 86%, and its budget is 85%"
	}) {
		t.Errorf("%s at its budget: %+v", project, at.history.list())
	}
}
