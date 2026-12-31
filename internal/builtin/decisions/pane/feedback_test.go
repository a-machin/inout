package pane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The strip and the Decisions float with long names and many tabs.

const installTitle = "Whether I publish the new rates as soon as its test run passes"
const installChanges = "When the full run passes and the branch is in local main, I try the new prices with it in a throwaway, run make build in the server's folder, then restart nginx."

// installStrip is one decision with a long title.
func installStrip() Snapshot {
	d := od("d433", installTitle, func(d *Decision) {
		d.Number, d.Session, d.Waiting, d.Impact = 433, "s2", "blocked", "hard-to-undo"
		d.Problem, d.Scenario = "The price you're showing is from 22 Dec.", "You're typing in the forum tab when the run passes."
		d.Options = []Option{{ID: 1, Label: "Yes, publish when it passes", Changes: installChanges}, {ID: 2, Label: "Don't publish yet"}}
		d.Recommendation = &Recommendation{Option: 1, Reason: "it's quick"}
		d.Sources = []Source{{Label: "handover.md"}}
	})
	return Snapshot{Tab: Tab{ID: "t2"}, Session: "s2", Decisions: []Decision{d}, Total: 78}
}

// row0 is the row of tabs, which the card can be over.
func row0(m tea.Model) string {
	l, _ := m.(Model).stripHeader()
	return l.Text()
}

// flat is a view's words with the wrapping taken out.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestTabNamesAreWholeWhileTheyFit(t *testing.T) {
	m, _ := stripModel(t, installStrip())
	m = resize(m, 110, 12)
	if got := row0(m); !strings.HasPrefix(got, "◆ d433 "+installTitle+" waits  ") || !strings.HasSuffix(got, "  S  list 1   D  all") {
		t.Errorf("row %q", got)
	}
	// Too narrow: the lists' names go short, then the longest name is cut at a
	// word.
	s := installStrip()
	s.Decisions = append(s.Decisions, od("d434", "Which column", func(d *Decision) { d.Number = 434 }))
	m, _ = stripModel(t, s)
	m = resize(m, 80, 12)
	if got := row0(m); !strings.Contains(got, "◆ d433 Whether I publi") || !strings.Contains(got, "… waits │ ◇ d434 Which co…") || !strings.HasSuffix(got, "  S  2   D ") || DisplayWidth(got) > 80 {
		t.Errorf("row at 80 %q", got)
	}
}

func TestAFullRowKeepsTheListAndTheOpenTab(t *testing.T) {
	s := installStrip()
	for i := range 9 {
		s.Decisions = append(s.Decisions, od("d50"+string(rune('0'+i)), "Another long question about the thing", func(d *Decision) { d.Number = 500 + i }))
	}
	m, _ := stripModel(t, s)
	m = resize(m, 70, 12)
	for i := range 11 {
		got := row0(m)
		if !strings.Contains(got, " S  10   D ") || DisplayWidth(got) > 70 {
			t.Fatalf("after %d: row %q", i, got)
		}
		if nm := m.(Model); nm.screen == screenDecision && !strings.Contains(got, nm.dv.dec.ID) {
			t.Errorf("after %d: %s is open and not in %q", i, nm.dv.dec.ID, got)
		}
		_, spans := m.(Model).stripHeader()
		for _, sp := range spans {
			if sp.from >= sp.to || sp.to > 70 {
				t.Errorf("span %+v", sp)
			}
		}
		m = press(t, m, "l")
	}
}

func TestADescriptionThatDoesNotFitWraps(t *testing.T) {
	d := installStrip().Decisions[0]
	v := openPanel(d)
	v.Picked = 2
	var ls []string
	for _, l := range questionLines(d, v, 100) {
		ls = append(ls, l.Text())
	}
	i := indexOf(ls, func(l string) bool { return strings.HasPrefix(l, "  1 Yes") })
	if ls[i] != "  1 Yes, publish when it passes  Suggested" || !strings.HasPrefix(ls[i+1], "     When the full run") {
		t.Errorf("option 1:\n%s", strings.Join(ls, "\n"))
	}
	if all := strings.Join(ls, "\n"); strings.Contains(all, "…") || !strings.Contains(flat(all), installChanges) {
		t.Errorf("cut:\n%s", all)
	}
}

func TestTheIdleLineNamesKeysThatWork(t *testing.T) {
	m, _ := stripModel(t, Snapshot{Tab: Tab{ID: "t2"}, Session: "s2", Total: 78, View: "open"})
	if got, want := view(m), "Nothing waiting from this session"; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "  D  all decisions") {
		t.Errorf("in the strip: %q", got)
	}
	// D goes to a float over the strip, which InOut doesn't count as leaving.
	m = press(t, m, "D")
	if got := view(m); !strings.HasPrefix(got, "Nothing waiting") {
		t.Errorf("after D: %q", got)
	}
	// Left, it's the line that is always there.
	m = stripStep(m, tea.BlurMsg{})
	if got, n := view(m), m.(Model).stripRows(); n != 1 || !strings.HasPrefix(got, "None pending") {
		t.Errorf("in the chat it wants %d rows for %q", n, got)
	}
}

func TestThePrefixIsInOutsOwn(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	for prefix, want := range map[string]string{"": "^b", "ctrl+a": "^a", "ctrl+alt+x": "^⌥x"} {
		b, _ := json.Marshal(map[string]string{"prefix": prefix})
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
		eq(t, prefix, Config{Settings: file}.prefixKey(), want)
	}
	eq(t, "no file", Config{Settings: file + "x"}.prefixKey(), "^b")
}

// With the keys in the chat, nothing the strip draws names a bare letter.
func TestNoLettersWithoutTheKeys(t *testing.T) {
	yes := designStrip(t).Decisions[1]
	snaps := map[string]Snapshot{"a choice": installStrip(), "a yes or no": {Tab: Tab{ID: "t2"}, Session: "s2", Decisions: []Decision{yes}}}
	for name, s := range snaps {
		for _, w := range []int{100, 200} {
			m, _ := stripModel(t, s)
			m = resize(m, w, 40)
			m = stripStep(m, tea.BlurMsg{})
			out := view(m)
			for _, k := range []string{" t talk", "c your own", "· m", "m hide", "tab to expand", "enter sends", "press 1"} {
				if strings.Contains(out, k) {
					t.Errorf("%s at %d names %q:\n%s", name, w, k, out)
				}
			}
		}
	}
	held := installStrip()
	held.Decisions[0].Holding = true
	held.StripHolds = []Hold{{ID: "h", Decisions: []string{"d433"}, Keys: []string{tabKey(held.Decisions[0])}, Until: timeNow().Add(4 * time.Second)}}
	m, _ := stripModel(t, held)
	if v := view(m); !strings.HasPrefix(v, "↺ d433 4s") || !strings.Contains(v, " u  undo") {
		t.Errorf("held: %q", view(m))
	}
	m = stripStep(m, tea.BlurMsg{})
	if v := view(m); strings.HasPrefix(v, "u ") || !strings.Contains(v, "^⇧d then u to undo") {
		t.Errorf("held, in the chat: %q", v)
	}
}

// The card's place.

func TestTheCardIsBesideAWideQuestion(t *testing.T) {
	m, a := stripModel(t, installStrip())
	asked := func() int { s, _ := lastOf(a, "dock-size"); return s.Rows }
	m = resize(m, 160, 30)
	v := view(m)
	rows := strings.Split(v, "\n")
	at := indexOf(rows, func(l string) bool { return strings.Contains(l, "CHOICE") })
	if at != 1 || !strings.HasPrefix(rows[at], installTitle) {
		t.Fatalf("the card isn't beside the question's first row:\n%s", v)
	}
	wantInOrder(t, v, "CHOICE", "hard to undo · Claude is waiting", "The price you're showing", "You're typing", "Sources: handover.md", " m  hide details")
	for _, l := range rows {
		if DisplayWidth(l) > 160 {
			t.Errorf("%d wide: %q", DisplayWidth(l), l)
		}
	}
	with := asked()
	m = press(t, m, "m")
	if v = view(m); strings.Contains(v, "CHOICE") || !strings.Contains(v, "▸ details  m ") {
		t.Errorf("m left it:\n%s", v)
	}
	if asked() > with+3 { // the folded line, and what the card said
		t.Errorf("%d rows with the card, %d without", with, asked())
	}
	m = press(t, m, "m")
	m = resize(m, 159, 30)
	if v = view(m); !strings.HasPrefix(v, "╭") {
		t.Errorf("at 159 it isn't over the tabs:\n%s", v)
	}
}

// A yes or no's scenario is in the card when that is beside it, else in the
// body, and never in both.
func TestAYesOrNoHasItsCaseOnce(t *testing.T) {
	s := designStrip(t)
	m, _ := stripModel(t, s)
	for _, w := range []int{120, 200} {
		m = resize(m, w, 30)
		if n := strings.Count(view(m), "6 commits on taller-box"); n != 1 {
			t.Errorf("at %d the case is there %d times:\n%s", w, n, view(m))
		}
	}
	m = press(t, m, "m")
	if n := strings.Count(view(m), "6 commits on taller-box"); n != 1 {
		t.Errorf("hidden, the case is there %d times:\n%s", n, view(m))
	}
}

// inOutWith answers each size the strip asks for as InOut does, with at most
// most rows, until it asks for no other.
func inOutWith(m tea.Model, a *acts, width, most int) tea.Model {
	for range 10 {
		size, _ := lastOf(a, "dock-size")
		h := min(size.Rows, most)
		if h == m.(Model).height && width == m.(Model).width {
			return m
		}
		m = resize(m, width, h)
	}
	return m
}

func TestBelow160TheCardShowsOnlyWithSixRowsOfChatLeft(t *testing.T) {
	s := installStrip()
	m, a := stripModel(t, s)
	m = resize(m, 110, 1) // The user isn't in it yet
	m = inOutWith(m, a, 110, 60)
	need := m.(Model).height
	if v := view(m); !strings.HasPrefix(v, "╭") || !strings.Contains(v, "problem and details") {
		t.Fatalf("no card with all the room there is:\n%s", v)
	}
	needs := m.(Model).rowsToShow()
	if chat := sessionBox(needs) - 1 - need; chat < chatLeast {
		t.Errorf("%d rows of chat", chat)
	}
	for most, shows := range map[int]bool{needs: true, needs - 1: false} {
		m, a = stripModel(t, s)
		m = resize(m, 110, 1)
		m = inOutWith(m, a, 110, most)
		v := view(m)
		if got := strings.HasPrefix(v, "╭"); got != shows {
			t.Errorf("room for %d, %d needed: card %v\n%s", most, need, got, v)
		}
		if shows {
			continue
		}
		if !strings.Contains(v, "▸ details  m ") || m.(Model).height != m.(Model).questionRows()+1 {
			t.Errorf("folded in %d rows:\n%s", m.(Model).height, v)
		}
		// m is the user's own choice, room or not, and a click on the line is m.
		shown := press(t, m, "m")
		if !strings.HasPrefix(view(inOutWith(shown, a, 110, most)), "╭") {
			t.Errorf("m didn't show it:\n%s", view(shown))
		}
		clicked := stripStep(m, tea.MouseClickMsg{X: 3, Y: 1, Button: tea.MouseLeft})
		if clicked.(Model).card != cardShown {
			t.Error("a click on the folded line did nothing")
		}
	}
}

// Going through the options never folds the card or brings it back, whatever
// their heights and whatever room there is.
func TestTheCardStaysAsAMoves(t *testing.T) {
	s := installStrip()
	s.Decisions[0].Options[1].Changes = strings.Repeat("A much longer description of what this does. ", 12)
	for most := 8; most < 40; most++ {
		m, a := stripModel(t, s)
		m = resize(m, 110, 1)
		m = inOutWith(m, a, 110, most)
		was := m.(Model).cardPlace()
		for _, k := range []string{"j", "j", "k", "k"} {
			m = press(t, m, k)
			if got := m.(Model).cardPlace(); got != was {
				t.Fatalf("room for %d: %s made it %d, was %d", most, k, got, was)
			}
			m = inOutWith(m, a, 110, most)
		}
	}
}

// The size for an ask that has since been replaced says nothing of the most
// there is.
func TestALateSizeIsNotTheLimit(t *testing.T) {
	m := New(Config{Strip: true})
	m.width, m.sentBefore, m.sentRows, m.rowsMost = 110, 18, 21, 18
	if m = m.sizedTo(tea.WindowSizeMsg{Width: 110, Height: 18}); m.rowsCapped {
		t.Error("the size before is taken for the limit")
	}
	if m = m.sizedTo(tea.WindowSizeMsg{Width: 110, Height: 19}); !m.rowsCapped || m.rowsMost != 19 {
		t.Errorf("19 of 21: capped %v at %d", m.rowsCapped, m.rowsMost)
	}
}

func TestATallWindowShowsTheCard(t *testing.T) {
	for most := 1; most < 80; most++ { // against InOut's own sum
		inner := sessionBox(most)
		if got := min(inner*70/100, inner-5); got < most {
			t.Errorf("a box of %d gives %d, not %d", inner, got, most)
		}
	}
}

// The list of everything from this session.

func sessionSnap() Snapshot {
	s := installStrip()
	at := func(h int) string { return time.Date(2026, 12, 22, h, 0, 0, 0, time.Local).Format(time.RFC3339) }
	one := 1
	add := func(id string, n, hour int, f func(*Decision)) {
		d := od(id, "About "+id, func(d *Decision) {
			d.Number, d.Session, d.CreatedAt = n, "s2", at(hour)
			d.Options = []Option{{ID: 1, Label: "Count only"}, {ID: 2, Label: "All"}}
		})
		f(&d)
		s.Decisions = append(s.Decisions, d)
	}
	add("d350", 350, 8, func(d *Decision) {
		d.State, d.DecidedBy, d.Section, d.Answer = "sent", "claude", "claudes-call", &Answer{Option: &one}
	})
	add("d431", 431, 12, func(d *Decision) {
		d.State, d.Holding, d.Answer = "ready", true, &Answer{Option: &one, AnsweredAt: at(12)}
	})
	add("d389", 389, 9, func(d *Decision) { d.State, d.Answer = "sent", &Answer{Option: &one, AnsweredAt: at(9)} })
	add("d404", 404, 10, func(d *Decision) {
		d.State, d.Answer = "sent", &Answer{Option: &one, AnsweredAt: at(10)}
		d.Outcomes = []Outcome{{At: at(11), Did: "Changes opens in the panel."}}
	})
	add("d405", 405, 10, func(d *Decision) { d.State = "withdrawn" })
	s.StripHolds = []Hold{{ID: "h1", Session: "s2", Decisions: []string{"d431"}, Keys: []string{"/f/d431/d431"}, Until: timeNow().Add(4 * time.Second)}}
	return s
}

func TestTheListHasTheFourGroups(t *testing.T) {
	m, a := stripModel(t, sessionSnap())
	m = resize(m, 140, 30)
	m = press(t, m, "S")
	v := view(m)
	wantInOrder(t, v, "◆ d433", " S  list 5",
		"WAITING ON YOU", "› ◆ d433 "+installTitle+"   blocked",
		"CLAUDE'S CALLS", "✦ d350 About d350   Claude's call · 1 Count only",
		"SENDING", "◇ d431 About d431   sending in 4s · u undo",
		"ANSWERED", "✓ d404 About d404   1 Count only · 22 Dec 10:00", "✓ d389",
		" ⏎  open   j/k  move   b  back")
	if strings.Contains(v, "d405") {
		t.Error("a withdrawn one is listed")
	}
	if size, _ := lastOf(a, "dock-size"); size.Rows != strings.Count(v, "\n")+1 {
		t.Errorf("asked for %d rows for\n%s", size.Rows, v)
	}
	m = press(t, m, "u")
	if act, ok := lastOf(a, "strip-undo"); !ok || act.ID != "h1" {
		t.Errorf("u sent %+v", act)
	}
}

func TestOpeningFromTheList(t *testing.T) {
	s := sessionSnap()
	s.Decisions[2].Holding, s.Decisions[2].State, s.StripHolds = false, "sent", nil
	m, _ := stripModel(t, s)
	m = resize(m, 140, 30)
	m = press(t, m, "S", "enter")
	if nm := m.(Model); nm.screen != screenDecision || nm.dv.dec.ID != "d433" {
		t.Fatalf("enter on a waiting one: screen %d\n%s", nm.screen, view(m))
	}
	m = press(t, m, "S", "j", "j", "j", "enter")
	v := view(m)
	wantInOrder(t, v, "d404 About d404", "You: Count only", "What came of it", "Changes opens in the panel.")
	if strings.Contains(v, "WAITING ON YOU") {
		t.Errorf("the list is still there:\n%s", v)
	}
	// To read only: nothing here answers it.
	if n := press(t, m, "1", "enter", "t"); view(n) != v {
		t.Errorf("a key did something:\n%s", view(n))
	}
	m = press(t, m, "b")
	if v = view(m); !strings.Contains(v, "› ✓ d404") {
		t.Errorf("b didn't go back to its row:\n%s", v)
	}
	m = press(t, m, "b")
	if m.(Model).screen != screenDecision {
		t.Errorf("b didn't go back to the decision:\n%s", view(m))
	}
}

func TestAClickOpensFromTheList(t *testing.T) {
	m, _ := stripModel(t, installStrip())
	m = resize(m, 140, 30)
	x := strings.Index(row0(m), "this session's list")
	m = stripStep(m, tea.MouseClickMsg{X: DisplayWidth(row0(m)[:x]) + 2, Y: len(m.(Model).stripCardLines()), Button: tea.MouseLeft})
	if m.(Model).screen != screenSession {
		t.Fatalf("a click on its key:\n%s", view(m))
	}
	m = stripStep(m, tea.MouseClickMsg{X: 9, Y: 2, Button: tea.MouseLeft})
	if m.(Model).screen != screenDecision {
		t.Errorf("a click on the row:\n%s", view(m))
	}
}

// A call the user can still overrule opens on Claude's calls.
func TestACallOpensWhereItIsOverruled(t *testing.T) {
	s := sessionSnap()
	s.StripHolds, s.Decisions[2].Holding, s.Decisions[2].State = nil, false, "sent"
	s.Calls = []Call{{Decision: s.Decisions[1]}}
	m, _ := stripModel(t, s)
	m = press(t, m, "S", "j", "enter")
	if nm := m.(Model); !nm.callOpen() || !sameDecision(nm.dv.dec, s.Calls[0].Decision) {
		t.Errorf("screen %d on %q", nm.screen, nm.dv.dec.ID)
	}
	m = press(t, m, "b")
	if nm := m.(Model); nm.screen != screenCalls || nm.callsRing != callKey(s.Calls[0]) {
		t.Errorf("after b: screen %d, ring %q", nm.screen, nm.callsRing)
	}
}

// With nothing waiting, stepping in is the list, b goes to the line that says
// nothing waits, and leaving the strip goes back to its one line. The next decision to arrive shows itself, not the list.
func TestTheListWithNothingWaiting(t *testing.T) {
	s := sessionSnap()
	waiting := s.Decisions[0]
	s.Decisions, s.StripHolds = s.Decisions[3:], nil
	m, a := stripModel(t, s)
	rows := func() int { x, _ := lastOf(a, "dock-size"); return x.Rows }
	if v := view(m); !strings.HasPrefix(row0(m), "Nothing waiting from this session  ") || !strings.Contains(row0(m), " S  this session's list 2") || !strings.Contains(v, "✓ d404") {
		t.Fatalf("the list:\n%s", v)
	}
	back := press(t, m, "b")
	if !strings.HasPrefix(view(back), "Nothing waiting") {
		t.Errorf("b from it:\n%s", view(back))
	}
	if back = press(t, back, "S"); view(back) != view(m) {
		t.Errorf("S goes to it again:\n%s", view(back))
	}
	if rows() != strings.Count(view(m), "\n")+1 {
		t.Errorf("%d rows for\n%s", rows(), view(m))
	}
	m = stripStep(m, tea.BlurMsg{})
	if v := view(m); !strings.HasPrefix(v, "None pending") {
		t.Errorf("after leaving: %q", v)
	}
	s.Decisions = append([]Decision{waiting}, s.Decisions...)
	m = stripStep(m, s)
	if nm := m.(Model); nm.screen != screenDecision || nm.dv.dec.ID != "d433" {
		t.Errorf("the new one doesn't show:\n%s", view(m))
	}
}

// The one open being answered elsewhere puts the tab before in its place, never
// the list.
func TestATabGoingDoesNotOpenTheList(t *testing.T) {
	s := twoTabs()
	m, _ := stripModel(t, s)
	m = press(t, m, "l")
	shown(t, m, "Second")
	s.Decisions = s.Decisions[:1]
	m = stripStep(m, s)
	shown(t, m, "First")
}

func TestAnEmptyListDoesNotOpen(t *testing.T) {
	m, _ := stripModel(t, Snapshot{Tab: Tab{ID: "t2"}, Session: "s2", Total: 8, View: "open"})
	m = press(t, m, "S", "j", "enter")
	if v := view(m); !strings.HasPrefix(v, "Nothing waiting") || strings.Contains(v, "list") {
		t.Errorf("%q", v)
	}
}

func TestTheListFitsItsWidth(t *testing.T) {
	for _, w := range []int{12, 30, 60, 110, 200} {
		m, _ := stripModel(t, sessionSnap())
		m = resize(m, w, 30)
		m = press(t, m, "S")
		for _, keys := range []string{"j", "j", "j", "enter"} {
			for _, l := range strings.Split(view(m), "\n") {
				if DisplayWidth(l) > w {
					t.Errorf("at %d: %q", w, l)
				}
			}
			m = press(t, m, keys)
		}
	}
}

// InOut takes at most 8 hints of 20 characters.
func TestStripHintsFitInOut(t *testing.T) {
	m, _ := stripModel(t, sessionSnap())
	m = resize(m, 200, 40)
	free := installStrip()
	n, _ := stripModel(t, free)
	n = resize(n, 200, 40)
	for name, m := range map[string]tea.Model{"held": m, "list": press(t, m, "S"), "read": press(t, m, "S", "j", "j", "enter"), "decision": n, "picked": press(t, n, "1")} {
		hs := m.(Model).stripHints()
		if len(hs) > maxHints || name != "list" && name != "read" && hs[len(hs)-1].Press != "esc" {
			t.Errorf("%s: %d hints %v", name, len(hs), hs)
		}
		for _, h := range hs {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("%s: %+v", name, h)
			}
		}
	}
}

// The float.

func TestTheFloatOpensOnTheDashboard(t *testing.T) {
	r := tabOn(t, 137, 40, came(twoSnap(), "t3"))
	if l := lines(r.m)[0]; r.tab().view != viewDash || !strings.HasPrefix(l, "Dashboard   Waiting 2   Big picture   ") {
		t.Errorf("view %d, first line %q", r.tab().view, l)
	}
	r.press("G")
	if r.tab().view != viewBoard {
		t.Errorf("G went to view %d", r.tab().view)
	}
	// A decision the user came to see is in Waiting, open.
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	s := came(twoSnap(), "t3")
	s.Overlay.Find = "d2"
	r.snap(s)
	if p := r.tab().waiting.panel; r.tab().view != viewWaiting || p == nil || p.ID != "d2" || r.tab().waiting.blurred {
		t.Errorf("view %d, panel %+v", r.tab().view, p)
	}
}

func TestTheViewKeysShortenThenGo(t *testing.T) {
	for w, want := range map[int]string{137: " g  next view   G  previous", 84: " g  next view   G  previous", 60: " g  views", 40: "Big picture"} {
		r := tabOn(t, w, 30, twoSnap())
		if l := lines(r.m)[0]; !strings.HasSuffix(l, want) {
			t.Errorf("at %d: %q", w, l)
		}
	}
}

// fromTab is the tab with decisions of its own to look at, and repo what InOut
// says each tab's is.
func fromTab(t *testing.T, ds []DashDecision, repo string) *tabRig {
	r := tabAt(t, 137, 40)
	r.in.repo = repo
	m := r.tab()
	m.scan = func() ([]DashDecision, bool) { r.scans++; return ds, r.scans == 1 }
	r.m = m
	return r
}

func TestTheDashboardStartsOnTheWorkACameFrom(t *testing.T) {
	ds := dashFixture()
	ds[3].Tab, ds[4].Tab = "t3", "t3" // Records, of an earlier week, then Old
	r := fromTab(t, ds, "")
	r.snap(came(twoSnap(), "t3"))
	r.send(tea.FocusMsg{})
	d := r.tab().dash
	if d.workKey != "alpha/Records" || d.cursor != "w:alpha/Records" || !d.focusLeft || !strings.HasSuffix(d.selKey, "/d5") || !strings.Contains(view(r.m), "▸ Records") {
		t.Fatalf("on %q, cursor %q, decision %q:\n%s", d.workKey, d.cursor, d.selKey, view(r.m))
	}
	// Left on another, it starts on the same one the next time.
	r.press("up", "up", "right", "enter")
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	r.snap(came(twoSnap(), "t3"))
	if d = r.tab().dash; d.workKey != "alpha/Records" || r.tab().answering {
		t.Errorf("the second time on %q, open %v", d.workKey, r.tab().answering)
	}
}

func TestATabThatAskedNothingStartsOnItsRepo(t *testing.T) {
	ds := dashFixture()
	for i := range ds {
		if ds[i].Repo == "beta" {
			ds[i].Folder = "/s/beta-5c71ec0a" // the hash of /src/beta/.git
		}
	}
	if !isStoreOf("beta-5c71ec0a", "/src/beta") {
		t.Fatalf("the fixture's folder isn't /src/beta's")
	}
	r := fromTab(t, ds, "/src/beta")
	r.snap(came(twoSnap(), "t3"))
	r.send(tea.FocusMsg{})
	if d := r.tab().dash; d.workKey != "beta-5c71ec0a/Popover" {
		t.Errorf("on %q, want beta's newest", d.workKey)
	}
	// From a tab with no repo it stays where it was left.
	r.press("up")
	was := r.tab().dash.workKey
	r.in.repo = ""
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	r.snap(came(twoSnap(), "t5"))
	if d := r.tab().dash; d.workKey != was || was == "beta-5c71ec0a/Popover" {
		t.Errorf("on %q, left on %q", d.workKey, was)
	}
}

// Once the user has moved, what InOut or the store says late doesn't move it back.
func TestTheDashboardStaysOnceAMoves(t *testing.T) {
	ds := dashFixture()
	ds[2].Tab = "t3"
	r := fromTab(t, ds, "")
	r.snap(came(twoSnap(), "t3"))
	r.send(tea.FocusMsg{})
	r.press("up")
	was := r.tab().dash.workKey
	r.send(dashRepo{"t3", "/src/beta"}, dashScanned{ds, true})
	if got := r.tab().dash.workKey; got != was {
		t.Errorf("moved from %q to %q", was, got)
	}
}

// A tab numbered 0 (a harness, the forum) has its name alone.
func TestATabNumberedZeroHasNoNumber(t *testing.T) {
	for want, e := range map[string]EveryTab{
		"main InOut":         {Name: "main InOut"},
		"InOut · main InOut": {Name: "main InOut", ProjectName: "InOut"},
		"3 Shell":            {Number: 3, Name: "Shell"},
		"3 in InOut · Shell": {Number: 3, Name: "Shell", ProjectName: "InOut"},
	} {
		eq(t, want, everyTabName(e), want)
	}
}

// With the list up during a send, the row has tabs to click, not the undo.
func TestAClickOnATabDuringASendIsNotUndo(t *testing.T) {
	m, a := stripModel(t, sessionSnap())
	m = resize(m, 140, 30)
	m = press(t, m, "S")
	m = stripStep(m, tea.MouseClickMsg{X: 2, Y: 0, Button: tea.MouseLeft})
	if act, ok := lastOf(a, "strip-undo"); ok {
		t.Errorf("it undid %+v", act)
	}
}

// Having been to the list and back, the strip is one row once nothing waits.
func TestTheStripIsALineAfterAVisitToTheList(t *testing.T) {
	s := installStrip()
	m, a := stripModel(t, s)
	m = press(t, m, "S", "b")
	s.Decisions = []Decision{s.Decisions[0]}
	s.Decisions[0].State = "sent"
	stripStep(m, s)
	if size, _ := lastOf(a, "dock-size"); size.Rows != 1 {
		t.Errorf("%d rows with nothing waiting", size.Rows)
	}
}

// One waiting can be opened and answered while another is on its way.
func TestOneCanBeAnsweredDuringASend(t *testing.T) {
	m, a := stripModel(t, sessionSnap())
	m = resize(m, 140, 30)
	m = press(t, m, "S", "enter")
	if nm := m.(Model); nm.screen != screenDecision || nm.dv.dec.ID != "d433" {
		t.Fatalf("not open to answer:\n%s", view(m))
	}
	stripStep(press(t, m, "1"), key("enter"))
	if act, ok := lastOf(a, "strip-answer"); !ok || act.ID != "d433" {
		t.Errorf("sent %+v", a.got)
	}
}

// The one being sent opens on its own tab, with its undo.
func TestTheOneBeingSentSaysItsUndo(t *testing.T) {
	m, _ := stripModel(t, sessionSnap())
	m = resize(m, 140, 30)
	m = press(t, m, "S", "j", "j", "enter")
	if v := view(m); !strings.Contains(v, "d431 About d431") || !strings.Contains(v, "↺ d431 4s") || !strings.Contains(v, " u  undo") {
		t.Error(v)
	}
}

// Parked is set aside as needing no answer, so it isn't waiting.
func TestAParkedOneIsNotWaiting(t *testing.T) {
	gs := sessionGroups([]Decision{od("d1", "One", func(d *Decision) { d.State = "parked" })})
	if len(gs) != 1 || gs[0].name != "ANSWERED" {
		t.Errorf("%+v", gs)
	}
}

// The strip is as tall with the keys as without, so stepping in or out never
// has InOut size it twice.
func TestTheStripIsAsTallWithoutTheKeys(t *testing.T) {
	for w := 60; w <= 200; w++ {
		m, a := stripModel(t, installStrip())
		m = resize(m, w, 40)
		in, _ := lastOf(a, "dock-size")
		m = stripStep(m, tea.BlurMsg{})
		if out, _ := lastOf(a, "dock-size"); out.Rows != in.Rows {
			t.Errorf("%d wide: %d rows with the keys, %d without", w, in.Rows, out.Rows)
		}
	}
}

// With the "all" list open, a float over the strip and closed again leaves the user
// on the same row, in the same entry. InOut sends no focus-out for it, and
// the keys that come after go on from there.
func TestAFloatOverTheListKeepsTheRow(t *testing.T) {
	s := installStrip()
	m, _ := stripModel(t, s)
	m = press(t, m, "S", "j")
	at := m.(Model).all
	if at.ring == "" {
		t.Fatal("no row chosen")
	}
	m = press(t, m, "D")
	m = stripStep(m, s) // serve says the same again while the float is up
	if now := m.(Model); now.all != at || now.stripSel != listSel {
		t.Errorf("on %+v after the float, want %+v", now.all, at)
	}
	m = stripStep(m, tea.BlurMsg{}) // and really leaving goes back to what waits
	if m.(Model).stripSel == listSel {
		t.Error("still in the list after leaving")
	}
}
