//go:build inouttest

package plugin

import (
	"bufio"
	"encoding/json"
	"io"
)

// A built-in echo, compiled in only with -tags inouttest, so tests have a
// built-in to start through "inout builtin echo". It answers initialize and
// shutdown, and exits after shutdown.
func init() {
	RegisterBuiltin(Builtin{
		ID: "echo",
		Manifest: []byte(`schema = 1
id = "echo"
name = "Echo"
version = "0.1.0"
api = 1
activation = ["startup"]
permissions = []

[run]
command = ["placeholder"]
`),
		Main: echoMain,
	})
}

func echoMain(stdin io.Reader, stdout, _ io.Writer) int {
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	enc := json.NewEncoder(stdout)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || len(m.ID) == 0 {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
		switch m.Method {
		case "initialize":
			reply["result"] = InitResult{API: APILevel, Subscribe: []string{}}
		case "shutdown":
			reply["result"] = map[string]any{}
		default:
			reply["error"] = &Error{Code: CodeNoMethod, Message: "no method " + m.Method}
		}
		if enc.Encode(reply) != nil {
			return 1
		}
		if m.Method == "shutdown" {
			return 0
		}
	}
	return 0
}
