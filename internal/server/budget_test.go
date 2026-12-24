package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// budgetServer is a server with one working session in a project whose budget
// is n, stopping as how says.
func budgetServer(t *testing.T, n, how string) (srv *Server, ts *Tabs, one, out string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	one, out = sessionTab(t, ts, dir, "1B1", claude.Working)
	setBudget(t, srv, budgetHow, how)
	setBudget(t, srv, budgetName, n)
	return srv, ts, one, out
}

func setBudget(t *testing.T, srv *Server, name, to string) {
	t.Helper()
	if _, err := srv.setForProjectAs(forumProject, name, to, false, by{"Sam", ""}); err != nil {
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
	srv, ts, one, _ := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	if got := srv.budgetSays(forumProject); got != "Budget of 85% of the week: InOut can't see your usage yet" {
		t.Errorf("with no figure it says %q", got)
	}
	week(t, srv, 82.9, resets)
	if _, asked := finishRowOf(srv, one); asked || srv.budgetSays(forumProject) != "" {
		t.Fatalf("under it: asked %v, says %q", asked, srv.budgetSays(forumProject))
	}
	week(t, srv, 83, resets)
	if _, asked := finishRowOf(srv, one); !asked {
		t.Fatal("close to it, nobody was asked")
	}
	if got := srv.budgetSays(forumProject); got != "The week is at 83%. Stopping for your budget of 85%." {
		t.Errorf("close to it: %q", got)
	}
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != finishText {
		t.Errorf("it was told %q", got.Context)
	}
	week(t, srv, 85, resets)
	if got := srv.budgetSays(forumProject); got != "The week is at 85%. Stopped by your budget." {
		t.Errorf("at it: %q", got)
	}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != "" {
		t.Errorf("told again: %q", got.Context)
	}
}

// Once the user lets them carry on, this week's budget is done with. Next
// week's isn't.
func TestBudgetLifted(t *testing.T) {
	srv, _, one, _ := budgetServer(t, "85", "finish")
	resets := time.Now().Add(48 * time.Hour)
	week(t, srv, 86, resets)
	srv.finishUndo()
	week(t, srv, 87, resets)
	if _, asked := finishRowOf(srv, one); asked || srv.budgetSays(forumProject) != "" {
		t.Errorf("carried on, asked %v, says %q", asked, srv.budgetSays(forumProject))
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
		srv, ts, one, out := budgetServer(t, "85", "finish")
		week(t, srv, 86, time.Now().Add(48*time.Hour))
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
		setBudget(t, srv, budgetName, to)
		eventually(t, busy, "it to carry on", func() bool { return typed(out) == "carry on\n" })
		if got := srv.budgetSays(forumProject); got != "" {
			t.Errorf("to %s: it says %q", to, got)
		}
	}
}

// At once sends esc and tells it nothing. One with a question up is left.
func TestBudgetAtOnce(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, out := sessionTab(t, ts, dir, "1B1", claude.Working)
	question, questionOut := sessionTab(t, ts, dir, "1C1", claude.NeedsYou)
	setBudget(t, srv, budgetHow, "now")
	setBudget(t, srv, budgetName, "85")
	resets := time.Now().Add(48 * time.Hour)
	week(t, srv, 84, resets)
	if _, asked := finishRowOf(srv, one); asked {
		t.Fatal("stopped before the budget")
	}
	week(t, srv, 85, resets)
	eventually(t, busy, "esc", func() bool { return strings.Contains(lastLines(ts.Get(one).Term, 40), "^[") || strings.Contains(typed(out), "\x1b") })
	if got := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"}); got.Context != "" {
		t.Errorf("it was told %q", got.Context)
	}
	if _, asked := finishRowOf(srv, question); asked || typed(questionOut) != "" {
		t.Errorf("the one with a question: %v, %q", asked, typed(questionOut))
	}
}

// What stopped is still known after a restart, so nobody is asked twice.
func TestBudgetAcrossARestart(t *testing.T) {
	srv, _, _, _ := budgetServer(t, "85", "finish")
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	eventually(t, busy, "it to be saved", func() bool {
		var next Server
		next.loadUsage()
		return next.budgets.stops[forumProject].Budget == 85
	})
}

// An agent raising or clearing a budget asks the user, and one lowering or
// setting it doesn't.
func TestAnAgentChangingABudget(t *testing.T) {
	srv, _, one, _ := budgetServer(t, "85", "finish")
	set := func(args string, answer string) (asked []questionArgs, err error) {
		_, err = srv.settingsCall(one, json.RawMessage(args), func(q questionArgs) (string, error) {
			asked = append(asked, q)
			return answer, nil
		})
		return asked, err
	}
	is := func(want int) {
		t.Helper()
		if n, _ := srv.projectSettings(forumProject).OwnNumber(budgetName); n != want {
			t.Errorf("the budget is %d, want %d", n, want)
		}
	}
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

// Another project's sessions are none of a budget's business.
func TestABudgetIsOneProjects(t *testing.T) {
	srv, ts, _, _ := budgetServer(t, "85", "finish")
	other, _ := sessionTab(t, ts, t.TempDir(), "2A1", claude.Working)
	inProject(ts, other, "", "", "", "")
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
	if len(says) != 1 || says[0] != forumProject {
		t.Errorf("these say why: %v (%s)", says, protocol.TypeTabs)
	}
}
