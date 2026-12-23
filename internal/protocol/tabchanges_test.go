package protocol

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// overTheWire is m as the other end reads it.
func overTheWire(t *testing.T, m Message) (Message, int) {
	t.Helper()
	var b bytes.Buffer
	if err := NewEncoder(&b).Send(m); err != nil {
		t.Fatal(err)
	}
	size := b.Len()
	got, err := NewDecoder(&b).Next()
	if err != nil {
		t.Fatal(err)
	}
	return got, size
}

func threeTabs() Message {
	return Message{Type: TypeTabs, Project: "p1", Asked: 1,
		Tabs:     []TabInfo{{ID: "a", Name: "A"}, {ID: "b", Name: "B", Tool: "Bash", Prompts: []int{1}}, {ID: "c", Name: "C"}},
		Projects: []ProjectInfo{{ID: "p1", Name: "One"}},
		Topbar:   []Decoration{{Plugin: "x", Text: "hi"}}}
}

func TestTabChangesComeOutAsTheWholeList(t *testing.T) {
	steps := []struct {
		what   string
		change func(*Message)
		sent   int // tabs in what is sent
		part   bool
	}{
		{"the first list", func(*Message) {}, 3, false},
		{"nothing", func(*Message) {}, 0, true},
		{"a tab, with a field gone", func(m *Message) { m.Tabs[1].Tool, m.Tabs[1].Prompts = "", nil }, 1, true},
		{"the project the window is in", func(m *Message) { m.Project, m.Asked = "", 2 }, 0, true},
		{"a project", func(m *Message) { m.Projects = []ProjectInfo{{ID: "p1", Name: "One", Working: 1}} }, 0, true},
		{"the top bar", func(m *Message) { m.Topbar = []Decoration{{Plugin: "x", Text: "ho"}} }, 0, true},
		{"the top bar emptied", func(m *Message) { m.Topbar = nil }, 3, false},
		{"the last project gone", func(m *Message) { m.Projects = nil }, 3, false},
		{"two tabs swapped", func(m *Message) { m.Tabs[0], m.Tabs[1] = m.Tabs[1], m.Tabs[0] }, 3, false},
		{"a tab closed", func(m *Message) { m.Tabs = m.Tabs[:2] }, 2, false},
		{"a tab opened", func(m *Message) { m.Tabs = append(m.Tabs, TabInfo{ID: "d"}) }, 3, false},
		{"no tabs", func(m *Message) { m.Tabs = nil }, 0, false},
		{"still none", func(*Message) {}, 0, true},
	}
	var out TabChanges
	var in TabLists
	now := threeTabs()
	for _, s := range steps {
		now.Tabs = append([]TabInfo(nil), now.Tabs...)
		s.change(&now)
		sent := out.Next(now)
		if len(sent.Tabs) != s.sent || sent.Changes != s.part {
			t.Errorf("%s: sent %d tabs, changes only %v; want %d, %v", s.what, len(sent.Tabs), sent.Changes, s.sent, s.part)
		}
		got, _ := overTheWire(t, sent)
		if whole := in.Whole(got); !reflect.DeepEqual(whole, now) {
			t.Errorf("%s: the window has\n%+v\nwant\n%+v", s.what, whole, now)
		}
	}
}

// A list a window has been given is its own: the next one doesn't change it.
func TestTabChangesLeaveEarlierListsAlone(t *testing.T) {
	var out TabChanges
	var in TabLists
	first := in.Whole(out.Next(threeTabs()))
	next := threeTabs()
	next.Tabs[0].Name = "new"
	second := in.Whole(out.Next(next))
	second.Tabs[2].Name = "the window's own"
	third := in.Whole(out.Next(next))
	if first.Tabs[0].Name != "A" || second.Tabs[0].Name != "new" || third.Tabs[2].Name != "C" {
		t.Errorf("lists share their tabs: %q %q %q", first.Tabs[0].Name, second.Tabs[0].Name, third.Tabs[2].Name)
	}
}

func TestTabChangesForgottenSendsTheWholeList(t *testing.T) {
	var out TabChanges
	out.Next(threeTabs())
	out.Forget()
	if m := out.Next(threeTabs()); m.Changes || len(m.Tabs) != 3 {
		t.Errorf("sent %d tabs, changes only %v", len(m.Tabs), m.Changes)
	}
}

func TestOtherMessagesPassThroughTabLists(t *testing.T) {
	var in TabLists
	m := Message{Type: TypeScreen, Tab: "a"}
	if got := in.Whole(m); !reflect.DeepEqual(got, m) {
		t.Errorf("got %+v", got)
	}
}

func TestChangesIsLeftOutOfAWholeList(t *testing.T) {
	b, _ := json.Marshal(threeTabs())
	if bytes.Contains(b, []byte("changes")) {
		t.Errorf("a whole list says %s", b)
	}
}
