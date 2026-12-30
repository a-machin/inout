package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

// The user is asked before an agent has everyone finish up, and before it lets
// them carry on, whichever agent it is. A no does nothing, and a yes does what
// the palette's command does.
func TestAnAgentFinishingUpAsksFirst(t *testing.T) {
	for _, by := range []string{"harness", "agent"} {
		srv, ts, ids, _, _ := harnessServer(t, "agent", "bell", "eggs")
		args := actArgs{"action": "finish-up"}
		if _, asked, fail := yesCall(t, srv, "act", ids[by], askYes, args); !strings.Contains(fail, "no session is working") || len(asked) != 0 {
			t.Fatalf("with none working it gave %q, asked %+v", fail, asked)
		}
		withState(ts, ids["bell"], "s-bell", "working")
		_, asked, fail := yesCall(t, srv, "act", ids[by], askNo, args)
		askedOnce(t, asked, "Ask every working session to finish up and stop?", "1 is working now: bell.", "about 265 tokens each")
		if fail != "the user said no, so nothing was changed" || srv.finishMessage().Finish != nil {
			t.Fatalf("a no gave %q, and asked %+v", fail, srv.finishMessage().Finish)
		}
		if _, _, fail := yesCall(t, srv, "act", ids[by], askNobody, args); fail == "" || srv.finishMessage().Finish != nil {
			t.Fatalf("with no window open it gave %q, and asked %+v", fail, srv.finishMessage().Finish)
		}
		if got := srv.finishTell(ids["bell"], "s-bell", "PostToolUse"); got != "" {
			t.Fatalf("without a yes it was told %q", got)
		}
		// One that starts while the question is up is one of every session.
		said, _, fail := yesCallThen(t, srv, "act", ids[by], args, func(questionArgs) string {
			withState(ts, ids["eggs"], "s-eggs", "working")
			return askYes
		})
		if f := srv.finishMessage().Finish; fail != "" || !strings.Contains(said, "Asked 2 sessions") || f == nil || len(f.Rows) != 2 {
			t.Fatalf("a yes gave %q, %q, and asked %+v", said, fail, f)
		}
		if got := srv.finishTell(ids["bell"], "s-bell", "PostToolUse"); got != finishText {
			t.Fatalf("after a yes it was told %q", got)
		}

		undo := actArgs{"action": "finish-up-undo"}
		if _, _, fail := yesCall(t, srv, "act", ids[by], askNo, undo); fail == "" || srv.finishMessage().Finish == nil {
			t.Fatalf("a no to carrying on gave %q", fail)
		}
		_, asked, fail = yesCall(t, srv, "act", ids[by], askYes, undo)
		askedOnce(t, asked, "Let the sessions asked to finish up carry on?", "would start: 0.", "bell", "eggs")
		if fail != "" || srv.finishMessage().Finish != nil {
			t.Errorf("a yes to carrying on gave %q, and left %+v", fail, srv.finishMessage().Finish)
		}
		if _, asked, fail := yesCall(t, srv, "act", ids[by], askYes, undo); !strings.Contains(fail, "no session has been asked") || len(asked) != 0 {
			t.Errorf("with nobody asked it gave %q, asked %+v", fail, asked)
		}
	}
}

// Letting them carry on lifts the budgets that stopped projects, so the
// question names them, and a yes is no good for one that wasn't named.
func TestAnAgentLettingThemCarryOnSaysWhichBudgetsLift(t *testing.T) {
	srv, ts, _, one, _ := budgetServer(t, "85", "finish")
	two, _ := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	srv.finishUp()
	undo := actArgs{"action": "finish-up-undo"}
	_, asked, fail := yesCallThen(t, srv, "act", two, undo, func(questionArgs) string {
		week(t, srv, 85, time.Now().Add(48*time.Hour))
		return askYes
	})
	project := ts.Get(one).Record.ProjectID
	if len(asked) != 1 || strings.Contains(asked[0].Body, "is lifted") || fail != errChangedMeanwhile.Error() || !srv.budgetStopped(project) {
		t.Fatalf("a budget reached meanwhile gave %q, asked %+v", fail, asked)
	}
	_, asked, fail = yesCall(t, srv, "act", two, askYes, undo)
	askedOnce(t, asked, "Let the sessions asked to finish up carry on?", "The usage budget that stopped "+srv.projectWords(project)+" is lifted")
	if fail != "" || srv.budgetStopped(project) {
		t.Errorf("a yes gave %q, and stopped is %v", fail, srv.budgetStopped(project))
	}
}
