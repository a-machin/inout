package kinds

import (
	"slices"
	"testing"
)

func TestAnEditIsSaidInAFewWords(t *testing.T) {
	const draft = "Add oat milk\n\nThe shop was out.\nBuy two."
	for _, c := range []struct{ text, want string }{
		{draft, "as written"},
		{"Add oat milk twice\n\nThe shop was out.\nBuy two.", "edited, 1 line changed"},
		{"Add oat milk\n\nThe shop was out.", "edited, 1 line changed"},
		{"Add oat milk\n\nThe shop was out.\nBuy two.\nAnd bread.\nAnd jam.", "edited, 2 lines changed"},
		{"Something else", "edited, 4 lines changed"},
	} {
		if got := SaysEdit(draft, c.text); got != c.want {
			t.Errorf("SaysEdit of %q = %q, want %q", c.text, got, c.want)
		}
	}
}

// The box has no tabs, so what comes back has spaces for them.
func TestALineLeftAloneKeepsItsTabs(t *testing.T) {
	const draft = "all:\n\tbake\n\tcool"
	if got := Edited(draft, "all:\r\n    bake\r\n    cool\r\n"); got != draft {
		t.Errorf("left alone it came back as %q", got)
	}
	if got, want := Edited(draft, "all:\n    bake\n    eat"), "all:\n\tbake\n\teat"; got != want {
		t.Errorf("Edited = %q, want %q", got, want)
	}
}

func TestMovedIsTheFewestItems(t *testing.T) {
	for _, c := range []struct{ order, want []int }{
		{[]int{1, 2, 3}, nil},
		{[]int{3, 1, 2}, []int{3}},
		{[]int{2, 3, 1}, []int{1}},
		{[]int{2, 1, 3}, []int{2}},
		{[]int{3, 2, 1}, []int{3, 2}},
	} {
		if got := Moved(c.order); !slices.Equal(got, c.want) {
			t.Errorf("Moved(%v) = %v, want %v", c.order, got, c.want)
		}
	}
}

func TestAnOrderReadsBackNumbered(t *testing.T) {
	got := OrderText([]string{"Milk", "Bread", "Jam"}, []int{3, 1, 2})
	if want := "1. Jam (moved, was 3)\n2. Milk\n3. Bread"; got != want {
		t.Errorf("OrderText = %q, want %q", got, want)
	}
	if got := SaysOrder([]int{3, 1, 2}); got != "reordered, 1 item moved" {
		t.Errorf("SaysOrder = %q", got)
	}
	if got := SaysOrder([]int{1, 2}); got != AsSuggested {
		t.Errorf("SaysOrder = %q", got)
	}
}

func TestAnOrderHasEachItemOnce(t *testing.T) {
	for _, c := range []struct {
		order []int
		want  bool
	}{{[]int{2, 1}, true}, {[]int{1, 1}, false}, {[]int{1}, false}, {[]int{1, 3}, false}, {nil, false}} {
		if got := IsOrder(c.order, 2); got != c.want {
			t.Errorf("IsOrder(%v) = %v", c.order, got)
		}
	}
}

func TestTabsSurviveAnEdit(t *testing.T) {
	for _, c := range []struct{ name, draft, text, want string }{
		{"the changed line keeps its tab", "all:\n\tbake", "all:\n    bake it", "all:\n\tbake it"},
		{"a tab inside it too", "oats\t2\tshelf", "oats    3    shelf", "oats\t3\tshelf"},
		{"spaces that were spaces stay", "a\n\tfoo\n    foo", "a\n    foo\n    foo", "a\n\tfoo\n    foo"},
		{"a new line follows a draft that indents with tabs", "all:\n\tbake", "all:\n    bake\n        cool", "all:\n\tbake\n\t\tcool"},
		{"a draft that indents with spaces does not get tabs", "a:\n    b\tc", "a:\n    b    c\n    d", "a:\n    b\tc\n    d"},
		{"one level less", "\t\tfoo", "    foo", "\tfoo"},
	} {
		if got := Edited(c.draft, c.text); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheFirstLineKeepsItsIndent(t *testing.T) {
	if got := Tidy("\n  \n    if x:\n        y  \n\n"); got != "    if x:\n        y" {
		t.Errorf("Tidy = %q", got)
	}
}

func TestAChangedLineGoesWithTheOneMostLikeIt(t *testing.T) {
	if got, want := Edited("k:\n\tbake\n  sp", "k:\n    warm up\n    bake it\n  sp"), "k:\n    warm up\n\tbake it\n  sp"; got != want {
		t.Errorf("Edited = %q, want %q", got, want)
	}
}
