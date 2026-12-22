package mcp

import "testing"

// list_tabs asks for the project's own tabs unless told all.
func TestListTabsAsksForItsOwnProject(t *testing.T) {
	f := startFake(t)
	f.answers["list"] = []any{}
	cs := connect(t, "tab1")
	callTool(t, cs, "list_tabs", nil)
	callTool(t, cs, "list_tabs", map[string]any{"all": true})
	calls := f.got()
	if len(calls) != 2 || string(calls[0].Args) != `{"own":true}` || string(calls[1].Args) != `{"own":false}` {
		t.Fatalf("the server got %+v", calls)
	}
}
