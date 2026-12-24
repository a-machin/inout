package settings

import (
	"slices"
	"testing"
)

var findable = []Entry{
	{Name: "theme", Label: "Theme", About: "The window's colours.", Find: "dark light appearance", Choices: []string{"Nord"}},
	{Name: "frames", Label: "Boxes round things", About: "Which parts have a line round them.", Find: "border", Choices: []string{"focused", "all"}},
	{Name: "notify", Label: "Desktop notifications", About: "Tells you about a session.", Find: "ping alert"},
	{Name: "notifications.sound", Label: "Notification sound", About: "One of the Mac's own sounds.", Find: "beep ping", Choices: []string{"Frog", "Glass"}},
	{Name: "sleepAfterHours", Label: "Put idle sessions to sleep", About: "Frees memory. The colour stays.", Find: "sleep after"},
	{Name: "scrollLines", Label: "Lines the wheel moves", About: "How far one turn goes."},
	{Name: "improvements.excerpts", Label: "Customise what's read", About: "Whether it reads what you typed."},
}

func find(query string) []string {
	var out []string
	for _, i := range NewFinder(findable).Find(query) {
		out = append(out, findable[i].Name)
	}
	return out
}

func TestFind(t *testing.T) {
	for _, c := range []struct {
		what, query string
		want        []string
	}{
		{"its label", "boxes", []string{"frames"}},
		{"the start of a word", "noti", []string{"notify", "notifications.sound"}},
		{"any case", "THEME", []string{"theme"}},
		{"another word for it", "ping", []string{"notify", "notifications.sound"}},
		{"a choice", "frog", []string{"notifications.sound"}},
		{"its name in the file", "sleepAfterHours", []string{"sleepAfterHours"}},
		{"its name in the file, dotted", "notifications.sound", []string{"notifications.sound"}},
		{"the start of its name in the file", "scrollL", []string{"scrollLines"}},
		{"two words in any order", "sound notification", []string{"notifications.sound"}},
		{"US spelling", "color", []string{"theme", "sleepAfterHours"}},
		{"UK spelling", "colour", []string{"theme", "sleepAfterHours"}},
		{"half a word with a u in it", "colou", []string{"theme", "sleepAfterHours"}},
		{"-ize", "customize", []string{"improvements.excerpts"}},
		{"a slip", "notfications", []string{"notify", "notifications.sound"}},
		{"most of the words", "make the wheel go faster", []string{"scrollLines"}},
		{"nothing like it", "xylophone", nil},
	} {
		if got := find(c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q finds %v, want %v", c.what, c.query, got, c.want)
		}
	}
}

// Nothing typed isn't a search: the caller shows its own order.
func TestFindNothingTyped(t *testing.T) {
	if got := find("  "); got != nil {
		t.Errorf("found %v", got)
	}
}

func TestFindPutsTheNameBeforeTheSentence(t *testing.T) {
	entries := []Entry{
		{Name: "a", Label: "Something else", About: "Not to do with sleep."},
		{Name: "b", Label: "Sleep"},
	}
	if got := NewFinder(entries).Find("sleep"); !slices.Equal(got, []int{1, 0}) {
		t.Errorf("found %v, want the one called that first", got)
	}
}

// A shortcut called the same as a setting comes after it.
func TestFindPutsLastAfterItsEqual(t *testing.T) {
	entries := []Entry{{Name: "a", Label: "Sleep", Last: true}, {Name: "b", Label: "Sleep"}, {Name: "c", Label: "Other", About: "Sleep."}}
	if got := NewFinder(entries).Find("sleep"); !slices.Equal(got, []int{1, 0, 2}) {
		t.Errorf("found %v", got)
	}
}

// Every setting there is comes first or near it for its own label, and for
// its name in the file.
func TestEverySettingIsFound(t *testing.T) {
	var all []Entry
	for _, s := range append(List(), ProjectList()...) {
		if !slices.ContainsFunc(all, func(e Entry) bool { return e.Name == s.Name }) {
			all = append(all, s.Entry())
		}
	}
	f := NewFinder(all)
	for i, e := range all {
		for _, typed := range []string{e.Label, e.Name} {
			if at := slices.Index(f.Find(typed), i); at < 0 || at > 2 {
				t.Errorf("typing %q has %s at %d", typed, e.Name, at)
			}
		}
	}
}
