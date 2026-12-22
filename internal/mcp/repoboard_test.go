package mcp

import "testing"

// The board tools send the project Claude names, and repo when it wants every
// one, and leave out what it doesn't give.
func TestBoardToolsSendTheProjectNamed(t *testing.T) {
	f := startFake(t)
	for _, op := range []string{"board-add", "board-list", "board-update"} {
		f.answers[op] = "b1"
	}
	cs := connect(t, "tab1")
	for _, tc := range []struct {
		tool string
		args map[string]any
		op   string
		sent string
	}{
		{"board_add", map[string]any{"title": "For them", "project": "One"}, "board-add", `{"title":"For them","project":"One"}`},
		{"board_list", map[string]any{"repo": true}, "board-list", `{"repo":true}`},
		{"board_list", map[string]any{"project": "one"}, "board-list", `{"project":"one"}`},
		{"board_update", map[string]any{"id": "one/b2", "take": true}, "board-update", `{"id":"one/b2","take":true}`},
		{"board_update", map[string]any{"id": "b2", "project": "one", "column": "done"}, "board-update", `{"id":"b2","column":"done","project":"one"}`},
	} {
		before := len(f.got())
		if _, isErr := callTool(t, cs, tc.tool, tc.args); isErr {
			t.Errorf("%s failed", tc.tool)
		}
		calls := f.got()
		if len(calls) != before+1 || calls[before].Op != tc.op || string(calls[before].Args) != tc.sent {
			t.Errorf("%s: the server got %+v, want %s %s", tc.tool, calls[before:], tc.op, tc.sent)
		}
	}
}
