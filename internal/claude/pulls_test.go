package claude

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/linkscan"
)

func TestFindPull(t *testing.T) {
	const shelf = "https://github.com/example/shelf/pull/51"
	call := func(command string) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-12-09T10:00:00Z","message":{"content":[{"type":"tool_use","id":"c1","name":"Bash","input":{"command":%q}}]}}`, command)
	}
	printed := func(text string, failed bool) string {
		return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-09T10:01:00Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","is_error":%v,"content":%q}]}}`, failed, text)
	}
	typed := func(text string) string {
		return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-09T10:02:00Z","message":{"role":"user","content":%q}}`, text)
	}
	link := `{"type":"pr-link","prUrl":"` + shelf + `","timestamp":"2026-12-09T10:03:00Z"}`
	asked, _ := linkscan.AsksPull(shelf)
	none := func() error { return nil }
	for _, c := range []struct {
		name  string
		lines []string
		how   PullHow
		at    string
	}{
		{"opened", []string{call("git push && gh pr create --fill"), printed("Creating pull request\n"+shelf+"\n", false), typed(shelf + " is in"), link}, PullOpened, "10:01"},
		{"there was one already", []string{call("gh pr create"), printed("a pull request already exists: "+shelf, true)}, PullSeen, "10:01"},
		{"opened another", []string{call("gh pr create"), printed("after "+shelf+"\nhttps://github.com/example/shelf/pull/52", false)}, PullSeen, "10:01"},
		{"Claude Code says so", []string{link, typed("see " + shelf)}, PullOn, "10:03"},
		{"listed", []string{call("gh pr list"), printed("51 "+shelf, false)}, PullSeen, "10:01"},
		{"spoken of", []string{typed("look at " + shelf + "/files"), strings.Repeat("x", 300<<10)}, PullSeen, "10:02"},
		{"a longer number", []string{typed("look at " + shelf + "2")}, PullNone, "00:00"},
		{"nothing", nil, PullNone, "00:00"},
	} {
		path := filepath.Join(t.TempDir(), "s.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(append(c.lines, ""), "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := FindPull(path, asked, none)
		if err != nil || got.How != c.how || got.At.Format("15:04") != c.at || (got.Name == "example/shelf #51") != (c.how != PullNone) {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
		stop := errors.New("stop")
		if _, err := FindPull(path, asked, func() error { return stop }); err != stop {
			t.Errorf("%s: told to stop it gives %v", c.name, err)
		}
	}
}
