package pane

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// askedFrom is a waiting decision another session of the project asked.
func askedFrom(tab, name string, order int, over ...func(*Decision)) Decision {
	d := mk(over...)
	d.Folder, d.Session, d.From = "/f/inout", "s-"+tab, &Asker{Tab: tab, Name: name, Order: order}
	return d
}

func blocked(d *Decision) { d.Waiting = "blocked" }

// keyed presses keys in the strip, doing what each asks for.
func keyed(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		m = stripStep(m, key(k))
	}
	return m
}

func titled(s string) func(*Decision) { return func(d *Decision) { d.Title = s } }

// blurredLine is the line with the keys in the session.
func blurredLine(t *testing.T, m tea.Model) string {
	t.Helper()
	return strings.Split(view(stripStep(m, tea.BlurMsg{})), "\n")[0]
}

// Under the project's main agent the line has what its sessions ask, a
// blocking one first, with who asked, and enter answers it there.
func TestMainAgentHasItsProjectsDecisions(t *testing.T) {
	counter = 0
	carries := askedFrom("t4", "Colour dials", 4, titled("Which colours to offer"))
	blocks := askedFrom("t5", "Gaps in who's asking", 5, titled("Whose name a note carries"), blocked)
	m, a := stripModel(t, Snapshot{Tab: Tab{ID: "t2", Key: "main", Claude: true}, Session: "s2", Main: true, Others: []Decision{carries, blocks}})
	line := blurredLine(t, m)
	for _, want := range []string{"Whose name a note carries", "from Gaps in who's asking", "+1 more"} {
		if !strings.Contains(line, want) {
			t.Errorf("the line is %q, without %q", line, want)
		}
	}
	m = stripStep(m, tea.FocusMsg{})
	if v := view(m); !strings.Contains(v, "Asked by Gaps in who's asking. Your answer goes there.") {
		t.Errorf("the open decision doesn't say who asked:\n%s", v)
	}
	keyed(m, "1", "enter")
	got, ok := lastOf(a, "strip-answer")
	if !ok || got.ID != blocks.ID || got.Folder != blocks.Folder {
		t.Errorf("answered %+v, want %s", got, blocks.ID)
	}
}

// Its own come before its sessions', but not before one that blocks.
func TestMainAgentsOwnDecisionsComeFirst(t *testing.T) {
	counter = 0
	theirs := askedFrom("t4", "Colour dials", 4)
	blocks := askedFrom("t5", "Gaps", 5, blocked)
	late := askedFrom("t3", "Early tab", 3)
	own := mk(func(d *Decision) { d.Folder, d.Session = "/f/inout", "s2" })
	var got []string
	for _, d := range stripTabs([]Decision{theirs, blocks, late, own}) {
		got = append(got, d.ID)
	}
	if want := strings.Join([]string{blocks.ID, own.ID, late.ID, theirs.ID}, " "); strings.Join(got, " ") != want {
		t.Errorf("in the order %v, want %s", got, want)
	}
}

// A session with none of its own says how many wait in the project, and the
// same key opens those.
func TestSessionWithNoneSaysWhatWaitsInTheProject(t *testing.T) {
	counter = 0
	first := askedFrom("t4", "Colour dials", 4, titled("Which colours to offer"))
	m, a := stripModel(t, Snapshot{Tab: Tab{ID: "t3", Claude: true}, Session: "s3", Others: []Decision{first, askedFrom("t5", "Gaps", 5)}})
	if line := blurredLine(t, m); !strings.Contains(line, "None here · 2 waiting in this project") || !strings.Contains(line, "answer") {
		t.Errorf("the line is %q", line)
	}
	m = stripStep(m, tea.FocusMsg{})
	if v := view(m); !strings.Contains(v, "Which colours to offer") || !strings.Contains(v, "Asked by Colour dials") {
		t.Errorf("stepping in shows\n%s", v)
	}
	m = stripStep(keyed(m, "t"), tea.PasteMsg{Content: "why these?"})
	keyed(m, "enter")
	if got, ok := lastOf(a, "ask"); !ok || got.Tab != "t4" || got.Session != "s-t4" {
		t.Errorf("a question about it went to %+v, want the session that asked", got)
	}
}

// A session keeps to its own while it has any, and answering the last of them
// gives the keys back to it rather than going on to another's.
func TestSessionKeepsToItsOwn(t *testing.T) {
	counter = 0
	own := mk(titled("Where the file goes"), func(d *Decision) { d.Folder, d.Session = "/f/inout", "s3" })
	s := Snapshot{Tab: Tab{ID: "t3", Claude: true}, Session: "s3", Decisions: []Decision{own}, Others: []Decision{askedFrom("t4", "Colour dials", 4, blocked)}}
	m, a := stripModel(t, s)
	if line := blurredLine(t, m); !strings.Contains(line, "Where the file goes") || strings.Contains(line, "more") || strings.Contains(line, "from") {
		t.Errorf("the line is %q", line)
	}
	m = stripStep(m, tea.FocusMsg{})
	own.State, own.Answer = "sent", &Answer{Option: intp(1)}
	s.Decisions = []Decision{own}
	m, cmd := m.Update(s)
	run(cmd)
	if _, left := lastOf(a, "dock-leave"); !left {
		t.Errorf("with its last answered the strip kept the keys, on\n%s", view(m))
	}
	if line := blurredLine(t, m); !strings.Contains(line, "None here · 1 waiting in this project") {
		t.Errorf("then the line is %q", line)
	}
}

// One it asks while the user is on another's leaves that one under the keys.
func TestItsOwnArrivingLeavesTheOneOpen(t *testing.T) {
	counter = 0
	other := askedFrom("t4", "Colour dials", 4, titled("Which colours to offer"))
	s := Snapshot{Tab: Tab{ID: "t3", Claude: true}, Session: "s3", Others: []Decision{other}}
	m, _ := stripModel(t, s)
	s.Decisions = []Decision{mk(blocked, func(d *Decision) { d.Folder, d.Session = "/f/inout", "s3" })}
	m = stripStep(m, s)
	if got := m.(Model).dv.dec; got.ID != other.ID {
		t.Errorf("the keys are on %s, want %s", got.ID, other.ID)
	}
}

// The session's own list has none of the others'.
func TestSessionListLeavesOutOthers(t *testing.T) {
	counter = 0
	m, _ := stripModel(t, Snapshot{Tab: Tab{ID: "t2", Key: "main"}, Session: "s2", Main: true, Others: []Decision{askedFrom("t4", "Colour dials", 4)}})
	if got := m.(Model).listed(); len(got) != 0 {
		t.Errorf("its list has %d", len(got))
	}
}

func TestNonePendingOnlyWithNoneInTheProject(t *testing.T) {
	m, _ := stripModel(t, Snapshot{Tab: Tab{ID: "t3", Claude: true}, Session: "s3"})
	if line := blurredLine(t, m); !strings.Contains(line, "None pending") {
		t.Errorf("the line is %q", line)
	}
}

// u takes back an answer to another session's under its own session, as serve
// finds it by that.
func TestUndoOfAnothersAnswerNamesItsSession(t *testing.T) {
	counter = 0
	d := askedFrom("t4", "Colour dials", 4)
	d.Holding, d.State, d.Answer = true, "ready", &Answer{Option: intp(1)}
	m, a := stripModel(t, Snapshot{Tab: Tab{ID: "t2", Key: "main"}, Session: "s2", Main: true, Others: []Decision{d},
		StripHolds: []Hold{{ID: "h1", Session: d.Session, Keys: []string{tabKey(d)}, Decisions: []string{d.ID}, Until: timeNow().Add(UndoWindow)}}})
	keyed(m, "u")
	if got, ok := lastOf(a, "strip-undo"); !ok || got.ID != "h1" || got.Session != d.Session {
		t.Errorf("undo sent %+v", got)
	}
}
