package claude

import (
	"testing"

	"github.com/AaronMachin/inout/internal/conversation"
)

// A call that writes a file has "content":" in its input, as a reply in plain
// text does. Someone after messages only shouldn't wait for it to be decoded:
// it can be megabytes.
func TestCallsArePassedOverForMessages(t *testing.T) {
	for line, want := range map[string]bool{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"content":"x"}}]}}`: false,
		`{"type":"assistant","message":{"content":"a reply with \"tool_use\" in it"}}`:                            true,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"x"},{"type":"tool_use"}]}}`:             true,
	} {
		if got := mayHave([]byte(line), conversation.Messages); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}
