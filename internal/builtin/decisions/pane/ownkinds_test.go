package pane

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const note = "Out of something?\n\nTell Sam, who shops on Friday.\nLeave the jar on the side."

func anEdit(t *testing.T, over ...func(*Decision)) Decision {
	return mk(append([]func(*Decision){func(d *Decision) {
		d.Kind, d.Title, d.Options, d.Draft = "edit", "The note on the pantry door", nil, note
		d.Folder, d.Session, d.Impact = t.TempDir(), "s2", "easy-to-undo"
	}}, over...)...)
}

func anOrder(t *testing.T, over ...func(*Decision)) Decision {
	return mk(append([]func(*Decision){func(d *Decision) {
		d.Kind, d.Title, d.Options = "order", "Which jobs in the pantry go first", nil
		d.Items = []string{"Mend the shelf", "Label the jars", "Throw out old flour"}
		d.Folder, d.Session, d.Impact = t.TempDir(), "s2", "changes-outcome"
	}}, over...)...)
}

// ownView is one of the two views that send an answer, at 80x24.
type ownView struct {
	name string
	open func(t *testing.T, d Decision) (tea.Model, *acts)
	do   string // what it sends
}

func ownViews() []ownView {
	return []ownView{
		{"strip", func(t *testing.T, d Decision) (tea.Model, *acts) {
			s := snapshot()
			s.Decisions = []Decision{d}
			m, a := stripModel(t, s)
			return stripStep(m, tea.WindowSizeMsg{Width: 80, Height: 16}), a
		}, "strip-answer"},
		{"tab", func(t *testing.T, d Decision) (tea.Model, *acts) {
			a := &acts{}
			var m tea.Model = NewTab(Config{Act: a.act}, a.act, func() ([]DashDecision, bool) { return nil, true })
			m = stripStep(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			m = stripStep(m, viewMsg{viewWaiting, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Session: "s2", Name: "Pantry", Tab: Tab{ID: "t2"}, Decisions: []Decision{d}}}}}})
			tm := m.(TabModel)
			tm.view, tm.blurred, tm.waiting.blurred = viewWaiting, false, false
			tm.waiting = tm.waiting.openDecision(d)
			return tm, a
		}, "answer-send"},
	}
}

func inViews(t *testing.T, d func(t *testing.T) Decision, f func(t *testing.T, m tea.Model, a *acts, v ownView)) {
	for _, v := range ownViews() {
		t.Run(v.name, func(t *testing.T) {
			m, a := v.open(t, d(t))
			f(t, m, a, v)
		})
	}
}

// keysIn presses keys, running all that each asks for.
func keysIn(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		m = stripStep(m, key(k))
	}
	return m
}

// whereIs is where text is drawn.
func whereIs(t *testing.T, m tea.Model, text string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(view(m), "\n") {
		if before, _, ok := strings.Cut(l, text); ok {
			return ansi.StringWidth(before), y
		}
	}
	t.Fatalf("%q isn't drawn:\n%s", text, view(m))
	return 0, 0
}

func isDrawn(t *testing.T, m tea.Model, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !strings.Contains(view(m), s) {
			t.Errorf("%q isn't drawn:\n%s", s, view(m))
		}
	}
}

func clickWords(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	x, y := whereIs(t, m, text)
	return stripStep(m, tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
}

// drawnRow is the row text is drawn on.
func drawnRow(t *testing.T, m tea.Model, text string) int { _, y := whereIs(t, m, text); return y }

func TestAnEditOpensOnTheDraftAndSendsWhatItsChangedTo(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anEdit(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "Out of something?", "Tell Sam, who shops on Friday.", "Leave the jar", "Send as written", "Edit")
		was := drawnRow(t, m, "Leave the jar")
		m = keysIn(m, "e")
		if got := drawnRow(t, m, "Leave the jar"); got != was {
			t.Errorf("opening it moved the text from row %d to %d:\n%s", was, got, view(m))
		}
		m = keysIn(m, "H", "i", " ")
		isDrawn(t, m, "Hi █ut of something?", "Send", "esc stop typing")
		m = keysIn(m, "enter")
		got, ok := lastOf(a, v.do)
		if want := "Hi " + note; !ok || got.Text != want || got.Option != 0 {
			t.Errorf("sent %+v, want the text %q", got, want)
		}
	})
}

func TestAnEditIsSentAsWrittenWithA(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anEdit(t, func(d *Decision) { d.Draft = "all:\n\tbake" }) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		keysIn(m, "a")
		if got, ok := lastOf(a, v.do); !ok || got.Text != "all:\n\tbake" {
			t.Errorf("sent %+v, want the draft with its tab", got)
		}
	})
}

// A long draft scrolls under its keys, and with the cursor in it.
func TestALongEditScrollsAndKeepsItsKeys(t *testing.T) {
	long := func(t *testing.T) Decision {
		return anEdit(t, func(d *Decision) {
			var lines []string
			for i := range 40 {
				lines = append(lines, fmt.Sprintf("line %02d of the note", i+1))
			}
			d.Draft = strings.Join(lines, "\n")
		})
	}
	inViews(t, long, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "line 01", "Send as written")
		if n := len(strings.Split(view(m), "\n")); n > 24 {
			t.Errorf("%d rows drawn", n)
		}
		m = keysIn(m, "e")
		for i := 0; i < 39; i++ {
			m = keysIn(m, "down")
			if !strings.Contains(view(m), "█") {
				t.Fatalf("the cursor went out of view after %d rows down:\n%s", i+1, view(m))
			}
		}
		isDrawn(t, m, "█ine 40", "Send")
		for range 39 {
			m = keysIn(m, "up")
		}
		isDrawn(t, m, "█ine 01", "Send")
		m = keysIn(m, "esc")
		for range 60 {
			m = keysIn(m, "j")
		}
		isDrawn(t, m, "line 40", "Send as written")
	})
}

func TestAClickPutsTheCursorInAnEdit(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anEdit(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		x, y := whereIs(t, m, "Sam, who")
		m = stripStep(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		isDrawn(t, m, "Tell █am, who")
		x, y = whereIs(t, m, "jar on")
		m = stripStep(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		isDrawn(t, m, "Leave the █ar")
		m = keysIn(m, "b", "i", "g", " ")
		m = clickWords(t, m, "Send")
		if got, ok := lastOf(a, v.do); !ok || !strings.HasSuffix(got.Text, "Leave the big jar on the side.") {
			t.Errorf("sent %+v", got)
		}
	})
}

// Everything taken out is nothing to send, and esc brings the draft back.
func TestAnEmptiedEditIsNotSent(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anEdit(t, func(d *Decision) { d.Draft = "ab" }) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		m = keysIn(m, "e", "end", "backspace", "backspace")
		m = keysIn(m, "enter")
		if _, ok := lastOf(a, v.do); ok {
			t.Fatal("an empty text was sent")
		}
		isDrawn(t, m, "no text to send")
		m = keysIn(m, "esc")
		isDrawn(t, m, "> ab")
		m = keysIn(m, "e", "x")
		isDrawn(t, m, "x█b")
	})
}

// What was changed and not sent is kept on disk, and a draft left alone isn't.
func TestAnEditKeepsWhatWasTyped(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anEdit(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		var d Decision
		switch m := m.(type) {
		case Model:
			d = m.dv.dec
		case TabModel:
			d, _, _ = m.waiting.panelDecision()
		}
		path := filepath.Join(d.Folder, d.ID+".draft.json")
		m = keysIn(m, "e", "esc")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Error("a draft was kept with nothing changed")
		}
		m = keysIn(m, "e", "X", "esc")
		isDrawn(t, m, "XOut of something?", "changed, not sent yet")
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), "XOut of") {
			t.Errorf("on disk: %q", b)
		}
		again, _ := v.open(t, d)
		isDrawn(t, again, "XOut of something?")
		// a is Claude's text, and what was typed is there if u brings it back.
		keysIn(m, "a")
		if got, _ := lastOf(a, v.do); got.Text != note {
			t.Errorf("a sent %q", got.Text)
		}
		if got, _ := lastOf(a, v.do); !strings.HasPrefix(got.Kept, "XOut of") {
			t.Errorf("a kept %q", got.Kept)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Error("the draft is still there once it's sent")
		}
	})
}

func TestAnOrderMovesByKey(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anOrder(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "› 1 Mend the shelf", "Send this order", "Claude's order", "j/k pick", "J/K move")
		m = keysIn(m, "3", "K", "K")
		isDrawn(t, m, "› 1 Throw out old flour  was 3", "  2 Mend the shelf", "  3 Label the jars", "changed, not sent yet")
		m = keysIn(m, "j", "J")
		isDrawn(t, m, "  2 Label the jars", "› 3 Mend the shelf")
		m = keysIn(m, "J") // already last
		keysIn(m, "enter")
		if got, ok := lastOf(a, v.do); !ok || !slices.Equal(got.Order, []int{3, 2, 1}) {
			t.Errorf("sent %+v", got)
		}
	})
}

func TestShiftAndTheArrowsMoveAnItem(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anOrder(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		m = keysIn(m, "down")
		m = stripStep(m, tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
		isDrawn(t, m, "› 1 Label the jars", "  2 Mend the shelf")
		m = stripStep(m, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		isDrawn(t, m, "  1 Mend the shelf", "› 2 Label the jars")
	})
}

func TestAnOrderIsSentAsSuggestedWithA(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anOrder(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		keysIn(m, "J", "a")
		if got, ok := lastOf(a, v.do); !ok || !slices.Equal(got.Order, []int{1, 2, 3}) {
			t.Errorf("sent %+v", got)
		}
	})
}

func TestAnOrderMovesByMouse(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anOrder(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		m = clickWords(t, m, "▼")
		isDrawn(t, m, "  1 Label the jars", "› 2 Mend the shelf")
		m = clickWords(t, m, "▲")
		isDrawn(t, m, "› 1 Mend the shelf")
		// Dragged from the first row to the last and let go.
		x, y := whereIs(t, m, "Mend")
		m = stripStep(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		m = stripStep(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m = stripStep(m, tea.MouseMotionMsg{X: x, Y: y + 1, Button: tea.MouseLeft})
		m = stripStep(m, tea.MouseMotionMsg{X: x + 3, Y: y + 1, Button: tea.MouseLeft})
		m = stripStep(m, tea.MouseMotionMsg{X: x, Y: y + 2, Button: tea.MouseLeft})
		isDrawn(t, m, "  1 Label the jars", "  2 Throw out old flour", "› 3 Mend the shelf")
		m = stripStep(m, tea.MouseReleaseMsg{X: x, Y: y + 2, Button: tea.MouseLeft})
		m = stripStep(m, tea.MouseMotionMsg{X: x, Y: y})
		isDrawn(t, m, "› 3 Mend the shelf")
		clickWords(t, m, "Send this order")
		if got, ok := lastOf(a, v.do); !ok || !slices.Equal(got.Order, []int{2, 3, 1}) {
			t.Errorf("sent %+v", got)
		}
	})
}

// One enter can't send what's hard to undo in an order nobody has looked at.
func TestAHardToUndoOrderIsntSentUntouched(t *testing.T) {
	inViews(t, func(t *testing.T) Decision { return anOrder(t, func(d *Decision) { d.Impact = "hard-to-undo" }) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		m = keysIn(m, "enter")
		if _, ok := lastOf(a, v.do); ok {
			t.Fatal("enter sent it untouched")
		}
		keysIn(m, "J", "enter")
		if got, ok := lastOf(a, v.do); !ok || !slices.Equal(got.Order, []int{2, 1, 3}) {
			t.Errorf("sent %+v", got)
		}
	})
}

// The nine longest items there can be, each on two rows.
func TestALongOrderKeepsItsKeysInView(t *testing.T) {
	long := func(t *testing.T) Decision {
		return anOrder(t, func(d *Decision) {
			d.Items = nil
			for i := range 9 {
				d.Items = append(d.Items, fmt.Sprintf("job %d %s", i+1, strings.Repeat("shelf ", 12)))
			}
		})
	}
	inViews(t, long, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		for i := 1; i <= 9; i++ {
			m = keysIn(m, fmt.Sprint(i))
			isDrawn(t, m, fmt.Sprintf("› %d job %d", i, i), "Send this order")
		}
		m = keysIn(m, "K", "K", "K", "K", "K", "K", "K", "K")
		isDrawn(t, m, "› 1 job 9", "Send this order")
	})
}

// Taken back with u, each opens on what was sent.
func TestTakenBackItOpensOnWhatWasSent(t *testing.T) {
	inViews(t, func(t *testing.T) Decision {
		return anEdit(t, func(d *Decision) { d.TakenBack = &Answer{Text: "Tell Alex.", Says: "edited, 4 lines changed"} })
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) { isDrawn(t, m, "> Tell Alex.") })
	inViews(t, func(t *testing.T) Decision {
		return anOrder(t, func(d *Decision) { d.TakenBack = &Answer{Order: []int{2, 1, 3}, Text: "x", Says: "y"} })
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "› 1 Label the jars", "  2 Mend the shelf")
	})
}

func TestListsSayAnEditOrAnOrderInAFewWords(t *testing.T) {
	d := anEdit(t, state("ready"), func(d *Decision) { d.Answer = &Answer{Text: "one\ntwo", Says: "edited, 3 lines changed"} })
	eq(t, "chosen", chosenText(d), "✓ edited, 3 lines changed")
	eq(t, "words", answerWords(d), "edited, 3 lines changed")
	eq(t, "picked", pickedText(d), "edited, 3 lines changed")
	eq(t, "dashboard", answerLabel(DashDecision{Decision: d}), "edited, 3 lines changed")
}

// The docked pane saves, and s sends.
func TestTheDockedPaneTakesBoth(t *testing.T) {
	open := func(d Decision) (tea.Model, *acts) {
		a := &acts{}
		s := snapshot()
		s.Decisions = []Decision{d}
		return opened(t, a, 24, s, d.ID), a
	}
	m, a := open(anEdit(t))
	isDrawn(t, m, "Out of something?", "Leave the jar")
	keysIn(m, "e", "X", "enter")
	if got, ok := lastOf(a, "text"); !ok || got.Text != "X"+note {
		t.Errorf("sent %+v", got)
	}
	m, a = open(anOrder(t))
	m = keysIn(m, "J")
	isDrawn(t, m, "1 Label the jars", "2 Mend the shelf")
	keysIn(m, "enter")
	if got, ok := lastOf(a, "text"); !ok || !slices.Equal(got.Order, []int{2, 1, 3}) {
		t.Errorf("sent %+v", got)
	}
}

// a sends Claude's own, and what was there instead goes with it for u: text
// typed now, or an answer sent before and taken back.
func TestSendingClaudesOwnKeepsYours(t *testing.T) {
	back := func(d *Decision) { d.TakenBack = &Answer{Text: "MY REWRITE", Says: "edited, 4 lines changed"} }
	inViews(t, func(t *testing.T) Decision { return anEdit(t, back) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		keysIn(m, "a")
		if got, _ := lastOf(a, v.do); got.Text != note || got.Kept != "MY REWRITE" {
			t.Errorf("sent %+v", got)
		}
	})
	inViews(t, func(t *testing.T) Decision { return anOrder(t) }, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		keysIn(m, "J", "a")
		if got, _ := lastOf(a, v.do); got.Kept != "2,1,3" {
			t.Errorf("sent %+v", got)
		}
	})
	// And u opens on it.
	inViews(t, func(t *testing.T) Decision {
		return anEdit(t, func(d *Decision) { d.TakenBack = &Answer{Text: note, Says: "as written", Kept: "MY REWRITE"} })
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) { isDrawn(t, m, "> MY REWRITE") })
	inViews(t, func(t *testing.T) Decision {
		return anOrder(t, func(d *Decision) { d.TakenBack = &Answer{Order: []int{1, 2, 3}, Text: "x", Says: "y", Kept: "2,1,3"} })
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) { isDrawn(t, m, "› 1 Label the jars") })
}

// Opened again by another answer, it starts from what was answered before.
func TestReopenedItOpensOnTheAnswerBefore(t *testing.T) {
	inViews(t, func(t *testing.T) Decision {
		return anEdit(t, func(d *Decision) {
			d.ReopenedBy = &ReopenedBy{ID: "d9", Was: &Answer{Text: "Tell Alex.", Says: "edited, 4 lines changed"}}
		})
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "> Tell Alex.", "your answer from before")
	})
}

// An item moved in one view is a pick in the next, so enter sends it.
func TestAMovedHardToUndoOrderIsSentFromAnotherView(t *testing.T) {
	d := anOrder(t, func(d *Decision) { d.Impact = "leaves-machine" })
	views := ownViews()
	m, _ := views[0].open(t, d)
	keysIn(m, "J")
	m, a := views[1].open(t, d)
	isDrawn(t, m, "› 1 Label the jars", "Send this order")
	keysIn(m, "enter")
	if got, ok := lastOf(a, "answer-send"); !ok || !slices.Equal(got.Order, []int{2, 1, 3}) {
		t.Errorf("sent %+v", got)
	}
}

// What was sent can be read before it's taken back.
func TestTheWholeTextShowsWhileItsOnItsWay(t *testing.T) {
	d := anEdit(t, state("ready"), func(d *Decision) {
		d.Holding, d.Answer = true, &Answer{Text: "Tell Alex.\n\n    Not Sam.", Says: "edited, 4 lines changed"}
	})
	m, _ := ownViews()[0].open(t, anEdit(t))
	var got []string
	for _, l := range m.(Model).readLines(d) {
		got = append(got, l.Text())
	}
	if all := strings.Join(got, "\n"); !strings.Contains(all, "Tell Alex.\n  \n      Not Sam.") {
		t.Errorf("reads:\n%s", all)
	}
}

// The docked pane shows what was saved, not what was typed and left.
func TestTheDockedPaneShowsTheAnswerSaved(t *testing.T) {
	d := anEdit(t)
	a := &acts{}
	s := snapshot()
	s.Decisions = []Decision{d}
	m := keysIn(opened(t, a, 24, s, d.ID), "e", "X", "esc", "a")
	got, _ := lastOf(a, "text")
	d.State, d.Answer = "ready", &Answer{Text: got.Text, Says: "as written", Kept: got.Kept}
	s.Decisions = []Decision{d}
	m = opened(t, a, 24, s, d.ID)
	if strings.Contains(view(m), "XOut") {
		t.Errorf("unsent text drawn as the answer:\n%s", view(m))
	}
	isDrawn(t, keysIn(m, "e"), "█Out of something?") // with the X under the cursor
}

// A saved answer with something else typed or moved since doesn't say the box
// is the answer, and what a kept is only a change once the user types in it.
func TestTheDockedPaneSaysWhatIsntSaved(t *testing.T) {
	a := &acts{}
	s := snapshot()
	d := anEdit(t, state("ready"), func(d *Decision) { d.Answer = &Answer{Text: note, Says: "as written", Kept: "MY REWRITE"} })
	s.Decisions = []Decision{d}
	m := keysIn(opened(t, a, 40, s, d.ID), "e")
	isDrawn(t, m, "Y REWRITE")
	m = keysIn(m, "esc")
	isDrawn(t, m, "✓ your answer", "Out of something?")
	if v := view(m); strings.Contains(v, "MY REWRITE") {
		t.Errorf("only looked at, it's drawn as the answer:\n%s", v)
	}
	m = keysIn(m, "e", "X", "esc")
	isDrawn(t, m, unsaved, "XMY REWRITE")
	if v := view(m); strings.Contains(v, "✓ your answer") {
		t.Errorf("both said:\n%s", v)
	}

	d = anOrder(t, state("ready"), func(d *Decision) {
		d.Answer = &Answer{Order: []int{1, 2, 3}, Text: "x", Says: "in the order suggested", Kept: "2,1,3"}
	})
	s.Decisions = []Decision{d}
	m = opened(t, a, 40, s, d.ID)
	isDrawn(t, m, "✓ your answer: in the order suggested")
	isDrawn(t, keysIn(m, "e"), unsaved, "1 Label the jars")
}

// a again on an answer that was a keeps what the first one kept.
func TestSendingClaudesTwiceKeepsYours(t *testing.T) {
	for _, d := range []Decision{
		anEdit(t, state("ready"), func(d *Decision) { d.Answer = &Answer{Text: note, Says: "as written", Kept: "MINE"} }),
		anOrder(t, state("ready"), func(d *Decision) { d.Answer = &Answer{Order: []int{1, 2, 3}, Text: "x", Says: "y", Kept: "2,1,3"} }),
	} {
		a, s := &acts{}, snapshot()
		s.Decisions = []Decision{d}
		keysIn(opened(t, a, 40, s, d.ID), "a")
		if got, ok := lastOf(a, "text"); !ok || got.Kept != d.Answer.Kept {
			t.Errorf("%s sent %+v", d.Kind, got)
		}
	}
}

func TestAReopenedHardToUndoOrderSaysToPick(t *testing.T) {
	inViews(t, func(t *testing.T) Decision {
		return anOrder(t, func(d *Decision) {
			d.Impact = "leaves-machine"
			d.ReopenedBy = &ReopenedBy{ID: "d9", Was: &Answer{Order: []int{2, 1, 3}, Text: "x", Says: "reordered, 1 item moved"}}
		})
	}, func(t *testing.T, m tea.Model, a *acts, v ownView) {
		isDrawn(t, m, "1 Label the jars", "picked or moved one")
	})
}

// However little room there is, and wherever the user is in the list, a hidden item
// has a sign that way, and the one the user is on is drawn.
func TestAHiddenItemAlwaysHasASign(t *testing.T) {
	items := []string{"Mugs", "Kettles", "Lamps", "Rugs", "Bowls", "Jugs", "Pans", "Trays", "Cups"}
	open := map[string]func(d Decision) tea.Model{
		"strip": func(d Decision) tea.Model { m, _ := ownViews()[0].open(t, d); return m },
		"tab":   func(d Decision) tea.Model { m, _ := ownViews()[1].open(t, d); return m },
		"docked": func(d Decision) tea.Model {
			s := snapshot()
			s.Decisions = []Decision{d}
			return opened(t, &acts{}, 30, s, d.ID)
		},
	}
	least := map[string]int{"strip": 2, "tab": 7, "docked": 5}
	up, down := regexp.MustCompile(`(?m)[▲↑] \d+ (↓ \d+ )?more`), regexp.MustCompile(`(?m)[▼↓] \d+ more`)
	for name, start := range open {
		for rows := least[name]; rows <= 26; rows++ {
			d := anOrder(t, func(d *Decision) { d.Items = items })
			m := stripStep(start(d), tea.WindowSizeMsg{Width: 80, Height: rows})
			at := 0
			for i, k := range strings.Split("0jjjjjjjjkkkkkkkk", "") {
				if i > 0 {
					m = keysIn(m, k)
					at += map[string]int{"j": 1, "k": -1}[k]
				}
				v, first, last := view(m), -1, -1
				for n, item := range items {
					if regexp.MustCompile(`\d:? ` + item).MatchString(v) {
						if first < 0 {
							first = n
						}
						last = n
					}
				}
				if first < 0 || at < first || at > last {
					t.Fatalf("%s, %d rows: on item %d, which isn't drawn:\n%s", name, rows, at+1, v)
				}
				if first > 0 && !up.MatchString(v) || last < len(items)-1 && !down.MatchString(v) {
					t.Fatalf("%s, %d rows, on item %d: items %d to %d and no sign of the rest:\n%s", name, rows, at+1, first+1, last+1, v)
				}
			}
		}
	}
}

// Once u puts one back, it's drawn in the rows the countdown had until InOut
// gives it more.
func TestAnOrderPutBackInFewerRowsSaysTheresMore(t *testing.T) {
	d := anOrder(t, func(d *Decision) {
		d.Items = append(d.Items, "Sweep up")
		d.TakenBack = &Answer{Order: []int{1, 2, 3, 4}, Text: "x", Says: "in the order suggested", Kept: "2,3,1,4"}
	})
	m, _ := ownViews()[0].open(t, d)
	mm := m.(Model)
	mm.status = "Put back d1. It hasn't been sent."
	m = stripStep(mm, tea.WindowSizeMsg{Width: 80, Height: 7})
	isDrawn(t, m, "1 Label the jars", "↓ ")
}

// The rows that say there's more aren't the item under them.
func TestAClickOnTheSignPicksNothing(t *testing.T) {
	d := anOrder(t, func(d *Decision) {
		d.Items = []string{"Mugs", "Kettles", "Lamps", "Rugs", "Bowls", "Jugs", "Pans", "Trays", "Cups"}
	})
	m, _ := ownViews()[1].open(t, d)
	m = keysIn(stripStep(m, tea.WindowSizeMsg{Width: 80, Height: 9}), "9")
	x, y := whereIs(t, m, "more line")
	before := view(m)
	if m = stripStep(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); view(m) != before {
		t.Errorf("it moved:\n%s\n%s", before, view(m))
	}
}

// Beside the details card the question is narrower than the strip, and the
// sign on an item's own row has to fit in that.
func TestTheSignFitsBesideTheCard(t *testing.T) {
	d := anOrder(t, func(d *Decision) {
		d.Items = nil
		for i := range 6 {
			d.Items = append(d.Items, fmt.Sprintf("Job %d %s", i+1, strings.Repeat("shelf ", 12)+"x"))
		}
	})
	m, _ := ownViews()[0].open(t, d)
	isDrawn(t, keysIn(stripStep(m, tea.WindowSizeMsg{Width: 170, Height: 3}), "4"), "↑ 3 ↓ 2 more")
}

func nineItems(t *testing.T, over ...func(*Decision)) Decision {
	return anOrder(t, append([]func(*Decision){func(d *Decision) {
		d.Items = []string{"Mugs", "Kettles", "Lamps", "Rugs", "Bowls", "Jugs", "Pans", "Trays", "Cups"}
		d.Title, d.Project = "Which of nine shelves gets its picture first", "Kettle"
		d.Checked = "I looked in the pictures folder: both kettles are there, and so are the mugs."
		d.Scenario = "Someone opens the shop and sees a grey box where the kettle should be, so they go to another shop."
		d.IfNothing = "The front page keeps its grey box."
	}}, over...)...)
}

func itemsDrawn(m tea.Model) (n int) {
	for _, item := range []string{"Mugs", "Kettles", "Lamps", "Rugs", "Bowls", "Jugs", "Pans", "Trays", "Cups"} {
		if regexp.MustCompile(`\d ` + item).MatchString(view(m)) {
			n++
		}
	}
	return n
}

// InOut at 80x24 gives the decisions tab 68 columns and 20 rows. An order gets
// them before the boxes above it do, and tab or m shows those.
func TestAnOrderHasTheRoomInTheTab(t *testing.T) {
	small := tea.WindowSizeMsg{Width: 68, Height: 20}
	for name, d := range map[string]Decision{
		"as asked": nineItems(t),
		"put back": nineItems(t, func(d *Decision) {
			d.TakenBack = &Answer{Order: []int{2, 1, 3, 4, 5, 6, 7, 8, 9}, Text: "x", Says: "y"}
		}),
		"unchecked": nineItems(t, func(d *Decision) { d.Clarity = "not-run" }),
		"flagged": nineItems(t, func(d *Decision) {
			d.Clarity, d.ClarityReason = "flagged", strings.Repeat("It doesn't say which shop this is about. ", 8)
		}),
	} {
		m, _ := ownViews()[1].open(t, d)
		m = stripStep(m, small)
		if n := itemsDrawn(m); n < orderShown {
			t.Errorf("%s: %d items as it opens:\n%s", name, n, view(m))
		}
		isDrawn(t, m, "▸ Kettle · Pantry", "▸ details", "› 1 ")
		for _, k := range strings.Split("jjjjjjjjkkkkkkkk", "") {
			if m = keysIn(m, k); itemsDrawn(m) < orderShown {
				t.Errorf("%s, after %s: %d items:\n%s", name, k, itemsDrawn(m), view(m))
			}
		}
		for _, k := range []string{"tab", "m"} {
			open := keysIn(m, k)
			isDrawn(t, open, "╭ PROJECT", "ORDER")
			if back := keysIn(open, k); view(back) != view(m) {
				t.Errorf("%s: %s twice isn't where it started:\n%s", name, k, view(back))
			}
		}
		x, y := whereIs(t, m, " tab ")
		isDrawn(t, stripStep(m, tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft}), "╭ PROJECT")
	}
	// With room for it all, the boxes stay, and other kinds keep theirs.
	m, _ := ownViews()[1].open(t, nineItems(t))
	isDrawn(t, stripStep(m, tea.WindowSizeMsg{Width: 120, Height: 45}), "╭ PROJECT", "ORDER", "9 Cups")
	m, _ = ownViews()[1].open(t, anEdit(t))
	if v := view(stripStep(m, small)); strings.Contains(v, "▸ details") {
		t.Errorf("an edit is folded:\n%s", v)
	}
}

// A click lands on the item under it with the boxes folded.
func TestAClickPicksTheItemUnderFoldedBoxes(t *testing.T) {
	m, _ := ownViews()[1].open(t, nineItems(t))
	m = clickWords(t, stripStep(m, tea.WindowSizeMsg{Width: 68, Height: 20}), "Bowls")
	isDrawn(t, m, "› 5 Bowls")
}

// j stops at the last row of the pane, so the next key isn't typed to Claude.
// tab, t and a click go to that box, and tab comes back.
func TestJStaysOutOfTheTalkBox(t *testing.T) {
	for _, d := range []Decision{nineItems(t), anEdit(t), mk(func(d *Decision) { d.Session = "s2" })} {
		s := snapshot()
		s.Decisions = []Decision{d}
		m := opened(t, &acts{}, 50, s, d.ID)
		for _, k := range []string{"j", "down"} {
			for range 12 {
				m = keysIn(m, k)
			}
			if isAskKey(m.(Model).dv.ring) {
				t.Fatalf("%s: %s went into the talk box", d.Kind, k)
			}
		}
		last := m.(Model).dv.ring
		talk := keysIn(m, "tab")
		if !isAskKey(talk.(Model).dv.ring) { // the first showed more
			talk = keysIn(talk, "tab")
		}
		if !isAskKey(talk.(Model).dv.ring) || !isAskKey(keysIn(m, "t").(Model).dv.ring) {
			t.Errorf("%s: tab or t doesn't go to the talk box", d.Kind)
		}
		if back := keysIn(talk, "tab").(Model); back.dv.ring != last || back.drafts[askKey(d)] != "" {
			t.Errorf("%s: tab back is on %q, not %q", d.Kind, back.dv.ring, last)
		}
	}
}

// Whether the boxes are folded is settled by the decision and the size, not by
// what the user is on, has moved or has open.
func TestTheBoxesStayAsTheyAreWhileYouSort(t *testing.T) {
	long := " with a good many more words, up to the edge"
	folds := map[bool]int{}
	for _, n := range []int{2, 4, 7} {
		for _, impact := range []string{"changes-outcome", "leaves-machine"} {
			for at := range 36 {
				short, height := at%3, 20+at/3
				d := nineItems(t, func(d *Decision) {
					d.Items, d.Impact = d.Items[:n], impact
					for i := range d.Items {
						if i%3 >= short {
							d.Items[i] += long
						}
					}
				})
				m, _ := ownViews()[1].open(t, d)
				m = stripStep(m, tea.WindowSizeMsg{Width: 68, Height: height})
				folded := func(m tea.Model) bool { return strings.Contains(view(m), "▸ details") }
				was := folded(m)
				folds[was]++
				for _, k := range strings.Fields("j j J J k K k j j j J K 1 J 2 x esc t w h y esc j") {
					if m = keysIn(m, k); folded(m) != was {
						t.Fatalf("%d items, %s, %d short, %d rows: %s changed it from folded %v:\n%s", n, impact, short, height, k, was, view(m))
					}
				}
			}
		}
	}
	if folds[true] == 0 || folds[false] == 0 {
		t.Errorf("only one of the two was tried: %v", folds)
	}
}

// A tab made smaller with an order open still shows five, and being told its
// size again leaves it scrolled as it was.
func TestAnOrderIsInViewAfterAResize(t *testing.T) {
	d := nineItems(t, func(d *Decision) {
		d.Clarity, d.ClarityReason = "flagged", strings.Repeat("It doesn't say which shop this is about. ", 16)
	})
	m, _ := ownViews()[1].open(t, d)
	small := tea.WindowSizeMsg{Width: 68, Height: 20}
	if m = stripStep(m, small); itemsDrawn(m) < orderShown {
		t.Errorf("%d items:\n%s", itemsDrawn(m), view(m))
	}
	m = stripStep(m, tea.MouseWheelMsg{X: 5, Y: 10, Button: tea.MouseWheelUp})
	if was := view(m); view(stripStep(m, small)) != was {
		t.Errorf("the same size again scrolled it")
	}
}

// Hidden on a bigger screen, m shows the details in one press on a small one.
func TestMShowsHiddenDetailsInOnePress(t *testing.T) {
	m, _ := ownViews()[1].open(t, nineItems(t))
	m = keysIn(stripStep(m, tea.WindowSizeMsg{Width: 120, Height: 45}), "m")
	m = stripStep(m, tea.WindowSizeMsg{Width: 68, Height: 20})
	isDrawn(t, keysIn(m, "m"), " ORDER ")
}
