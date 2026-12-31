package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/theme"
)

// scaledTabs is n sessions over ten projects, an eighth working and a third
// waiting.
func scaledTabs(now time.Time, n int) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for i := range n {
		t := protocol.TabInfo{
			ID: "t" + strconv.Itoa(i), Name: fmt.Sprintf("Session %d with a name", i), Kind: "claude", Order: i, Running: true,
			ProjectID: "p" + strconv.Itoa(i%10), Key: fmt.Sprintf("%dA1", i), Title: "A title", Emoji: "🦢", State: "done",
		}
		if i%8 == 0 {
			t.State, t.Since = "working", now.Unix()-int64(i)
		}
		if i%3 == 0 {
			t.LookAt = now.Unix() - int64(i*60)
			t.Attention = []protocol.Attention{{Source: "agent", Text: "Which one?", Mark: "◆"}}
		}
		tabs = append(tabs, t)
	}
	return tabs
}

// keepingWindow is a window with n tabs that keeps what it has drawn, as the
// real program's does.
func keepingWindow(tb testing.TB, n int) *Model {
	tb.Helper()
	m := busyWindow(tb, 500)
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: scaledTabs(m.now(), n), Projects: m.projects, Project: "p3"}})
	m.kept.on = true
	m.set.Motion = "on"
	m.toast = nil // one shows with more tabs waiting, and costs what it costs
	m.Update(serverMsg{gen: m.gen, msg: rowOf(m.focused, 0, "first")})
	m.View()
	return m
}

func line(m *Model, i int) serverMsg {
	return serverMsg{gen: m.gen, msg: rowOf(m.focused, 0, "line "+strconv.Itoa(1000+i%1000))}
}

// Twenty or thirty times a second, while a session prints or something works,
// a drawing changes nothing in the columns.
func TestQuietMessagesDontWorkTheColumnsOut(t *testing.T) {
	m := keepingWindow(t, 100)
	n := countWork(m)
	for i := range 5 {
		m.Update(line(m, i))
		m.View()
		m.Update(spinTickMsg{})
		m.View()
		move := tea.MouseMotionMsg{X: 5, Y: 5 + i}
		if Filter(m, move) != nil {
			m.Update(move)
		}
		m.View()
	}
	for _, what := range []string{askListRows, askColumn1Rows, askEverythingRows, askColumnStack, askWaitingOrder, askWaitingSessions, askNotesUnread, askColumns} {
		if n[what] != 0 {
			t.Errorf("worked %s out %d times", what, n[what])
		}
	}
	if !strings.ContainsAny(m.View().Content, strings.Join(spinFrames, "")) {
		t.Error("no working mark turns, so this shows nothing about the spinner")
	}
}

// When something in the columns has changed, each part is worked out once,
// however many tabs there are.
func TestADrawingBuildsEachBlocksRowsOnce(t *testing.T) {
	for _, tabs := range []int{10, 100} {
		m := keepingWindow(t, tabs)
		n := countWork(m)
		m.Update(workingTickMsg{})
		m.View()
		// The columns are two; column 2's rows are built again a cell
		// narrower when they don't all fit, and Everything's as it finds how
		// many waiting sessions there is room for.
		for what, most := range map[string]int{askListRows: 2, askColumn1Rows: 1, askColumnStack: 2, askEverythingRows: maxWaiting, askColumns: 1} {
			if n[what] == 0 || n[what] > most {
				t.Errorf("%d tabs: worked %s out %d times, want 1 to %d", tabs, what, n[what], most)
			}
		}
	}
}

func TestADrawingCostsTheSameWithMoreTabs(t *testing.T) {
	count := func(tabs int, msg func(m *Model, i int) tea.Msg) float64 {
		m := keepingWindow(t, tabs)
		i := 0
		return testing.AllocsPerRun(50, func() {
			i++
			m.Update(msg(m, i))
			m.View()
		})
	}
	for _, c := range []struct {
		what         string
		msg          func(m *Model, i int) tea.Msg
		most, margin float64
	}{
		{"a session printing", func(m *Model, i int) tea.Msg { return line(m, i) }, 700, 10},
		{"the working mark turning", func(*Model, int) tea.Msg { return spinTickMsg{} }, 900, 10},
		{"the columns changing", func(*Model, int) tea.Msg { return workingTickMsg{} }, 4500, 700},
	} {
		few, many := count(10, c.msg), count(100, c.msg)
		t.Logf("%s: %.0f allocations with 10 tabs, %.0f with 100", c.what, few, many)
		if many > few+c.margin || many > c.most {
			t.Errorf("%s: %.0f allocations with 10 tabs and %.0f with 100, want at most %.0f more and %.0f in all", c.what, few, many, c.margin, c.most)
		}
	}
}

// The open session counts as visited now. A notification of its stamped a
// moment later, which came before it was opened, goes from unread to read part
// way through a second.
func TestAnEarlyNotificationIsReadInItsTime(t *testing.T) {
	m := keepingWindow(t, 10)
	now := m.now().Truncate(time.Second) // so all of it is in one second
	m.now = func() time.Time { return now }
	other := "t4"
	if m.focused == other {
		t.Fatal("the notification's session is open already")
	}
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: now.UnixMilli() + 300, Tab: other, Name: "Session", Kind: protocol.NotifyDone, Text: "done"},
	}}})
	m.SelectTab(other)
	m.Update(workingTickMsg{})
	m.View()
	was := m.countNotesUnread()
	now = now.Add(600 * time.Millisecond)
	if is := m.countNotesUnread(); is != was-1 {
		t.Fatalf("%d unread before its time and %d after, want one fewer", was, is)
	}
	m.Update(spinTickMsg{})
	got := m.View().Content
	m.kept.look = nil
	if want := m.View().Content; got != want {
		t.Fatal("the drawing kept a count from before the notification's time")
	}
}

// A project being made is found on the next message of any kind, rows of a
// screen too, which unfolds the heading it's under.
func TestRowsThatFindAMadeProjectUnfoldItsHeading(t *testing.T) {
	m := keepingWindow(t, 10)
	now := m.now().Truncate(time.Second)
	m.now = func() time.Time { return now }
	heading := repoRow("")
	m.col1Folded = map[string]bool{heading: true}
	m.kept.look = nil // as that was by hand
	m.Update(line(m, 0))
	m.View()
	i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == m.project })
	m.projects[i].Main = m.focused
	m.shell.projects.made = &pendingMade{id: "made-1", name: m.projects[i].Name, tab: m.focused, at: now, from: BlockProjects}
	m.kept.look = nil
	m.View()
	when := m.kept.when

	m.Update(line(m, 1))
	if m.shell.projects.made != nil || m.col1Folded[heading] {
		t.Fatal("the project wasn't found, or its heading is still folded")
	}
	if m.lookedAt() != when {
		t.Fatal("something else has changed too, so this shows nothing about the heading")
	}
	got := m.View().Content
	m.kept.look = nil
	if want := m.View().Content; got != want {
		t.Fatal("the drawing kept the heading folded")
	}
}

// Two windows get the same messages, one keeping what it has drawn and one
// drawing everything afresh. What's on screen is always the same.
func TestKeptDrawingsAreAsFreshOnes(t *testing.T) {
	runs, steps := 8, 1000
	if testing.Short() {
		runs = 2
	}
	seen, ran := map[string]int{}, 0
	for run := range runs {
		t.Run(strconv.Itoa(run), func(t *testing.T) {
			ran++
			keptAsFresh(t, int64(run), steps, seen)
		})
	}
	t.Log("drawings from kept columns with each, and what the keys did:", seen)
	for _, what := range []string{"a key in a column", "a move between panes", "a split", "a side view", "the light theme", "a repo's own project", "arranging", "a pane filling the panel", "a pane scrolled back", "the pointer on unsplit"} {
		if !testing.Short() && ran == runs && seen[what] < 50 {
			t.Errorf("%s came up %d times: too few to show anything", what, seen[what])
		}
	}
}

// keptAsFresh counts in seen the drawings from kept columns with each thing on
// screen, and the keys that went where the columns or the panes change.
func keptAsFresh(t *testing.T, seed int64, steps int, seen map[string]int) {
	putBack(t)
	r := rand.New(rand.NewSource(seed))
	look := rand.New(rand.NewSource(seed)) // its own, so a setting more doesn't change what else comes up
	kept, fresh := keepingWindow(t, 30), keepingWindow(t, 30)
	fresh.kept = keptLook{none: true}
	now := kept.now()
	clock := func() time.Time { return now }
	kept.now, fresh.now = clock, clock
	tabs := scaledTabs(now, 30)
	projects := slices.Clone(kept.projects)
	for i := range tabs {
		if run := i % 10; run < 6 {
			tabs[i].Repo, tabs[i].Colour = "/r/"+strconv.Itoa(run/2), "#7dcfff"
		}
		if i >= 15 {
			tabs[i].ProjectID = "p3" // the one that's open, so its list scrolls
		}
		if i >= 10 && i < 15 {
			tabs[i].Key, projects[i-10].Main = "main", tabs[i].ID
		}
	}
	for i := range projects {
		if i < 6 {
			projects[i].Repo = "/r/" + strconv.Itoa(i/2)
		}
	}
	projects[0].Home = "/r/0" // its heading is project 0's row
	for i := range 3 {
		tabs = append(tabs, protocol.TabInfo{ID: "f" + strconv.Itoa(i), Name: "shell", Kind: "shell", ProjectID: "p" + strconv.Itoa(i), FloatShell: true, State: "done"})
	}
	// The settings are in a file, as the user's are, and taken when the server says
	// they changed.
	file := filepath.Join(t.TempDir(), "settings.json")
	themed := []string{"dark", "light"}
	save := func(colours string) tea.Msg {
		frames, layout := "focused", "full"
		if seed%3 == 1 {
			frames = "all"
		}
		if seed%4 == 2 {
			layout = "compact"
		}
		text := fmt.Sprintf(`{"theme": %q, "topBar": %v, "frames": %q, "layout": %q, "motion": "on",
			"clock": %q, "column1Width": %d, "column2Width": %d}`, colours, seed%2 == 0, frames, layout,
			[]string{"24h", "12h"}[look.Intn(2)], 27+look.Intn(10), 28+look.Intn(16))
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return serverMsg{gen: kept.gen, msg: protocol.Message{Type: protocol.TypeSettingsChanged}}
	}
	kept.settingsFile, fresh.settingsFile = file, file
	first := save(themed[seed%2])
	kept.Update(first)
	fresh.Update(first)
	if kept.notice != "" {
		t.Fatalf("the settings weren't taken: %s", kept.notice)
	}
	reused, did := 0, []string{}
	late := map[*Model]*sideFormat{}
	var soon []tea.Msg // what comes before anything random

	direct := []string{"ctrl+shift+h", "ctrl+shift+j", "ctrl+shift+k", "ctrl+shift+l", "ctrl+shift+g", "ctrl+tab", "ctrl+shift+tab", "j", "k", "h", "l", "z", "a", "enter", "esc", "esc", "down", "up", "tab", "x", "n", "r", "/", "space"}
	server := func(m protocol.Message) tea.Msg { return serverMsg{gen: kept.gen, msg: m} }
	list := func() tea.Msg {
		return server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.Clone(tabs), Projects: slices.Clone(projects), Project: kept.project})
	}
	// Every tab has lines to scroll back to.
	row := func(tab string, y int, text string) protocol.Message {
		m := rowOf(tab, y, text)
		m.History = 200
		return m
	}
	pick := func() string { return "t" + strconv.Itoa(r.Intn(30)) }
	rev := int64(0)
	next := func() tea.Msg {
		if kept.link != linkUp {
			return reconnectedMsg{srv: newFake()}
		}
		if len(soon) > 0 {
			switch r.Intn(5) { // a session prints and marks turn all the while
			case 0, 1:
				return server(row(kept.focused, r.Intn(3), randomRow(r)))
			case 2:
				return spinTickMsg{}
			}
			msg := soon[0]
			soon = soon[1:]
			return msg
		}
		n := r.Intn(55)
		if _, split := kept.shownSplit(); split && r.Intn(2) == 0 {
			n = []int{49, 49, 49, 49, 51, 51, 52}[r.Intn(7)] // from pane to pane, arranging them, or scrolling them back
		}
		switch {
		case n < 12:
			return server(row(kept.focused, r.Intn(3), randomRow(r)))
		case n < 15:
			return server(row(pick(), r.Intn(3), randomRow(r)))
		case n < 19:
			return spinTickMsg{}
		case n < 26:
			if panes := kept.panes(); len(panes) > 0 && look.Intn(4) > 0 {
				// Along the right end of a pane's title, where its button is, and off it.
				p := panes[look.Intn(len(panes))]
				for range 3 {
					soon = append(soon, tea.MouseMotionMsg{X: p.X + p.W - 2 - look.Intn(5), Y: p.Y})
				}
				soon = append(soon, tea.MouseMotionMsg{X: p.X + p.W/2, Y: p.Y + p.H/2})
				return tea.MouseMotionMsg{X: p.X + p.W - 2 - look.Intn(8), Y: p.Y}
			}
			return tea.MouseMotionMsg{X: r.Intn(kept.w), Y: r.Intn(kept.h)}
		case n < 28:
			i := r.Intn(len(tabs))
			tabs[i].State = []string{"working", "done", "needs_you", ""}[r.Intn(4)]
			tabs[i].Since, tabs[i].Name = now.Unix(), "Renamed "+strconv.Itoa(r.Intn(99))
			tabs[i].Look, tabs[i].Attention = "", nil
			return list()
		case n < 29:
			// A project's own settings or its name, changed in any window.
			i := r.Intn(len(projects))
			switch r.Intn(3) {
			case 0:
				var all []protocol.ProjectSettings
				for _, p := range projects {
					colour := []string{"", "#e8955a", "#73daca"}[r.Intn(3)]
					about := []string{"", "What it's for " + strconv.Itoa(r.Intn(99))}[r.Intn(2)]
					all = append(all, protocol.ProjectSettings{ID: p.ID, Name: p.Name, Settings: []settings.Value{own("colour", colour), own("about", about)}})
				}
				return server(protocol.Message{Type: protocol.TypeProjectSettings, ProjectSettings: all})
			case 1:
				projects[i].Name = "Project " + strconv.Itoa(r.Intn(99))
			default:
				projects[i].ForumNew = r.Intn(9)
			}
			return list()
		case n < 30:
			return workingTickMsg{}
		case n < 31:
			on := pick()
			m := row(on, 0, "here now")
			m.Focused = on
			return server(m)
		case n < 32:
			return server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{{At: now.UnixMilli() + int64(r.Intn(1500)), Tab: pick(), Name: "Session", Kind: protocol.NotifyDone, Text: "done"}}})
		case n < 33:
			return tea.WindowSizeMsg{Width: 60 + r.Intn(180), Height: 20 + r.Intn(50)}
		case n < 34:
			return tea.MouseWheelMsg{X: r.Intn(kept.w), Y: r.Intn(kept.h), Button: []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown}[r.Intn(2)]}
		case n < 35:
			x := r.Intn(kept.w)
			if r.Intn(2) == 0 {
				x = r.Intn(min(kept.w, 70)) // on a column, when they're there
			}
			c := tea.MouseClickMsg{X: x, Y: r.Intn(kept.h), Button: tea.MouseLeft}
			soon = append(soon, tea.MouseReleaseMsg(c))
			return c
		case n < 36:
			return tea.MouseReleaseMsg{X: r.Intn(kept.w), Y: r.Intn(kept.h), Button: tea.MouseLeft}
		case n < 37:
			return key("ctrl+b")
		case n < 39:
			return drag(r.Intn(kept.w), r.Intn(kept.h))
		case n < 40:
			return []tea.Msg{tea.BlurMsg{}, tabLateMsg{}, typingOverMsg{}, movedMsg{}, motionTickMsg{}}[r.Intn(5)]
		case n < 41 && kept.toast != nil:
			return []tea.Msg{toastGoneMsg{kept.toast.seq}, toastFadeMsg{kept.toast.seq}}[r.Intn(2)]
		case n < 42 && r.Intn(8) == 0:
			return serverGoneMsg{gen: kept.gen}
		case n < 43:
			// A split with another tab, or one taken out of it.
			soon = append(soon, key("esc"), key("esc"), key("ctrl+b"), key("s"))
			if r.Intn(4) == 0 {
				soon = append(soon, tea.PasteMsg{Content: "take out"})
			}
			for range r.Intn(4) {
				soon = append(soon, key("down"))
			}
			soon = append(soon, key("enter"), key([]string{"h", "j", "k", "l", "enter"}[r.Intn(5)]), key("esc"))
			return key("esc")
		case n < 44:
			return save(themed[r.Intn(len(themed))])
		case n < 46:
			// The open tab's side view, new or changed, or gone.
			i := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == kept.focused })
			if i < 0 {
				break
			}
			if tabs[i].Side != nil && r.Intn(3) == 0 {
				tabs[i].Side = nil
				return list()
			}
			rev++
			tabs[i].Side = &protocol.SideInfo{Title: "Plan", Rev: rev}
			soon = append(soon, server(protocol.Message{Type: protocol.TypeSide, Tab: tabs[i].ID, Side: &side.View{
				Title: "Plan", Text: "# Plan\n\n" + strings.Repeat("a line of it\n\n", r.Intn(60)), Format: side.Markdown, Rev: rev, At: now}}))
			return list()
		case n < 49:
			// Into a column, and some keys there: moving, folding, scrolling, searching.
			to := []string{"ctrl+shift+h", "ctrl+shift+g"}[r.Intn(2)]
			soon = append(soon, key("esc"), key(to), key([]string{to, "ctrl+shift+k", "j"}[r.Intn(3)]))
			for range 3 + r.Intn(6) {
				x, y := r.Intn(min(kept.w, 70)), r.Intn(kept.h)
				switch r.Intn(4) {
				case 0:
					if r.Intn(2) == 0 {
						x = 1 + r.Intn(4) // where a heading's arrow is
					}
					c := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
					soon = append(soon, c, tea.MouseReleaseMsg(c))
					continue
				case 1:
					soon = append(soon, tea.MouseWheelMsg{X: x, Y: y, Button: []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown, tea.MouseWheelDown}[r.Intn(3)]})
					continue
				}
				soon = append(soon, key([]string{"j", "k", "j", "k", "g", "G", "space", "h", "l", "ctrl+d", "ctrl+u", "/", "a", "y"}[r.Intn(14)]))
			}
			return key("esc")
		case n < 50:
			// From pane to pane, or from the session to what's beside it.
			for range 1 + r.Intn(4) {
				soon = append(soon, key("ctrl+shift+"+[]string{"h", "j", "k", "l"}[r.Intn(4)]))
			}
			return key("esc")
		case n < 51:
			// A repo's main agent's project comes, goes or is archived.
			p := &projects[2*r.Intn(3)]
			switch {
			case p.Home == "":
				p.Home = p.Repo
			case r.Intn(2) == 0:
				p.Home = ""
			default:
				p.Archived = !p.Archived
			}
			return list()
		case n < 52:
			// Arranging a split, and not always done with it.
			soon = append(soon, key("esc"), key("ctrl+b"), key("Z"))
			for range 2 + r.Intn(8) {
				soon = append(soon, key([]string{"h", "j", "k", "l", "H", "J", "K", "L", "z", "z", "x", "ctrl+shift+h", "ctrl+shift+l", "ctrl+shift+j"}[r.Intn(14)]))
			}
			if r.Intn(3) > 0 {
				soon = append(soon, key("esc"))
			}
			return key("esc")
		case n < 53:
			// The panes scrolled back, each some way, as their programs print.
			soon = append(soon, key("esc"))
			for range 6 {
				panes := kept.panes()
				if len(panes) == 0 {
					break
				}
				p := panes[r.Intn(len(panes))]
				soon = append(soon, tea.MouseWheelMsg{X: p.X + p.W/2, Y: p.Y + p.H/2, Button: []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelUp, tea.MouseWheelDown}[r.Intn(3)]},
					server(row(p.Tab, r.Intn(3), randomRow(r))))
			}
			return key("esc")
		}
		return key(direct[r.Intn(len(direct))])
	}
	for step := range steps {
		now = now.Add(time.Duration(r.Intn(180)) * time.Millisecond)
		if r.Intn(60) == 0 {
			now = now.Add(time.Duration(r.Intn(100)) * time.Second)
		}
		msg := next()
		if _, ok := msg.(tea.KeyPressMsg); ok && kept.mode == modeTab && kept.shell.float == nil {
			switch kept.shell.focus {
			case BlockEverything, BlockProjects, BlockList, BlockSession:
				seen["a key in a column"]++
			}
		}
		was := kept.focused
		_, split := kept.shownSplit()
		did = append(did, fmt.Sprintf("%T %.120v", msg, msg))
		for _, m := range []*Model{kept, fresh} {
			if through := Filter(m, msg); through != nil {
				m.Update(through)
			}
			if by := m.sideFormat; by != nil && by != late[m] {
				late[m] = by
				m.Update(sideTimeUp{by}) // nothing formats its text here: it shows as it is
			}
		}
		if now, still := kept.shownSplit(); split && still && kept.focused != was && now.Has(was) {
			seen["a move between panes"]++
		}
		if r.Intn(3) == 0 {
			continue // several messages to a drawing, as Paced has it
		}
		look := kept.kept.look
		fresh.canvas, fresh.under = nil, nil
		a, b := kept.View(), fresh.View()
		if look != nil && look == kept.kept.look && look.columns != nil {
			reused++
			_, split := kept.shownSplit()
			for what, on := range map[string]bool{
				"a split": split, "a side view": kept.mainSplit().Side.W > 0, "the light theme": theme.IsLight(kept.theme),
				"a repo's own project": slices.ContainsFunc(kept.projects, func(p protocol.ProjectInfo) bool { return isHome(p) && !p.Archived }),
				"arranging":            kept.mode == modeArrange, "a pane filling the panel": kept.hiddenPanes() != "", "a pane scrolled back": len(kept.parked) > 0,
				"the pointer on unsplit": kept.hover.on && kept.unsplitPointed(kept.hover.x, kept.hover.y) != "",
			} {
				if on {
					seen[what]++
				}
			}
		}
		if a.Content != b.Content {
			x, y := strings.Split(a.Content, "\n"), strings.Split(b.Content, "\n")
			for i := range x {
				if i < len(y) && x[i] != y[i] {
					t.Fatalf("step %d, row %d\n kept %q\nfresh %q\nafter %s", step, i, x[i], y[i], strings.Join(did[max(0, len(did)-6):], "\n      "))
				}
			}
			t.Fatalf("step %d: %d rows kept, %d fresh", step, len(x), len(y))
		}
		if (a.Cursor == nil) != (b.Cursor == nil) || a.Cursor != nil && a.Cursor.Position != b.Cursor.Position {
			t.Fatalf("step %d: the cursor is at %v kept, %v fresh", step, a.Cursor, b.Cursor)
		}
	}
	if reused < steps/8 {
		t.Fatalf("%d of %d drawings used kept columns: too few to show anything", reused, steps)
	}
}

// A theme that changes from outside the window is in what it keeps drawn: the
// computer turning light, a theme's own file, another window's pick, and the
// answer to a toggle.
func TestAThemeFromOutsideIsntKeptOld(t *testing.T) {
	m := keepingWindow(t, 10)
	now := m.now()
	m.now = func() time.Time { return now }
	dir := t.TempDir()
	m.settingsFile = filepath.Join(dir, "settings.json")
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changed := protocol.Message{Type: protocol.TypeSettingsChanged}
	light := protocol.Message{Type: protocol.TypeSettingsChanged, Light: true}
	pair := `{"motion": "on", "theme": {"light": "solarized-light", "dark": "mine"}}`
	for _, c := range []struct {
		what, file, text string
		msg              protocol.Message
	}{
		{"another window's pair", "settings.json", pair, changed},
		{"the computer turning light", "settings.json", pair, light},
		{"and dark", "settings.json", pair, changed},
		{"a theme's own file", "themes/mine.json", `{"extends": "dracula"}`, changed},
		{"a toggle's answer", "settings.json", pair, protocol.Message{Type: protocol.TypeThemeSide, Light: true}},
	} {
		if c.what == "another window's pair" {
			write("themes/mine.json", `{"extends": "nord"}`)
		}
		write(c.file, c.text)
		m.Update(spinTickMsg{})
		was := m.View().Content
		m.Update(serverMsg{gen: m.gen, msg: c.msg})
		got := m.View().Content
		m.kept.look = nil
		if want := m.View().Content; got != want || got == was {
			t.Errorf("%s: fresh %v, changed %v", c.what, got == want, got != was)
		}
	}
}
