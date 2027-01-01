package server

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
		name, _, _ := strings.Cut(strings.TrimLeft(plain[at+len("││"):], "▾▸ "), " ")
		if (name == "pa" || name == "pb" || name == "pc") && filledAt(l, ansi.StringWidth(plain[:at]+"││")) {
			on = append(on, name)
		}
	}
	return on
}

// filledAt reports whether the cell at col of a drawn line has a background.
func filledAt(line string, col int) (filled bool) {
	at := 0
	for len(line) > 0 && at <= col {
		if end := strings.IndexByte(line, 'm'); strings.HasPrefix(line, "\x1b[") && end > 0 {
			switch codes := line[2:end]; {
			case strings.Contains(codes, "48;2;"):
				filled = true
			case codes == "", codes == "0", codes == "49", strings.HasSuffix(codes, ";49"):
				filled = false
			}
			line = line[end+1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(line)
		at += ansi.StringWidth(string(r))
		line = line[size:]
	}
	return filled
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

// inOneRepo has pa, pb and pc in one repo with a card in pa to do and one in
// pc doing, and pc its home, whose main agent it gives.
func (j *joined) inOneRepo() (agent string) {
	t := j.t
	t.Helper()
	for _, p := range []string{"pa", "pb", "pc"} {
		must(t, os.MkdirAll(paths.ProjectDir(p), 0o700))
		must(t, j.srv.work.SetRepo(p, "/src/app"))
	}
	must(t, j.srv.work.SetHome("pc", "/src/app"))
	tab, err := j.ts.New("command", t.TempDir(), "agent", []string{"sleep", "3000"})
	must(t, err)
	inProject(j.ts, tab.Record.ID, "pc", "repo", "main", "")
	must(t, j.srv.work.SetMain("pc", tab.Record.ID))
	addTo(t, j.srv, "pa", "from pa", board.Todo, 5) // so To do is the column the cursor is in throughout
	addTo(t, j.srv, "pc", "from the home", board.Doing, 5)
	j.srv.boardRepos(j.srv.work.List())
	for _, p := range []string{"pa", "pb", "pc"} {
		j.srv.refreshBoardFacts(p, true)
	}
	j.srv.resendTabs()
	return tab.Record.ID
}

func (j *joined) openBoard() {
	j.ctrl('b')
	j.typed("B")
}

// toAgent goes from pa's only session to the repo's main agent, with column 2
// still on pa.
func (j *joined) toAgent(agent string) {
	j.t.Helper()
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
	// The project's Notes and Forum are over the repo's rows. Each opens in pa
	// before the next step.
	for _, kind := range []string{"notes", "forum"} {
		j.ctrl('b')
		j.typed("n")
		j.still(standing{tab: j.paTabs(kind), project: "pa"})
	}
	j.ctrl('b')
	j.typed("n")
	j.still(standing{tab: agent, project: "pc"})
}

// listing waits for column 2 to be project's, with each of want in it.
func (j *joined) listing(when, project string, want ...string) {
	j.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		column := j.column2()
		if len(column) > 1 && column[1] == project && !slices.ContainsFunc(want, func(w string) bool {
			return !slices.ContainsFunc(column, func(l string) bool { return strings.Contains(l, w) })
		}) {
			return
		}
		if time.Now().After(deadline) {
			j.t.Fatalf("%s: column 2 isn't %s's with %q:\n%s", when, project, want, j.drawn())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// column2 is column 2's lines, its heading first, without the blank ones.
func (j *joined) column2() (out []string) {
	for _, l := range strings.Split(j.drawn(), "\n") {
		_, after, ok := strings.Cut(l, "│")
		if !ok {
			continue
		}
		row, _, _ := strings.Cut(after, "│")
		if row = strings.Trim(row, " ─"); row != "" {
			out = append(out, row)
		}
	}
	return out
}

// Two projects of one repo have one board: opened from either it's the same
// tab, in that project, with the cursor in its lane, and both their rows count
// the whole repo's cards. From the repo's main agent it opens in the project
// A went there from, not in the agent's own.
func TestRepoBoardFromTwoProjects(t *testing.T) {
	j := joinPrograms(t)
	agent := j.inOneRepo()
	// pb's lane has no card, so it's its heading that is selected; pa's is
	// folded, which leaves its heading selected too.
	j.openBoard()
	id := j.paTabs("board")
	if fail := boardCall(t, j.srv, "board-fold", id, map[string]any{"project": "pa", "folded": true}, nil); fail != "" {
		t.Fatal(fail)
	}
	j.onBoard("opened from pa", id, "pa", "1 · 1")

	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
	j.still(standing{tab: j.ids["b1"], project: "pb"})
	j.openBoard()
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

	j.toAgent(agent)
	j.openBoard()
	j.onBoard("opened from the repo's agent", id, "pa", "2 · 1")
	j.notePrograms()
}

// quiet is the server's once-a-minute look for finished projects, 25 hours
// on.
func (j *joined) quiet(want ...string) {
	j.t.Helper()
	if got := j.srv.autoArchive(time.Now().Add(25 * time.Hour)); !slices.Equal(got, want) {
		j.t.Fatalf("%q archived themselves, want %q", got, want)
	}
}

// A project A is viewing from the repo's main agent doesn't archive itself,
// though the window is in the home. One that has comes back with its REPO rows
// when A goes to a tab of it, and the board leaves an archived one it was in.
func TestRepoRowsWhenProjectsArchiveThemselves(t *testing.T) {
	j := joinPrograms(t)
	agent := j.inOneRepo()
	j.openBoard()
	id := j.paTabs("board")
	j.still(standing{tab: id, project: "pa"})
	j.toAgent(agent)
	j.quiet("pb")
	j.still(standing{tab: agent, project: "pc"})
	j.listing("viewing pa", "pa", "app main agent", "Board", "1 · 1", "a2")

	// Gone on to pb, which brings that back, A isn't viewing pa any more.
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
	j.still(standing{tab: j.ids["b1"], project: "pb"})
	j.quiet("pa")
	j.listing("back in pb", "pb", "app main agent", "Board", "0 · 1", "b1")

	j.openBoard()
	j.onBoard("opened from pb", id, "pb", "0 · 1")
	if p, _ := j.srv.work.Get("pa"); !p.Archived || !p.TabsKept {
		t.Fatalf("pa is %+v once its board tab has gone", p)
	}

	// Back at the agent, column 2 doesn't go back to pa as it's archived.
	j.do(func() tea.Cmd { return j.m.SelectTab(agent) })
	j.still(standing{tab: agent, project: "pc"})
	j.listing("at the agent", "app", "app main agent", "Board") // pc is app's home, so it's called that
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
	j.listing("back in pa", "pa", "app main agent", "Board", "1 · 1", "a2")
	j.notePrograms()
}

// The home archived, by A or as finished: the repo's other projects say so in
// place of its main agent, which no key goes to, and its board is still
// theirs. Restored, the agent is there to start again.
func TestRepoRowsWithTheHomeArchived(t *testing.T) {
	j := joinPrograms(t)
	agent := j.inOneRepo()
	j.toAgent(agent)
	must(t, j.srv.archiveProject("pc", nil))
	eventually(t, 10*time.Second, "the agent to close", func() bool { return j.ts.Get(agent) == nil })
	j.still(standing{tab: j.paTabs("forum"), project: "pa"}) // the last A was on before it
	j.listing("the home archived", "pa", "Its home, pc, is archived", "Board", "1 · 0", "a2")
	j.openBoard()
	id := j.paTabs("board")
	j.still(standing{tab: id, project: "pa"})
	must(t, j.srv.restoreProject("pc"))
	j.listing("the home restored", "pa", "app main agent", "stopped", "1 · 1")
	j.notePrograms()
}
