package check

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// many is n decisions about different things, and what they are listed as.
func many(n int) (all []*store.Decision, open []Answered) {
	things := strings.Fields("invoice calendar webhook avatar backup printer badge survey transcript payroll")
	for i := 1; i <= n; i++ {
		d := &store.Decision{ID: fmt.Sprintf("d%d", i), Number: i, Title: fmt.Sprintf("Where the %s number %d goes", things[i%len(things)], i),
			Scenario: fmt.Sprintf("Sam opens the %s page and part%d is missing", things[i%len(things)], i)}
		all, open = append(all, d), append(open, Answered{ID: d.ID, Title: d.Title})
	}
	return all, open
}

func TestClosestKeepsWhatItMayRepeat(t *testing.T) {
	all, open := many(200)
	put := func(i int, title, scenario string) {
		all[i].Title, all[i].Scenario, open[i].Title = title, scenario, title
	}
	// The same thing told in other words, and one that shares only its title.
	put(40, "How long a password reset link lasts", "A member opens the reset email the next morning and the link has expired")
	put(150, "Expired reset links", "Nothing in common here")
	d := &store.Decision{ID: "d999", Title: "When reset links expire", Scenario: "Mia asks for a password reset at night, and by morning the link in the email no longer works"}
	answered, near := Closest(d, all, open[:100], open[100:])
	has := func(list []Answered, id string) bool {
		for _, a := range list {
			if a.ID == id {
				return true
			}
		}
		return false
	}
	if !has(answered, "d41") || !has(near, "d151") {
		t.Errorf("a likely repeat is left out: %v, %v", answered, near)
	}
	if n := len(answered) + len(near); n > closestByAbout+closestByTitle {
		t.Errorf("%d are listed", n)
	}
	for i := 1; i < len(near); i++ {
		if near[i-1].ID > near[i].ID { // all have three digits
			t.Errorf("out of order: %v", near)
		}
	}
}

func TestClosestLeavesAShortListAlone(t *testing.T) {
	all, open := many(closestByAbout)
	answered, near := Closest(&store.Decision{Title: "Something else entirely"}, all, open[:5], open[5:])
	if len(answered) != 5 || len(near) != closestByAbout-5 {
		t.Errorf("%d and %d are listed", len(answered), len(near))
	}
}

func TestWordsOf(t *testing.T) {
	got := wordsOf("Whether restarting the Files keeps them, and uses it")
	for _, w := range []string{"restart", "file", "keep"} {
		if !got[w] {
			t.Errorf("no %q in %v", w, got)
		}
	}
	if got["the"] || got["whether"] || got["them"] {
		t.Errorf("plain words kept: %v", got)
	}
}
