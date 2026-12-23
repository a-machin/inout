// Package readers has the conversation reader of every agent InOut can read,
// by the name an agent's definition gives. It's the one place that knows them
// all: a feature is handed a conversation.Reader.
package readers

import (
	"path/filepath"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
)

// In is every reader, of the conversations kept in home, the person's home
// folder. With "" for home they find none.
func In(home string) conversation.Readers {
	projects := ""
	if home != "" {
		projects = filepath.Join(home, ".claude", "projects")
	}
	return conversation.Readers{"claude": claude.NewReader(projects)}
}

// Claude is Claude Code's, for a caller that doesn't yet go by its tab's
// agent.
func Claude(home string) conversation.Reader { return In(home)["claude"] }
