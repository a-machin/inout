package server

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/paths"
)

// boardRow is what column 2's Board row says at its right.
func (j *joined) boardRow() string {
	for _, l := range strings.Split(j.drawn(), "\n") {
		if _, after, ok := strings.Cut(l, "Board  "); ok {
			row, _, _ := strings.Cut(after, "│")
			return strings.TrimSpace(row)
		}
	}
	return ""
}

// lanesOn is the board's lanes whose headings are drawn as selected.
func (j *joined) lanesOn() (on []string) {
	var view string
	j.do(func() tea.Cmd { view = j.m.View().Content; return nil })
	for _, l := range strings.Split(view, "\n") {
		plain := ansi.Strip(l)
		at := strings.LastIndex(plain, "││")
		if at < 0 {
			continue
		}
		main := ansi.TruncateLeft(l, ansi.StringWidth(plain[:at]+"││"), "")
		name, _, _ := strings.Cut(strings.TrimLeft(ansi.Strip(main), "▾▸ "), " ")
		if (name == "pa" || name == "pb" || name == "pc") && strings.Contains(main, "48;2;") {
			on = append(on, name)
		}
	}
	return on
}

// onBoard waits for both sides to be on board tab id in project, with the
// cursor in project's lane, column 2 on project, and the repo's count on its
// Board row, and gives how many board tabs there are.
func (j *joined) onBoard(when, id, project, count string) {
	j.t.Helper()
	j.still(standing{tab: id, project: project})
	if got := j.ts.Get(id).Record.ProjectID; got != project {
		j.t.Fatalf("%s: the board is in %q, want %q", when, got, project)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		on, row := j.lanesOn(), j.boardRow()
		if len(on) == 1 && on[0] == project && row == count {
			break
		}
		if time.Now().After(deadline) {
			j.t.Fatalf("%s: the lanes selected are %q and the Board row says %q, want %s and %q:\n%s", when, on, row, project, count, j.drawn())
		}
		time.Sleep(20 * time.Millisecond)
	}
	boards := 0
	for _, tab := range j.ts.List() {
		if tab.Record.Kind == "board" {
			boards++
		}
	}
	if boards != 1 {
		j.t.Fatalf("%s: %d board tabs, want one", when, boards)
	}
}

// Two projects of one repo have one board: opened from either it's the same
// tab, in that project, with the cursor in its lane, and both their rows count
// the whole repo's cards. From the repo's main agent it opens in the project
// A went there from, not in the agent's own.
func TestRepoBoardFromTwoProjects(t *testing.T) {
	j := joinPrograms(t)
	for _, p := range []string{"pa", "pb", "pc"} {
		must(t, os.MkdirAll(paths.ProjectDir(p), 0o700))
		must(t, j.srv.work.SetRepo(p, "/src/app"))
	}
	must(t, j.srv.work.SetHome("pc", "/src/app"))
	agent, err := j.ts.New("command", t.TempDir(), "agent", []string{"sleep", "3000"})
	must(t, err)
	inProject(j.ts, agent.Record.ID, "pc", "repo", "main", "")
	must(t, j.srv.work.SetMain("pc", agent.Record.ID))
	addTo(t, j.srv, "pa", "from pa", board.Todo, 5)
	addTo(t, j.srv, "pc", "from the home", board.Doing, 5) // so To do is the column the cursor is in throughout
	// pb's lane has no card, so it's its heading that is selected; pa's is
	// folded, which leaves its heading selected too.
	j.srv.boardRepos(j.srv.work.List())
	for _, p := range []string{"pa", "pb", "pc"} {
		j.srv.refreshBoardFacts(p, true)
	}
	j.srv.resendTabs()
	open := func() {
		j.ctrl('b')
		j.typed("B")
	}

	open()
	id := j.paTabs("board")
	if fail := boardCall(t, j.srv, "board-fold", id, map[string]any{"project": "pa", "folded": true}, nil); fail != "" {
		t.Fatal(fail)
	}
	j.onBoard("opened from pa", id, "pa", "1 · 1")

	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
	j.still(standing{tab: j.ids["b1"], project: "pb"})
	open()
	j.onBoard("opened from pb", id, "pb", "1 · 1")

	// What A adds there is pb's, and counts in both.
	j.typed("a")
	j.typed("made in pb\r")
	eventually(t, 10*time.Second, "pb to have the card", func() bool {
		b, err := j.srv.boardFor("pb")
		if err != nil {
			return false
		}
		cards, err := b.List("made in pb", "")
		return err == nil && len(cards) == 1
	})
	eventually(t, 10*time.Second, "pb's row to count it", func() bool { return j.boardRow() == "2 · 1" })

	// Next from pa's only session is the repo's agent, with column 2 still on pa.
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
	j.ctrl('b')
	j.typed("n")
	j.still(standing{tab: agent.Record.ID, project: "pc"})
	open()
	j.onBoard("opened from the repo's agent", id, "pa", "2 · 1")
	j.notePrograms()
}
