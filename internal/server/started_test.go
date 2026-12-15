package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/store"
)

// Only a Claude session newly started in the bar counts as started: a
// resumed one (a restart or a reopen), a float and a shell don't.
func TestIsNewSession(t *testing.T) {
	for _, tt := range []struct {
		name string
		rec  store.TabRecord
		want bool
	}{
		{"new claude", store.TabRecord{Kind: "claude", Argv: []string{"claude"}}, true},
		{"resumed", store.TabRecord{Kind: "claude", Argv: []string{"claude", "--resume", "s1"}}, false},
		{"float", store.TabRecord{Kind: "claude", FloatOf: "t1"}, false},
		{"shell", store.TabRecord{Kind: "shell"}, false},
	} {
		if got := isNewSession(tt.rec); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
