package mcp

import "testing"

func TestRunActionReachesTheServer(t *testing.T) {
	f := startFake(t)
	f.answers["act"] = "put b beside a."
	cs := connect(t, "tab1")
	if got, isErr := callTool(t, cs, "run_action", map[string]any{"action": "split-pane", "on": "b", "beside": "a"}); got != "put b beside a." || isErr {
		t.Fatalf("run_action gave %q (error %v)", got, isErr)
	}
	callTool(t, cs, "run_action", nil) // the list
	calls := f.got()
	if len(calls) != 2 || calls[0].Op != "act" || calls[0].Caller != "tab1" ||
		string(calls[0].Args) != `{"action":"split-pane","on":"b","beside":"a"}` || string(calls[1].Args) != `{}` {
		t.Fatalf("the server got %+v", calls)
	}
}
