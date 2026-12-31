package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// filterSet is three goes at a recipe filter: one that has finished with a
// picture, one still at work, and one whose session is closed.
func filterSet() protocol.GoSet {
	return protocol.GoSet{ID: "s1", Name: "Recipe filter", Job: "Let people filter the recipe list by time and type.\nSee docs/filter.md", Project: "p", Made: col1Now.Unix() - 900, Goes: []protocol.Go{
		{Tab: "float", Way: "A float over the list", Branch: "recipe-filter-go-1", Dir: "/w/1", Looked: true, Known: true, Files: 4, Add: 84, Del: 3, Commits: 2, Run: "go run ./cmd/recipes --demo",
			Picture: []string{"╭ Filter ────────╮", "│ ● quick        │", "│ ○ veg          │", "╰────────────────╯", "  Tomato pasta 20m"},
			Reply:   "The filter is a float on f.\n\nGood: nothing moves. Bad: it covers the first few recipes while it's open."},
		{Tab: "row", Way: "A row on top", Branch: "recipe-filter-go-2", Dir: "/w/2", Looked: true, Known: true, New: 1},
		{Tab: "page", Way: "A page of its own", Branch: "recipe-filter-go-3", Dir: "/w/3", Looked: true, Known: true, Files: 9, Add: 212, Del: 40, Commits: 1, Reply: "A page with every filter there is."},
	}}
}

func goTabs() []protocol.TabInfo {
	tabs := finishTabs()
	at := col1Now.Unix()
	for i, t := range []protocol.TabInfo{{ID: "float", Name: "Recipe filter 1 · A float over the list", State: "done", Stage: "passed", StageWhy: "the 41 tests it ran passed on what's committed"},
		{ID: "row", Name: "Recipe filter 2 · A row on top", State: "working", Tests: "2 failed"}} {
		t.Kind, t.Running, t.ProjectID, t.Order, t.Since = "claude", true, "p", 10+i, at-120
		tabs = append(tabs, t)
	}
	return tabs
}

// goesWindow is a window with the page open on filterSet.
func goesWindow(t *testing.T) *harness {
	t.Helper()
	h := col1Window(t, overviewProjects, goTabs(), "o")
	h.server(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Sets: []protocol.GoSet{filterSet()}}})
	h.m.do(keys.CompareGoes)
	if h.m.goesUp() == nil {
		t.Fatalf("the page isn't up:\n%s", h.plain())
	}
	h.m.snaps.lines = map[string][]string{"row": {"● Edit(list.go)", "", "✻ Working… (2m 4s)"}}
	return h
}

// goesSent is what the window has asked of the server about goes.
func goesSent(h *harness, do string) (out []protocol.Message) {
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeGoes && m.Goes.Do == do {
			out = append(out, m)
		}
	}
	return out
}

func TestGoesPage(t *testing.T) {
	h := goesWindow(t)
	golden(t, h, "goes-200x50")
	if sent := goesSent(h, protocol.GoesLook); len(sent) != 1 || sent[0].Goes.Set != "s1" {
		t.Errorf("opening it asked %+v", sent)
	}
	h.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	golden(t, h, "goes-100x30")
}

func TestGoesPageOnlyWithASet(t *testing.T) {
	h := col1Window(t, overviewProjects, goTabs(), "o")
	label := func() string {
		h.press("ctrl+alt+p")
		typeText(h, "compare the ways")
		defer h.press("esc", "esc")
		for _, it := range h.m.paletteResults() {
			if it.action == keys.CompareGoes {
				return it.label
			}
		}
		return ""
	}
	if got := label(); got != "" {
		t.Errorf("with no set the palette has %q", got)
	}
	h.server(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Sets: []protocol.GoSet{filterSet()}}})
	if got := label(); got != "Compare the ways a job was tried · Recipe filter" {
		t.Errorf("with one it has %q", got)
	}
}

// Picking says so to the server and closes nothing by itself: the others only
// go on a y, and only those that were named.
func TestPickingAGo(t *testing.T) {
	h := goesWindow(t)
	h.srv.take()
	h.press("p")
	sent := goesSent(h, protocol.GoesPick)
	if len(sent) != 1 || sent[0].Goes.Set != "s1" || sent[0].Goes.N != 1 {
		t.Fatalf("picking sent %+v", sent)
	}
	out := h.plain()
	for _, want := range []string{"Close the other session?", "A row on top is still working", "Its branch and folder are kept", "opens it again"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	h.m.confirm.shown = h.m.confirm.shown.Add(-offerArm)
	h.press("n")
	if sent := goesSent(h, protocol.GoesClose); len(sent) != 0 {
		t.Fatalf("a no sent %+v", sent)
	}
	h.press("x")
	h.m.confirm.shown = h.m.confirm.shown.Add(-offerArm)
	h.press("y")
	if sent := goesSent(h, protocol.GoesClose); len(sent) != 1 || strings.Join(sent[0].Goes.Tabs, " ") != "row" {
		t.Fatalf("a yes sent %+v", sent)
	}
	// p again takes the mark off, and asks nothing.
	h.press("p")
	if sent := goesSent(h, protocol.GoesPick); len(sent) != 1 || sent[0].Goes.N != 0 || h.m.confirm != nil {
		t.Errorf("unpicking sent %+v", sent)
	}
}

// Two are "them" throughout.
func TestClosingSeveralGoes(t *testing.T) {
	h := goesWindow(t)
	set := filterSet()
	set.Goes[2].Tab = "o" // any that's open
	h.server(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Sets: []protocol.GoSet{set}}})
	h.press("p")
	if h.m.confirm == nil {
		t.Fatalf("it doesn't ask:\n%s", h.plain())
	}
	if got := h.m.confirm.body; !strings.Contains(got, `Their branches and folders are kept, and "Closed tabs" opens them again.`) {
		t.Errorf("says %q", got)
	}
}

func TestGoesPageKeysAndClicks(t *testing.T) {
	h := goesWindow(t)
	p := h.m.goesUp()
	h.press("right")
	if p.sel != 1 {
		t.Errorf("right went to %d", p.sel)
	}
	h.press("3")
	if p.sel != 2 {
		t.Errorf("3 went to %d", p.sel)
	}
	if slices.ContainsFunc(p.Hints(h.m), func(x Hint) bool { return x.Label == "open" }) {
		t.Error("the bar offers to open a closed one")
	}
	h.press("enter") // it's closed
	if h.m.goesUp() == nil || !strings.Contains(h.m.notice, "recipe-filter-go-3") {
		t.Errorf("opening a closed one says %q", h.m.notice)
	}
	h.plain()
	r := h.m.slotRect(p)
	for _, s := range p.spots {
		if s.do == "pick" && s.n == 1 {
			p.Mouse(h.m, BlockMouse{Kind: MousePress, Button: tea.MouseLeft, X: s.X + 1, Y: s.Y})
		}
		if s.X < 1 || s.X+s.W > r.W-1 || s.Y < 1 || s.Y+s.H > r.H-1 {
			t.Errorf("%+v is off the page", s)
		}
	}
	if h.m.goSets[0].Picked != 2 {
		t.Errorf("a click on Pick picked %d", h.m.goSets[0].Picked)
	}
	h.press("n")
	h.m.mode, h.m.confirm = modeTab, nil
	h.press("1", "enter")
	if h.m.goesUp() != nil || h.m.focused != "float" {
		t.Errorf("enter went to %s", h.m.focused)
	}
}

// goShellTab is a shell the user opened in go n's folder.
func goShellTab(n string) protocol.TabInfo {
	return protocol.TabInfo{ID: "shell" + n, Name: "Recipe filter " + n + " · shell", Kind: "shell", Running: true, ProjectID: "p", Order: 20, Cwd: "/w/" + n}
}

// From a finished go's card one key shows its session's live screen, and the
// back key comes back to the same card, scrolled where it was.
func TestFromACardToItsScreenAndBack(t *testing.T) {
	h := goesWindow(t)
	h.update(tea.WindowSizeMsg{Width: 100, Height: 20}) // too low to show all of it
	h.plain()
	h.press("down", "down")
	h.plain()
	was := *h.m.goesUp()
	if was.scroll == 0 {
		t.Fatal("it didn't scroll")
	}
	h.press("enter")
	if h.m.goesUp() != nil || h.m.focused != "float" || h.m.shell.focus != BlockTerminal {
		t.Fatalf("enter went to %s", h.m.focused)
	}
	if out := h.plain(); !strings.Contains(out, "back to comparing") {
		t.Errorf("the bottom bar doesn't say the way back:\n%s", out)
	}
	h.srv.take()
	h.press("ctrl+b", "G")
	h.plain()
	p := h.m.goesUp()
	if p == nil || p.set != was.set || p.sel != was.sel || p.scroll != was.scroll {
		t.Fatalf("back is on %+v, not %+v", p, was)
	}
	if sent := goesSent(h, protocol.GoesLook); len(sent) != 1 {
		t.Errorf("it looked %d times", len(sent))
	}
	// Closing it is where the user was, as from the palette.
	h.press("esc")
	if h.m.goesUp() != nil {
		t.Error("esc didn't close it")
	}
	if p, _ := h.m.backToGoes(); p != nil {
		t.Error("there's a way back to a page that was closed")
	}
}

// Going on from one go to the next, back is to the card of the one they're at.
// Anywhere else there's no such way back, and the other one works as it did.
func TestBackIsToTheGoTheyreAt(t *testing.T) {
	h := goesWindow(t)
	h.press("1", "enter")
	h.m.SelectTab("row")
	h.m.do(keys.Return)
	if p := h.m.goesUp(); p == nil || p.sel != 1 {
		t.Fatalf("back from the second is %+v", p)
	}
	h.press("1", "enter")
	h.m.SelectTab("o")
	if strings.Contains(h.plain(), "back to comparing") {
		t.Error("it's offered from a session that isn't a go")
	}
	h.m.reviewFrom = "float"
	h.m.do(keys.Return)
	if h.m.goesUp() != nil || h.m.focused != "float" {
		t.Fatalf("back from what needed them went to %s", h.m.focused)
	}
	h.m.do(keys.Return)
	if h.m.goesUp() == nil {
		t.Error("and from there there's no way back to the card")
	}
}

// s opens a shell in the go's folder with its command to be typed there, once,
// and goes to that shell the next time. Back from it is the go's card.
func TestAShellInAGosFolder(t *testing.T) {
	h := goesWindow(t)
	h.plain()
	h.srv.take()
	h.press("s")
	var asked []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			asked = append(asked, m)
		}
	}
	if len(asked) != 1 || asked[0].Kind != "shell" || asked[0].Cwd != "/w/1" || asked[0].Tab != "float" || asked[0].Text != "go run ./cmd/recipes --demo" || asked[0].Name != "Recipe filter 1 · shell" {
		t.Fatalf("it asked %+v", asked)
	}
	// What runs in it takes the tab's folder with it.
	shell := goShellTab("1")
	shell.Cwd = "/elsewhere"
	h.tabs(overviewProjects, append(goTabs(), shell), "shell1")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: asked[0].ID, Tab: "shell1"})
	h.m.SelectTab("shell1")
	h.press("ctrl+b", "G")
	if p := h.m.goesUp(); p == nil || p.sel != 0 {
		t.Fatalf("back from the shell is %+v", p)
	}
	h.srv.take()
	h.press("s")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			t.Errorf("a second s asked %+v", m)
		}
	}
	if h.m.focused != "shell1" || strings.Contains(h.m.notice, "open already") {
		t.Errorf("a second s went to %s and says %q", h.m.focused, h.m.notice)
	}
	// The card has another command by now, which isn't the one at the prompt.
	h.m.do(keys.Return)
	h.m.goSets[0].Goes[0].Run = "make new"
	h.plain()
	h.press("s")
	if !strings.Contains(h.m.notice, "wasn't typed in it: make new") {
		t.Errorf("with another command it says %q", h.m.notice)
	}
}

// At every height a card's buttons can be clicked only where they're drawn, and
// each card's command counts as shown only when all of it is, highlighted or not.
func TestLowCards(t *testing.T) {
	h := goesWindow(t)
	h.m.goSets[0].Goes[1].Run = strings.Repeat("b", 150) + "END"
	some, none := false, false
	for height := 12; height < 40; height++ {
		h.update(tea.WindowSizeMsg{Width: 200, Height: height})
		out := h.plain()
		p := h.m.goesUp()
		button := false
		for _, s := range p.spots {
			button = button || s.do == "shell"
		}
		if drawn := strings.Contains(out, "Shell "); button != drawn {
			t.Errorf("%d high: buttons drawn %v, clickable %v", height, drawn, button)
		}
		for i, end := range []string{"--demo", "END"} {
			if drawn, whole := strings.Contains(out, end), p.whole[i]; drawn != whole {
				t.Errorf("%d high: all of command %d drawn %v, taken as %v", height, i+1, drawn, whole)
			}
		}
		some, none = some || p.whole[1], none || !p.whole[1]
	}
	if !some || !none {
		t.Error("no height had it cut, or none had it whole")
	}
}

// newShells is the shells the window has asked for.
func newShells(h *harness) (out []protocol.Message) {
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			out = append(out, m)
		}
	}
	return out
}

// s goes by the command the card showed: with another come since, the card shows
// that one first.
func TestSTypesOnlyWhatTheCardShowed(t *testing.T) {
	h := goesWindow(t)
	h.plain()
	h.srv.take()
	h.m.goSets[0].Goes[0].Run = "make other"
	h.press("s")
	if got := newShells(h); len(got) != 0 || h.m.goesUp() == nil || !strings.Contains(h.m.notice, "only just come") {
		t.Fatalf("it asked %+v and says %q", got, h.m.notice)
	}
	if !strings.Contains(h.plain(), "make other") {
		t.Error("the card doesn't show the new one")
	}
	h.press("s")
	if got := newShells(h); len(got) != 1 || got[0].Text != "make other" {
		t.Errorf("then it asked %+v", got)
	}
}

// A shell a session opened in the go's folder may have its words at the prompt,
// so s opens another.
func TestSLeavesASessionsShellAlone(t *testing.T) {
	h := goesWindow(t)
	shell := goShellTab("1")
	shell.ByAgent = true
	h.tabs(overviewProjects, append(goTabs(), shell), "o")
	h.plain()
	h.srv.take()
	h.press("s")
	if got := newShells(h); len(got) != 1 || h.m.focused == "shell1" {
		t.Errorf("it asked %+v and is on %s", got, h.m.focused)
	}
}

// What's pressed while the shell is coming isn't sent on to it, where an enter
// would run the command as it's typed.
func TestKeysBeforeAGosShellAreLeftOut(t *testing.T) {
	for _, run := range []string{"make demo", ""} {
		h := goesWindow(t)
		h.m.goSets[0].Goes[0].Run = run
		h.plain()
		h.srv.take()
		h.press("s")
		ask := newShells(h)[0].ID
		h.press("enter")
		h.update(tea.PasteMsg{Content: "ls"})
		h.tabs(overviewProjects, append(goTabs(), goShellTab("1")), "shell1")
		h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "shell1"})
		sent := 0
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
				sent++
			}
		}
		if want := map[bool]int{true: 0, false: 2}[run != ""]; sent != want {
			t.Errorf("with command %q, %d were sent on, not %d", run, sent, want)
		}
	}
}

// When the server couldn't type the command, the next s says it isn't there.
func TestASecondShellSaysTheCommandWasntTyped(t *testing.T) {
	h := goesWindow(t)
	h.plain()
	h.srv.take()
	h.press("s")
	ask := ""
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			ask = m.ID
		}
	}
	h.tabs(overviewProjects, append(goTabs(), goShellTab("1")), "shell1")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "shell1"})
	h.server(protocol.Message{Type: protocol.TypeInfo, ID: ask, Tab: "shell1", Text: "This wasn't typed, as the shell didn't say it was ready: x"})
	h.m.SelectTab("shell1")
	h.m.do(keys.Return)
	h.press("s")
	if !strings.Contains(h.m.notice, "wasn't typed in it") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// Going to what needs them from elsewhere, back is to where that started, not
// to a card they left before.
func TestBackFromWhatNeedsYouBeatsAnOldCard(t *testing.T) {
	h := goesWindow(t)
	h.press("1", "enter")
	h.m.SelectTab("o")
	h.m.awayFromHere(func() tea.Cmd { return h.m.SelectTab("row") })
	h.m.do(keys.Return)
	if h.m.goesUp() != nil || h.m.focused != "o" {
		t.Errorf("back went to %s, page %v", h.m.focused, h.m.goesUp() != nil)
	}
}

// A command the card has no room to show all of isn't typed.
func TestACommandThatDoesntFitIsntTyped(t *testing.T) {
	h := goesWindow(t)
	h.m.goSets[0].Goes[0].Run = "make demo" + strings.Repeat(" ", 150) + "; more"
	h.update(tea.WindowSizeMsg{Width: 200, Height: 16})
	h.plain()
	h.srv.take()
	h.press("s")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew && m.Text != "" {
			t.Errorf("it asked for %q", m.Text)
		}
	}
	if !strings.Contains(h.m.notice, "hasn't shown all of it") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// A go whose session has closed still has its folder, and one with no command,
// or one that can't be shown as it is, gets a plain shell.
func TestAShellWithNoCommand(t *testing.T) {
	h := goesWindow(t)
	h.m.goSets[0].Goes[1].Run = "make\u200b demo"
	for key, want := range map[string]string{"2": "/w/2", "3": "/w/3"} {
		if h.m.goesUp() == nil {
			h.m.do(keys.CompareGoes)
		}
		if out := h.plain(); strings.Contains(out, "make") {
			t.Errorf("the card has a command that can't be shown:\n%s", out)
		}
		h.srv.take()
		h.press(key, "s")
		n := 0
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeNew {
				n++
				if m.Cwd != want || m.Text != "" || m.Tab == "" {
					t.Errorf("go %s asked %+v", key, m)
				}
			}
		}
		if n != 1 {
			t.Errorf("go %s asked %d times", key, n)
		}
	}
	h.m.do(keys.CompareGoes)
	h.m.goSets[0].Goes[2].Gone = true
	h.srv.take()
	h.press("3", "s")
	if h.m.goesUp() == nil || !strings.Contains(h.m.notice, "taken away") {
		t.Errorf("with its folder gone it says %q", h.m.notice)
	}
}

// The card has all of a long command, as that's what will be typed.
func TestACardShowsAllOfTheCommand(t *testing.T) {
	h := goesWindow(t)
	h.m.goSets[0].Goes[0].Run = strings.Repeat("a", 90) + "END"
	if out := h.plain(); !strings.Contains(out, "END") {
		t.Errorf("it's cut:\n%s", out)
	}
}

// One that asks something in its reply has finished, and one with a question box
// up hasn't.
func TestAGoThatAsksInItsReplyShowsIt(t *testing.T) {
	said := protocol.Go{Reply: "It floats. Do you want it wider?"}
	for _, c := range []struct {
		tab  protocol.TabInfo
		want bool
	}{
		{protocol.TabInfo{State: "done"}, false},
		{protocol.TabInfo{State: "needs_you", InChat: true}, false},
		{protocol.TabInfo{State: "needs_you"}, true},
		{protocol.TabInfo{State: "working"}, true},
	} {
		if got := goShowsScreen(said, c.tab); got != c.want {
			t.Errorf("%s, in chat %v: shows its screen %v", c.tab.State, c.tab.InChat, got)
		}
	}
}

// The page looks again when a session on it changes state, and not otherwise.
func TestGoesPageFollows(t *testing.T) {
	h := goesWindow(t)
	h.srv.take()
	tabs := goTabs()
	h.tabs(overviewProjects, tabs, "o")
	if sent := goesSent(h, protocol.GoesLook); len(sent) != 0 {
		t.Errorf("with nothing changed it asked %+v", sent)
	}
	tabs[len(tabs)-1].State = "done"
	h.tabs(overviewProjects, tabs, "o")
	if sent := goesSent(h, protocol.GoesLook); len(sent) != 1 {
		t.Errorf("as one finished it asked %d times", len(sent))
	}
}

func TestStartingGoes(t *testing.T) {
	h := col1Window(t, overviewProjects, goTabs(), "o")
	h.m.do(keys.StartGoes)
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "It needs a short name") || len(goesSent(h, protocol.GoesCheck)) != 0 {
		t.Fatalf("with nothing typed:\n%s", out)
	}
	typeText(h, "Recipe filter")
	h.press("tab")
	typeText(h, "Filter the list")
	golden(t, h, "goes-form-200x50")
	h.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	golden(t, h, "goes-form-100x30")
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.press("esc") // it's kept
	h.m.do(keys.StartGoes)
	h.press("enter")
	sent := goesSent(h, protocol.GoesCheck)
	if len(sent) != 1 || sent[0].Goes.Name != "Recipe filter" || sent[0].Goes.Job != "Filter the list" || len(sent[0].Goes.Ways) != 3 || sent[0].Project != "p" || sent[0].Tab != "o" {
		t.Fatalf("it asked %+v", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeGoes, ID: sent[0].ID, Goes: &protocol.Goes{Do: protocol.GoesCheck, Title: "Start 3 sessions on Recipe filter?", Body: "It costs about 3 times what one session would use on it.", Yes: "start 3", Plan: "shown"}})
	if out := h.plain(); !strings.Contains(out, "about 3 times") || len(goesSent(h, protocol.GoesStart)) != 0 {
		t.Fatalf("it doesn't ask first:\n%s", out)
	}
	h.m.confirm.shown = h.m.confirm.shown.Add(-offerArm)
	h.m.focused = "row" // what was in front has gone meanwhile
	h.press("y")
	sent = goesSent(h, protocol.GoesStart)
	if len(sent) != 1 || sent[0].Tab != "o" || sent[0].Project != "p" || sent[0].Goes.Plan != "shown" || sent[0].Goes.Name != "Recipe filter" || len(sent[0].Goes.Ways) != 3 {
		t.Fatalf("a yes sent %+v", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Sets: []protocol.GoSet{filterSet()}}})
	h.server(protocol.Message{Type: protocol.TypeGoes, ID: sent[0].ID, Goes: &protocol.Goes{Do: protocol.GoesStart, Set: "s1"}})
	if p := h.m.goesUp(); p == nil || p.set != "s1" || h.m.goesDraft != nil {
		t.Errorf("the page isn't up on it:\n%s", h.plain())
	}
}

// An empty way says how many goes there are without it.
func TestAnEmptyWaySaysHowManyAreLeft(t *testing.T) {
	h := col1Window(t, overviewProjects, goTabs(), "o")
	h.m.do(keys.StartGoes)
	says := func(want string, boxes int) {
		t.Helper()
		out := h.plain()
		if strings.Count(out, want) != boxes || strings.Count(out, "leave empty") > boxes {
			t.Fatalf("not %d times %q:\n%s", boxes, want, out)
		}
	}
	says("leave empty for 3", 1)
	for range 4 { // to way 3
		h.press("tab")
	}
	h.press("ctrl+u")
	says("leave empty for 2", 2)
	h.press("shift+tab")
	h.press("ctrl+u")
	says("it needs at least 2 ways", 3)
	typeText(h, "A page")
	says("leave empty for 2", 2)
}

// What the server refuses is said in the form, which stays as it was.
func TestStartingGoesRefused(t *testing.T) {
	h := col1Window(t, overviewProjects, goTabs(), "o")
	h.m.do(keys.StartGoes)
	typeText(h, "Filter")
	h.press("tab")
	typeText(h, "Filter it")
	h.press("enter")
	sent := goesSent(h, protocol.GoesCheck)
	h.server(protocol.Message{Type: protocol.TypeGoes, ID: sent[0].ID, Goes: &protocol.Goes{Do: protocol.GoesCheck, Why: "there's a branch filter-go-1 already: use another name"}})
	if out := h.plain(); !strings.Contains(out, "There's a branch filter-go-1 already") || !strings.Contains(out, "Filter it") {
		t.Errorf("it says:\n%s", out)
	}
}

// A form whose answer was lost with the server can be used again.
func TestStartingGoesWhenTheServerRestarts(t *testing.T) {
	h := col1Window(t, overviewProjects, goTabs(), "o")
	h.m.do(keys.StartGoes)
	typeText(h, "Filter")
	h.press("tab")
	typeText(h, "Filter it")
	h.press("enter")
	h.m.goesAgain()
	if out := h.plain(); !strings.Contains(out, "started again before it answered") {
		t.Errorf("it says:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	if sent := goesSent(h, protocol.GoesCheck); len(sent) != 1 {
		t.Errorf("enter sent %+v", sent)
	}
}
