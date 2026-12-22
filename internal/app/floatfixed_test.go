package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// fixedKeys is the key of each tab the project's float asks for, by its name,
// which is its tab's kind and its message's type too.
var fixedKeys = map[string][]string{
	"notes": {"ctrl+shift+e"},
	"forum": {"ctrl+b", "f"},
	"board": {"ctrl+b", "B"},
}

// fixedTabOf is project's tab of kind.
func fixedTabOf(id, kind, project string) protocol.TabInfo {
	if kind == "notes" {
		return notesTabOf(id, project)
	}
	return protocol.TabInfo{ID: id, Name: upperFirst(kind), Kind: kind, ProjectID: project, Running: true}
}

// askedFixed opens the project's float on its tab called name by the tab's
// key, and gives what that asked for.
func askedFixed(t *testing.T, h *harness, name string) protocol.Message {
	t.Helper()
	if f := h.m.openScope(); f == nil || f.scope != ProjectFloat {
		h.press(`ctrl+\`)
	}
	h.srv.take()
	h.press(fixedKeys[name]...)
	wantScope(t, h, name+"'s key", ProjectFloat, name)
	return h.srv.last(t, name)
}

// answerFixed is the server's answer to ask: it's tab id.
func answerFixed(h *harness, ask protocol.Message, id string) {
	h.t.Helper()
	h.server(protocol.Message{Type: ask.Type, ID: ask.ID, Project: ask.Project, Tab: id})
}

// wantTab checks that the project's float is open on its tab called name, and
// that it's tab id.
func wantTab(t *testing.T, h *harness, when, name, id string) {
	t.Helper()
	wantScope(t, h, when, ProjectFloat, name)
	if got := h.m.openScope().Tab(); got != id {
		t.Fatalf("%s: the float shows tab %q, want %q", when, got, id)
	}
}

// openFixed opens the project's float on its tab called name, which comes as
// id, with extra listed too.
func openFixed(t *testing.T, h *harness, name, id string, extra ...protocol.TabInfo) {
	t.Helper()
	ask := askedFixed(t, h, name)
	bring(h, append(extra, fixedTabOf(id, name, ask.Project))...)
	answerFixed(h, ask, id)
	wantTab(t, h, name, name, id)
	h.srv.take()
}

// A tab that isn't open is asked for with Stay, so the window doesn't move,
// and shows once its own answer comes. One that's there isn't asked for.
func TestFixedTabsAskWithStay(t *testing.T) {
	for name, title := range map[string]string{"notes": "Notes", "forum": "Forum", "board": "Board"} {
		t.Run(name, func(t *testing.T) {
			h := listWindow(t, "b1")
			ask := askedFixed(t, h, name)
			if !ask.Stay || ask.Project != "pb" || ask.ID == "" {
				t.Fatalf("asked for %+v, want Beta's with Stay", ask)
			}
			if !strings.Contains(h.plain(), spaceStarting) || !strings.Contains(scopeTitle(h), "Beta › "+title) {
				t.Errorf("nothing says it's starting:\n%s", h.plain())
			}
			other := protocol.Message{Type: ask.Type, ID: "someone-else", Project: "pa"}
			bring(h, fixedTabOf("xa", name, "pa"), fixedTabOf("x", name, "pb"))
			answerFixed(h, other, "xa")
			if got := h.m.openScope().Tab(); got != "" {
				t.Fatalf("another ask's answer shows %q", got)
			}
			h.srv.take()
			answerFixed(h, ask, "x")
			wantShows(t, h, "the answer", "b1+x:x")
			wantKeyTo(t, h, "the answer", "x")
			wantOn(t, h, "pb", "b1", "the answer")

			h.press(fixedKeys[name]...)
			wantNone(t, h, "its key again")
			h.press(`ctrl+\`)
			wantTab(t, h, "opened again", name, "x")
			h.srv.none(t, name)

			// Refused, or answered with a tab that has gone, the float closes
			// and the bottom bar says why.
			h = listWindow(t, "b1")
			ask = askedFixed(t, h, name)
			h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "It couldn't be opened"})
			wantNone(t, h, "refused")
			if !strings.HasPrefix(h.m.notice, "It couldn't be opened") {
				t.Errorf("refused: notice %q", h.m.notice)
			}
			h = listWindow(t, "b1")
			answerFixed(h, askedFixed(t, h, name), "gone")
			wantNone(t, h, "answered with a tab that has gone")
			if !strings.HasPrefix(h.m.notice, title+" didn't open") {
				t.Errorf("a tab that has gone: notice %q", h.m.notice)
			}
		})
	}

	// Answers that come late and out of order are each their own ask's.
	h := listWindow(t, "b1")
	forum, board := askedFixed(t, h, "forum"), askedFixed(t, h, "board")
	bring(h, fixedTabOf("f", "forum", "pb"), fixedTabOf("b", "board", "pb"))
	answerFixed(h, forum, "f")
	wantScope(t, h, "the forum's late answer", ProjectFloat, "board")
	wantKeyTo(t, h, "the forum's late answer", "")
	answerFixed(h, board, "b")
	if to := keysTo(h.srv.take()); !slices.Equal(to, []string{"b"}) {
		t.Errorf("what was typed for the board went to %q", to)
	}
}

// What's typed for the forum or the board before it's there goes to it, and
// nowhere once A has gone elsewhere: its keys mean something there.
func TestTypedForTheForumIsDropped(t *testing.T) {
	for _, name := range []string{"forum", "board"} {
		for how, away := range map[string][]string{"closed": {`ctrl+\`}, "changed": {"ctrl+b", "1"}} {
			h := listWindow(t, "b1")
			ask := askedFixed(t, h, name)
			typeText(h, "dd")
			h.press(away...)
			bring(h, fixedTabOf("x", name, "pb"))
			answerFixed(h, ask, "x")
			if to := keysTo(h.srv.take()); len(to) != 0 {
				t.Errorf("%s, %s: keys went to %q", name, how, to)
			}
		}
	}
}

// What A types before the notes are there is theirs, whatever A does before
// they come. It's sent once, in order, and to no other project's.
func TestTypedNotesAreKeptWhenClosedEarly(t *testing.T) {
	for how, c := range map[string]struct {
		do   func(h *harness)
		want string
	}{
		"stays":                {func(*harness) {}, "milk"},
		"esc":                  {func(h *harness) { h.press("esc") }, "milk"},
		"its key":              {func(h *harness) { h.press("ctrl+shift+e") }, "milk"},
		"a click outside":      {func(h *harness) { h.clicked(5, 45) }, "milk"},
		"the global float":     {func(h *harness) { h.press("ctrl+|") }, "milk"},
		"the palette":          {func(h *harness) { h.press("ctrl+alt+p") }, "milk"},
		"another session":      {func(h *harness) { h.m.SelectTab("b1") }, "milk"},
		"swapped away":         {func(h *harness) { h.press("ctrl+shift+n") }, "milk"},
		"a new shell":          {func(h *harness) { h.press("ctrl+t") }, "milk"},
		"swapped and back":     {func(h *harness) { h.press("ctrl+shift+n", "ctrl+shift+p"); typeText(h, "!") }, "milk!"},
		"closed and open":      {func(h *harness) { h.press("esc", "ctrl+shift+e"); h.press(`ctrl+\`); typeText(h, "!") }, "milk!"},
		"to the notes as well": {func(h *harness) { h.press("esc", "ctrl+shift+e") }, "milk"},
	} {
		t.Run(how, func(t *testing.T) {
			h := listWindow(t, "a1")
			askedFixed(t, h, "notes")
			typeText(h, "mil")
			h.press("k")
			c.do(h)
			bring(h, notesTabOf("other", "pb"))
			if to := keysTo(h.srv.take()); len(to) != 0 {
				t.Fatalf("keys went to %q before they came", to)
			}
			bring(h, notesTabOf("other", "pb"), notesTabOf("nt", "pa"))
			bring(h, notesTabOf("other", "pb"), notesTabOf("nt", "pa"))
			sent := h.srv.take()
			if got := typedTo(sent, "nt"); got != c.want || len(keysTo(sent)) != len(c.want) {
				t.Fatalf("the notes got %q, keys went to %q; want %q", got, keysTo(sent), c.want)
			}
		})
	}

	// Typed between the list and the answer it's for the same notes.
	h := listWindow(t, "a1")
	ask := askedFixed(t, h, "notes")
	typeText(h, "mi")
	bring(h, notesTabOf("nt", "pa"))
	typeText(h, "lk")
	h.update(tea.PasteMsg{Content: " and eggs"})
	answerFixed(h, ask, "nt")
	typeText(h, "!")
	if got := typedTo(h.srv.take(), "nt"); got != "milk< and eggs>!" {
		t.Errorf("the notes got %q", got)
	}

	// However much it is.
	h = listWindow(t, "a1")
	askedFixed(t, h, "notes")
	long := strings.Repeat("a long line ", heldMax/10)
	h.update(tea.PasteMsg{Content: long})
	h.press("esc")
	bring(h, notesTabOf("nt", "pa"))
	if got := typedTo(h.srv.take(), "nt"); got != "<"+long+">" {
		t.Errorf("the notes got %d bytes of %d", len(got), len(long))
	}
}

// Notes that don't open keep what was typed for when they do, and the bottom
// bar says so. A lost server is asked again.
func TestTypedNotesAreKeptWhenRefused(t *testing.T) {
	const kept = "The notes are stuck. What you typed is kept for when they next open."
	for how, closes := range map[string][]string{"open": nil, "closed": {"esc"}} {
		h := listWindow(t, "a1")
		ask := askedFixed(t, h, "notes")
		typeText(h, "milk")
		h.press(closes...)
		h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "The notes are stuck"})
		wantNone(t, h, how)
		if want := strings.TrimSuffix(kept, "."); !strings.HasPrefix(h.m.notice, want) {
			t.Errorf("%s: notice %q, want %q", how, h.m.notice, want)
		}
		bring(h, notesTabOf("nt", "pa"))
		if got := typedTo(h.srv.take(), "nt"); got != "milk" {
			t.Errorf("%s: the notes got %q", how, got)
		}
	}

	// With nothing typed there's nothing to say about it.
	h := listWindow(t, "a1")
	ask := askedFixed(t, h, "notes")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "The notes are stuck"})
	if strings.Contains(h.m.notice, "kept") {
		t.Errorf("nothing typed: notice %q", h.m.notice)
	}

	h = listWindow(t, "a1")
	ask = askedFixed(t, h, "notes")
	typeText(h, "milk")
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	again := h.srv.last(t, protocol.TypeNotes)
	if again.Project != "pa" || !again.Stay || again.ID == ask.ID {
		t.Fatalf("after a reconnect it asked for %+v", again)
	}
	bring(h, notesTabOf("nt", "pa"))
	if got := typedTo(h.srv.take(), "nt"); got != "milk" {
		t.Errorf("after a reconnect the notes got %q", got)
	}
}

// Esc in the notes closes the float, there or still to come, and is never the
// editor's, from a click on a hint of its own either.
func TestNotesEscCloses(t *testing.T) {
	h := listWindow(t, "a1")
	askedFixed(t, h, "notes")
	h.press("esc")
	wantNone(t, h, "esc before they come")

	for how, esc := range map[string]func(h *harness){
		"esc":              func(h *harness) { h.press("esc") },
		"esc after typing": func(h *harness) { h.press("x"); h.srv.take(); h.press("esc") },
		"a hint for it":    func(h *harness) { h.m.runHint(Hint{Key: "esc", Label: "x", Press: "esc", Tab: "nt"}) },
	} {
		h := listWindow(t, "a1")
		openFixed(t, h, "notes", "nt")
		esc(h)
		wantNone(t, h, how)
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Errorf("%s: it went to %q", how, to)
		}
		wantKeyTo(t, h, how, "a1")
		h.srv.none(t, protocol.TypeClose)
	}
}

// escUnused is the server saying that tab's program had no use for esc.
func escUnused(h *harness, tab string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeEscUnused, Tab: tab})
}

// Esc in the forum and the board is the program's. When it had no use for it
// the float closes, and only for the tab that's showing in the float.
func TestEscUnusedClosesOnlyTheFloat(t *testing.T) {
	for _, name := range []string{"forum", "board"} {
		h := listWindow(t, "b1")
		openFixed(t, h, name, "x", fixedTabOf("other", name, "pa"))
		h.press("esc")
		if to := keysTo(h.srv.take()); !slices.Equal(to, []string{"x"}) {
			t.Fatalf("%s: esc went to %q", name, to)
		}
		wantScope(t, h, "esc", ProjectFloat, name)
		escUnused(h, "other")
		escUnused(h, "b1")
		escUnused(h, "")
		wantScope(t, h, "other tabs' escs", ProjectFloat, name)
		escUnused(h, "x")
		wantNone(t, h, "its esc unused")
		if h.m.notice != "" {
			t.Errorf("%s: notice %q", name, h.m.notice)
		}
		wantKeyTo(t, h, "its esc unused", "b1")
	}

	// Swapped to another tab of the float, or with no float, it does nothing.
	h := listWindow(t, "b1")
	openFixed(t, h, "forum", "x")
	h.press("esc", "ctrl+b", "1")
	escUnused(h, "x")
	wantScope(t, h, "on another tab", ProjectFloat, "harness")
	h.press(`ctrl+\`)
	h.m.SelectTab("x")
	h.press("esc")
	h.srv.take()
	escUnused(h, "x")
	if s := h.m.Selection(); s.Tab != "x" || len(showsIn(h.srv.take())) != 0 {
		t.Errorf("in the main area it went to %+v", s)
	}
	// In both at once the float closes, and the main area stays on it.
	h.press(`ctrl+\`, "ctrl+b", "f", "esc")
	escUnused(h, "x")
	wantNone(t, h, "in both")
	wantKeyTo(t, h, "in both", "x")

	// One typed before the tab came counts, and so does a click on the hint.
	h = listWindow(t, "b1")
	ask := askedFixed(t, h, "forum")
	h.press("esc")
	bring(h, fixedTabOf("x", "forum", "pb"))
	answerFixed(h, ask, "x")
	escUnused(h, "x")
	wantNone(t, h, "typed before it came")
	h.press(`ctrl+\`, "y")
	h.m.runHint(Hint{Key: "esc", Label: "back", Press: "esc", Tab: "x"})
	escUnused(h, "x")
	wantNone(t, h, "a click on the hint")
	if !h.m.stoppedAt.IsZero() {
		t.Errorf("a click on the hint stopped A typing: %q", h.m.notice)
	}
}

// Anything A has pressed since the esc means they're not done there.
func TestTypingAfterEscKeepsTheFloat(t *testing.T) {
	for how, then := range map[string]func(h *harness){
		"a key":          func(h *harness) { h.press("x") },
		"the prefix":     func(h *harness) { h.press("ctrl+b", "esc") },
		"a paste":        func(h *harness) { h.update(tea.PasteMsg{Content: "x"}) },
		"a click":        func(h *harness) { in := h.m.openScope().Inner(h.m); h.clicked(in.X+2, in.Y+2) },
		"another hint":   func(h *harness) { h.m.runHint(Hint{Key: "e", Label: "edit", Press: "e", Tab: "x"}) },
		"the bar's hint": func(h *harness) { h.m.runHint(Hint{Key: "x", Label: "rename", Action: keys.RenameTab}) },
		"there and back": func(h *harness) { h.press("ctrl+shift+n", "ctrl+shift+p") },
	} {
		h := listWindow(t, "b1")
		openFixed(t, h, "board", "x")
		h.press("esc")
		then(h)
		escUnused(h, "x")
		wantScope(t, h, how+" after esc", ProjectFloat, "board")
		h.press("esc")
		escUnused(h, "x")
		wantNone(t, h, how+", then esc again")
	}
}

// The forum in the float is seen as one in the main area is: as it comes into
// view, and as posts come while it's there.
func TestForumInTheFloatCountsAsSeen(t *testing.T) {
	news := func(h *harness, n int, post string, extra ...protocol.TabInfo) {
		projects := slices.Clone(listProjects)
		projects[0].ForumNew, projects[0].ForumLatest = n, &protocol.ForumPost{ID: post}
		projects[1].ForumNew, projects[1].ForumLatest = n, &protocol.ForumPost{ID: post}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), extra...), Projects: projects, Project: h.m.project})
	}
	want := func(h *harness, when string, projects ...string) {
		t.Helper()
		var got []string
		for _, m := range forumSeens(h) {
			got = append(got, m.Project)
		}
		if !slices.Equal(got, projects) {
			t.Fatalf("%s: told of %q, want %q", when, got, projects)
		}
	}
	h := listWindow(t, "a1")
	news(h, 3, "p3")
	h.press(`ctrl+\`)
	want(h, "on the harness")
	h.press("ctrl+b", "f")
	want(h, "on the forum", "pa")
	news(h, 3, "p3")
	want(h, "the same news")
	news(h, 0, "p3")
	news(h, 1, "p4")
	want(h, "a post as it shows", "pa")
	h.press("ctrl+b", "1")
	news(h, 1, "p5")
	want(h, "away from it")
	h.press("ctrl+b", "f")
	want(h, "back on it", "pa")
	h.press(`ctrl+\`)
	news(h, 2, "p6")
	want(h, "closed")

	// A forum in the main area is still on show with another project's over it.
	h = listWindow(t, "fa")
	h.srv.take()
	h.m.openScopeOf(ProjectFloat, "pb", "forum")
	fb := fixedTabOf("fb", "forum", "pb")
	answered := h.srv.last(t, "forum")
	news(h, 1, "p1", fb)
	answerFixed(h, answered, "fb")
	want(h, "two forums", "pa", "pb")
	news(h, 1, "p1", fb)
	want(h, "the same news of two forums")
	news(h, 1, "p2", fb)
	want(h, "posts in both", "pb", "pa")

	// One still being brought back has nothing to see until it's there.
	for how, open := range map[string]func(h *harness){
		"float":     func(h *harness) { h.m.openScopeOf(ProjectFloat, "pb", "forum") },
		"main area": func(h *harness) { h.m.SelectTab("fb") },
	} {
		h = listWindow(t, "b1")
		news(h, 1, "p1", comingBack(fb))
		open(h)
		news(h, 1, "p1", comingBack(fb))
		want(h, how+", not back yet")
		news(h, 1, "p1", fb)
		want(h, how+", back", "pb")
	}

	// One that's still to come is seen once it's there.
	h = listWindow(t, "b1")
	news(h, 3, "p3")
	ask := askedFixed(t, h, "forum")
	f := fixedTabOf("f", "forum", "pb")
	news(h, 3, "p3", f)
	want(h, "listed, not shown")
	answerFixed(h, ask, "f")
	want(h, "shown", "pb")
}

// Notes whose editor stops are asked for again, and what A goes on typing is
// for them. That's once in 10 seconds: then the float closes and says why.
func TestNotesEditorEndingIsAskedForOnce(t *testing.T) {
	h := listWindow(t, "a1")
	now := clocked(h)
	openFixed(t, h, "notes", "n1")
	end := func(id string) protocol.Message {
		t.Helper()
		typeText(h, "mi")
		h.srv.take()
		bring(h)
		wantScope(t, h, id+" ended", ProjectFloat, "notes")
		ask := h.srv.last(t, protocol.TypeNotes)
		if !ask.Stay || ask.Project != "pa" {
			t.Fatalf("%s ended: asked for %+v", id, ask)
		}
		return ask
	}
	ask := end("n1")
	typeText(h, "lk")
	bring(h)
	if sent := h.srv.take(); len(keysTo(sent)) != 0 || slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeNotes }) {
		t.Fatalf("while they come it sent %+v", sent)
	}
	bring(h, notesTabOf("n2", "pa"))
	answerFixed(h, ask, "n2")
	if got := typedTo(h.srv.take(), "n2"); got != "lk" {
		t.Fatalf("the notes got %q", got)
	}

	*now = now.Add(11 * time.Second)
	ask = end("n2")
	bring(h, notesTabOf("n3", "pa"))
	answerFixed(h, ask, "n3")
	*now = now.Add(9 * time.Second)
	typeText(h, "x")
	h.srv.take()
	bring(h)
	wantNone(t, h, "n3 ended in 9 seconds")
	h.srv.none(t, protocol.TypeNotes)
	if !strings.HasPrefix(h.m.notice, "The notes closed, as their editor stopped.") {
		t.Errorf("notice %q", h.m.notice)
	}
	wantKeyTo(t, h, "n3 ended as A typed", "")

	// Their project being archived ends them for good.
	h = listWindow(t, "a1")
	openFixed(t, h, "notes", "n1")
	archived := slices.Clone(listProjects)
	archived[0].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: archived, Project: "pa"})
	wantNone(t, h, "archived")
	h.srv.none(t, protocol.TypeNotes)

	// The forum's program is started again too, but not given what A was
	// typing at the old one: it starts with no text box.
	h = listWindow(t, "b1")
	openFixed(t, h, "forum", "f1")
	typeText(h, "hel")
	h.srv.take()
	bring(h)
	ask = h.srv.last(t, protocol.TypeForum)
	typeText(h, "lo")
	bring(h, fixedTabOf("f2", "forum", "pb"))
	answerFixed(h, ask, "f2")
	if to := keysTo(h.srv.take()); len(to) != 0 || !strings.HasPrefix(h.m.notice, "Forum ended") {
		t.Errorf("keys went to %q, notice %q", to, h.m.notice)
	}
}

// With the project's float open a project's key changes its tab, or closes
// the float when it's showing. With the global one or none it goes there in
// the main area.
func TestProjectKeysChangeTab(t *testing.T) {
	all := []protocol.TabInfo{notesTabOf("na", "pa"), fixedTabOf("ba", "board", "pa")}
	tabs := map[string]string{"notes": "na", "forum": "fa", "board": "ba"}
	for name, tab := range tabs {
		h := listWindow(t, "a1")
		bring(h, all...)
		h.press(`ctrl+\`)
		h.press(fixedKeys[name]...)
		wantTab(t, h, name+"'s key", name, tab)
		wantOn(t, h, "pa", "a1", name+"'s key")
		h.press(fixedKeys[name]...)
		wantNone(t, h, name+"'s key again")
		wantOn(t, h, "pa", "a1", name+"'s key again")
		h.srv.none(t, name)

		for from, open := range map[string][]string{"the global float": {"ctrl+|"}, "no float": nil} {
			h = listWindow(t, "a1")
			bring(h, all...)
			h.press(open...)
			h.press(fixedKeys[name]...)
			wantNone(t, h, name+"'s key over "+from)
			wantOn(t, h, "pa", tab, name+"'s key over "+from)
		}
	}

	// Left up as an agent moved the window, it's still its own project's.
	h := listWindow(t, "a1")
	bring(h, append(all, notesTabOf("nb", "pb"))...)
	h.press(`ctrl+\`, "x")
	moveTo(h, "pb", append(all, notesTabOf("nb", "pb"))...)
	land(h, "b1")
	h.press("ctrl+shift+e")
	wantTab(t, h, "in Beta", "notes", "na")

	// In the order of the column, with the shells after them.
	h = listWindow(t, "a1")
	bring(h, append(all, ownShell("s1", "pa", "zsh", 20))...)
	h.press(`ctrl+\`)
	if got, want := columnKeys(h), []string{"harness", "notes", "forum", "board", "s1"}; !slices.Equal(got, want) {
		t.Errorf("the column has %q, want %q", got, want)
	}
	for _, want := range []string{"1 ✳ Project harness    ^⇧s", "2 ✎ Notes              ^⇧e", "3 # Forum", "4 ☐ Board", "5 ⌗ zsh"} {
		if !strings.Contains(h.plain(), want) {
			t.Errorf("the column doesn't say %q:\n%s", want, h.plain())
		}
	}
}

// What nobody asked for waits while A types in the notes, for 5 seconds after
// the last key: they have no Claude that it could be from.
func TestNotesCountAsTyping(t *testing.T) {
	open := func(t *testing.T) (*harness, func(time.Duration)) {
		h := listWindow(t, "a1")
		step := h.clock()
		openFixed(t, h, "notes", "nt", ownShell("sa", "pa", "zsh", 20))
		typeText(h, "mi")
		return h, step
	}
	types := func(t *testing.T, h *harness, after string) {
		t.Helper()
		h.srv.take()
		h.press("enter")
		typeText(h, "lk")
		if to := keysTo(h.srv.take()); !slices.Equal(to, []string{"nt", "nt", "nt"}) {
			t.Fatalf("after %s the keys went to %q", after, to)
		}
	}
	for name, c := range map[string]struct {
		come func(h *harness)
		is   func(h *harness) bool
	}{
		"a file Claude offers": {
			func(h *harness) {
				h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "a1", ID: "o1", Path: "/tmp/x.md"})
			},
			func(h *harness) bool { return h.m.mode == modeOffer }},
		"a plugin's pop-up": {
			func(h *harness) {
				h.server(protocol.Message{Type: protocol.TypePopup, Tab: "a1", ID: "p1", Open: true, Name: "Ask", Text: "Go on?", Choices: []protocol.Choice{{Key: "y", Label: "yes"}}})
			},
			func(h *harness) bool { return h.m.mode == modePluginPopup }},
		"a plugin's input": {
			func(h *harness) {
				h.server(protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Name"})
			},
			func(h *harness) bool { return h.m.mode == modePluginInput }},
		"an agent's goto to a shell": {
			func(h *harness) { goesToShell(h, "sa", "pa") },
			func(h *harness) bool { _, tab, _ := h.m.ScopeOpen(); return tab == "sa" }},
	} {
		t.Run(name, func(t *testing.T) {
			h, step := open(t)
			c.come(h)
			types(t, h, name)
			if c.is(h) {
				t.Fatal("it came as A typed")
			}
			step(typingFor)
			h.m.typingTicking = false
			h.update(typingOverMsg{})
			if name == "an agent's goto to a shell" {
				// What's in the notes is never sent, so it waits for them to close.
				if c.is(h) {
					t.Fatal("it took the place of the notes A typed in")
				}
				h.m.CloseFloat()
				h.update(nil)
			}
			if !c.is(h) {
				t.Fatalf("it didn't come once A had stopped: mode %v, %v open", h.m.mode, h.m.OpenFloatNow())
			}
		})
	}

	// Something wakes the window for it.
	h, _ := open(t)
	h.m.typingTicking = false
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "a1", ID: "o1", Path: "/tmp/x.md"})
	if !h.m.typingTicking {
		t.Error("nothing wakes the window for an offer that waits")
	}

	// An agent moving the window leaves them up.
	h, _ = open(t)
	moveTo(h, "pb", notesTabOf("nt", "pa"))
	land(h, "b1")
	types(t, h, "a move to Beta")
	wantTab(t, h, "a move to Beta", "notes", "nt")
}

// A program in the float asks for a plugin's space, as the forum does for a
// post about a decision: it opens as it does from the main area.
func TestForumInTheFloatOpensASpace(t *testing.T) {
	ask := protocol.Message{Type: protocol.TypeOpenSpace, Tab: "fa", Space: "decisions.overlay"}
	h := spaceWindow(t, "a1")
	h.press(`ctrl+\`, "ctrl+b", "f", "enter")
	h.server(ask)
	if f := h.m.openSpaceFloat(); f == nil || f.owner != "fa" {
		t.Fatalf("%v is open, want the forum's space", h.m.OpenFloatNow())
	}

	// A typing on is let finish.
	h = spaceWindow(t, "a1")
	step := h.clock()
	h.press(`ctrl+\`, "ctrl+b", "f", "enter", "x")
	h.server(ask)
	wantScope(t, h, "as A types", ProjectFloat, "forum")
	step(typingFor)
	h.update(typingOverMsg{})
	if f := h.m.openSpaceFloat(); f == nil || f.owner != "fa" {
		t.Fatalf("%v is open once A has stopped, want the forum's space", h.m.OpenFloatNow())
	}
}

// Notes refused in the middle of a sentence close the float. The rest of it
// never goes to the session under it, and the bar says to pause.
func TestNotesRefusedMidSentence(t *testing.T) {
	h := listWindow(t, "a1")
	step := h.clock()
	ask := askedFixed(t, h, "notes")
	typeText(h, "milk")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "The notes are stuck"})
	wantNone(t, h, "refused")
	typeText(h, " and eggs")
	h.update(tea.PasteMsg{Content: "ham"})
	if to := keysTo(h.srv.take()); len(to) != 0 {
		t.Errorf("the rest went to %q", to)
	}
	if want := "The notes are stuck. What you typed is kept for when they next open. " + typeAgain; h.m.notice != want {
		t.Errorf("notice %q, want %q", h.m.notice, want)
	}
	step(typingPause + time.Millisecond)
	wantKeyTo(t, h, "after a pause", "a1")
	h.srv.take()
	bring(h, notesTabOf("nt", "pa"))
	if got := typedTo(h.srv.take(), "nt"); got != "milk" {
		t.Errorf("the notes got %q", got)
	}
}
