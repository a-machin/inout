package improvements

import (
	"slices"
	"strings"
	"testing"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

// The weekly run's notification names this key, and other sessions open the
// tab by these ids.
func TestTabDeclared(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_BIN", "/opt/inout")
	b, ok := pluginapi.FindBuiltin("improvements")
	if !ok {
		t.Fatal("not registered")
	}
	m, err := pluginapi.BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	sp := m.Spaces[0]
	if !sp.Tab() || sp.Scope != pluginapi.ScopeGlobal || sp.ID != "improvements.tab" ||
		!slices.Equal(sp.Command, []string{"/opt/inout", "builtin", "improvements", "tab"}) {
		t.Errorf("space %+v", sp)
	}
	if c := m.Commands[0]; c.ID != "improvements.show" || c.Space != sp.ID {
		t.Errorf("command %+v", c)
	}
	if k := m.Keys[0]; k.Key != "prefix i" || k.Command != "improvements.show" {
		t.Errorf("key %+v", k)
	}
}

func TestMainAnswersInOut(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","method":"space/shown","params":{}}
not json
{"jsonrpc":"2.0","id":2,"method":"what"}
{"jsonrpc":"2.0","id":3,"method":"shutdown"}
{"jsonrpc":"2.0","id":4,"method":"initialize"}
`
	var out strings.Builder
	if code := Main(strings.NewReader(in), &out, &out); code != 0 {
		t.Errorf("exit %d", code)
	}
	want := `{"id":1,"jsonrpc":"2.0","result":{"api":1,"subscribe":[]}}
{"error":{"code":-32601,"message":"no method what"},"id":2,"jsonrpc":"2.0"}
{"id":3,"jsonrpc":"2.0","result":null}
`
	if out.String() != want {
		t.Errorf("answered\n%s", out.String())
	}
}
