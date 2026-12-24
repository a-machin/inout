package server

import (
	"strings"
	"testing"
)

// The user is asked before an agent has everyone finish up, and before it lets
// them carry on. A no does nothing.
func TestAnAgentFinishingUpAsksFirst(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "bell", "eggs")
	args := actArgs{"action": "finish-up"}
	if _, asked, fail := yesCall(t, srv, "act", ids["harness"], askYes, args); !strings.Contains(fail, "no session is working") || len(asked) != 0 {
		t.Fatalf("with none working it gave %q, asked %+v", fail, asked)
	}
	withState(ts, ids["bell"], "s-bell", "working")
	_, asked, fail := yesCall(t, srv, "act", ids["harness"], askNo, args)
	askedOnce(t, asked, "Ask every working session to finish up and stop?", "Working now: bell.")
	if fail == "" || srv.finishMessage().Finish != nil {
		t.Fatalf("a no gave %q, and asked %+v", fail, srv.finishMessage().Finish)
	}
	said, _, fail := yesCall(t, srv, "act", ids["harness"], askYes, args)
	if f := srv.finishMessage().Finish; fail != "" || !strings.Contains(said, "Asked 1 session") || f == nil || len(f.Rows) != 1 || f.Rows[0].Tab != ids["bell"] {
		t.Fatalf("a yes gave %q, %q, and asked %+v", said, fail, f)
	}

	undo := actArgs{"action": "finish-up-undo"}
	if _, _, fail := yesCall(t, srv, "act", ids["harness"], askNo, undo); fail == "" || srv.finishMessage().Finish == nil {
		t.Fatalf("a no to carrying on gave %q", fail)
	}
	_, asked, fail = yesCall(t, srv, "act", ids["harness"], askYes, undo)
	askedOnce(t, asked, "Let the sessions asked to finish up carry on?", "Asked: bell.")
	if fail != "" || srv.finishMessage().Finish != nil {
		t.Errorf("a yes to carrying on gave %q, and left %+v", fail, srv.finishMessage().Finish)
	}
}
