package tools

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

const editJSON = `{
	"kind": "edit", "title": "The note on the pantry door", "impact": "easy-to-undo",
	"scenario": "Sam opens the pantry, finds no oats and doesn't know who to tell",
	"checked": "Read the old note, which names someone who has moved out",
	"ifNothing": "People go on telling someone who has moved out",
	"draft": "\n  \nOut of something?\n\n\tTell Sam.\n"
}`

const orderJSON = `{
	"kind": "order", "title": "Which jobs in the pantry go first", "impact": "changes-outcome",
	"scenario": "Sam has an hour on Sunday and gets through two of the three",
	"checked": "Timed each job last week: about half an hour each",
	"ifNothing": "The shelf that sags stays up over the jam",
	"items": ["Mend the shelf", " Label the jars ", "Throw out old flour"]
}`

func TestAnEditAndAnOrderAreAdded(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	h.ok("decisions_add", orderJSON)
	e, o := h.one("d1"), h.one("d2")
	eq(t, "draft", e.Draft, "Out of something?\n\n\tTell Sam.")
	eq(t, "items", strings.Join(o.Items, "|"), "Mend the shelf|Label the jars|Throw out old flour")
	eq(t, "options", len(e.Options)+len(o.Options), 0)
	eq(t, "waits for the person", e.State+" "+e.Section+" "+o.State+" "+o.Section, "open needs-you open needs-you")
}

func TestAnEditOrAnOrderIsRefusedSayingWhatToGive(t *testing.T) {
	edit, order := obj(t, editJSON), obj(t, orderJSON)
	items := func(n int, text string) []any {
		var out []any
		for i := range n {
			out = append(out, text+string(rune('a'+i)))
		}
		return out
	}
	for name, c := range map[string]struct {
		in   map[string]any
		want string
	}{
		"no draft":              {without(edit, "draft"), "an edit needs draft"},
		"blank draft":           {with(edit, "draft", " \n "), "an edit needs draft"},
		"draft that isn't text": {with(edit, "draft", 4), "an edit needs draft"},
		"too many lines":        {with(edit, "draft", strings.Repeat("a\n", 40)+"a"), "at most 40 lines"},
		"too long":              {with(edit, "draft", strings.Repeat("a", 4001)), "4000 characters"},
		"escape codes":          {with(edit, "draft", "a\x1b[31mb"), "plain text"},
		"no items":              {without(order, "items"), "an order needs items, 2 to 9"},
		"one item":              {with(order, "items", items(1, "")), "an order needs items, 2 to 9"},
		"ten items":             {with(order, "items", items(10, "")), "an order needs items, 2 to 9"},
		"blank item":            {with(order, "items", []any{"a", " "}), "item 2 has no text"},
		"long item":             {with(order, "items", items(2, strings.Repeat("a", 80))), "at most 80 characters"},
		"item of two lines":     {with(order, "items", []any{"a", "b\nc"}), "item 2 must be one line"},
		"the same item twice":   {with(order, "items", []any{"a", "a "}), "item 2 is there twice"},
		"options":               {with(edit, "options", []any{map[string]any{"label": "a"}}), "an edit has no options"},
		"recommendation":        {with(order, "recommendation", map[string]any{"option": 1, "reason": "b"}), "an order has none"},
		"as Claude's call":      {with(order, "section", "claudes-call"), "an order is always in needs-you"},
		"draft on a choice":     {with(obj(t, goodJSON), "draft", "a"), "draft is only for kind edit"},
		"items on an edit":      {with(edit, "items", items(2, "")), "items is only for kind order"},
	} {
		if got := validateAdd(c.in, nil); !strings.HasPrefix(got, "decisions_add refused: ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want it to say %q", name, got, c.want)
		}
	}
	if got := validateAdd(with(edit, "draft", strings.TrimSuffix(strings.Repeat("a\n", 40), "\n")), nil); got != "" {
		t.Errorf("40 lines refused: %s", got)
	}
	// With more than one thing missing, the draft is named among them.
	if got := validateAdd(without(without(edit, "draft"), "checked"), nil); !strings.Contains(got, "needs draft") || !strings.Contains(got, "checked is required") {
		t.Errorf("both missing: %q", got)
	}
}

func TestAnEditComesBackWholeAndSaysIfItChanged(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	// The box shows a tab as spaces.
	d, _ := paneAnswer(t, h, "d1", PaneInput{Text: "Out of something?\n\n    Tell Sam."})
	eq(t, "left alone", d.Answer.Says+"|"+d.Answer.Text, "as written|Out of something?\n\n\tTell Sam.")
	got := h.ok("decisions_get", `{"id":"d1"}`)
	if !strings.Contains(got, "Chosen: as written.") || strings.Count(got, "Tell Sam") != 1 {
		t.Errorf("as written, Claude reads:\n%s", got)
	}

	d, _ = paneAnswer(t, h, "d1", PaneInput{Text: "Out of something?\n\nTell Alex."})
	eq(t, "edited", d.Answer.Says, "edited, 1 line changed")
	got = h.ok("decisions_get", `{"id":"d1"}`)
	if !strings.Contains(got, "Chosen: edited, 1 line changed. Use this text, not your draft:\nOut of something?\n\nTell Alex.\n") || strings.Count(got, "Tell Alex") != 1 {
		t.Errorf("edited, Claude reads:\n%s", got)
	}
	if _, _, err := Answer(h.st, "d1", PaneInput{Text: " \n"}, nil); err == nil {
		t.Error("an empty text was taken")
	}
}

func TestAnOrderComesBackNumberedWithWhatMoved(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", orderJSON)
	d, _ := paneAnswer(t, h, "d1", PaneInput{Order: []int{3, 1, 2}})
	eq(t, "says", d.Answer.Says, "reordered, 1 item moved")
	if !slices.Equal(d.Answer.Order, []int{3, 1, 2}) {
		t.Errorf("order %v", d.Answer.Order)
	}
	got := h.ok("decisions_get", `{"id":"d1"}`)
	if !strings.Contains(got, "Chosen: reordered, 1 item moved.\n1. Throw out old flour (moved, was 3)\n2. Mend the shelf\n3. Label the jars\n") {
		t.Errorf("Claude reads:\n%s", got)
	}
	d, _ = paneAnswer(t, h, "d1", PaneInput{Order: []int{1, 2, 3}})
	eq(t, "unchanged", d.Answer.Says, "in the order suggested")
	for _, bad := range [][]int{{1, 2}, {1, 1, 2}, {1, 2, 4}} {
		if _, _, err := Answer(h.st, "d1", PaneInput{Order: bad}, nil); err == nil {
			t.Errorf("order %v was taken", bad)
		}
	}
}

// Something said in chat is as good as the box.
func TestAnEditAnsweredInChat(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	h.ok("decisions_answer", `{"id":"d1","text":"As written","quote":"yes that's fine"}`)
	eq(t, "says", h.one("d1").Answer.Says, "as written")
	eq(t, "text", h.one("d1").Answer.Text, "Out of something?\n\n\tTell Sam.")
}

func TestAnEditOrAnOrderTakesNoOptionsLater(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	if got := h.denied("decisions_update", `{"id":"d1","summary":"More","addOptions":[{"label":"a","changes":"b"}]}`); !strings.Contains(got, "supersedes d1") {
		t.Errorf("refusal %q doesn't say how to change the draft", got)
	}
	if got := h.denied("decisions_update", `{"id":"d1","summary":"More","section":"claudes-call"}`); !strings.Contains(got, "always in needs-you") {
		t.Errorf("refusal %q", got)
	}
}

// At any step the person does these: Claude has no pick to go ahead with.
func TestAnEditIsNeverTakenAsClaudesCall(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	if err := h.steps.SetProject("pantry", 4); err != nil {
		t.Fatal(err)
	}
	h.ok("decisions_add", editJSON)
	h.ok("decisions_add", orderJSON)
	eq(t, "checks", len(h.checks), 0)
	for _, d := range []*store.Decision{h.one("d1"), h.one("d2")} {
		eq(t, d.ID, d.State+" "+d.Section, "open needs-you")
	}
}

func TestAnOrderAnsweredInChatIsTheItemsInOrder(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", orderJSON)
	if got := h.denied("decisions_answer", `{"id":"d1","text":"flour first","quote":"flour first"}`); !strings.Contains(got, "one a line") {
		t.Errorf("refusal %q", got)
	}
	h.ok("decisions_answer", `{"id":"d1","text":"1. throw out old flour\n2. Mend the shelf\n- Label the jars","quote":"flour, shelf, jars"}`)
	if a := h.one("d1").Answer; !slices.Equal(a.Order, []int{3, 1, 2}) {
		t.Errorf("answer %+v", a)
	}
}

// What the person had typed and didn't send is theirs, for u.
func TestWhatWasNotSentIsKeptButNotShownToClaude(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	d, _ := paneAnswer(t, h, "d1", PaneInput{Text: h.one("d1").Draft, Kept: "MY REWRITE"})
	eq(t, "kept", d.Answer.Kept, "MY REWRITE")
	if got := h.ok("decisions_get", `{"id":"d1"}`); strings.Contains(got, "MY REWRITE") {
		t.Errorf("Claude reads it:\n%s", got)
	}
	if _, _, err := TakeBack(h.st, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := h.ok("decisions_get", `{"id":"d1"}`); strings.Contains(got, "MY REWRITE") {
		t.Errorf("taken back, Claude reads it:\n%s", got)
	}
}

func TestWhatWasNotSentIsNotInTheHistory(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", editJSON)
	paneAnswer(t, h, "d1", PaneInput{Text: h.one("d1").Draft, Kept: "MY REWRITE"})
	h.ok("decisions_update", `{"id":"d1","summary":"The shop shuts early","problem":"The note names someone who moved out, and the shop shuts early"}`)
	if got := h.ok("decisions_get", `{"id":"d1","history":true}`); !strings.Contains(got, `"before"`) || strings.Contains(got, "MY REWRITE") {
		t.Errorf("Claude reads:\n%s", got)
	}
}
