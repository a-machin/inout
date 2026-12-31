package server

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

const threeThings = "good! but\n1. the map jumps\n2. fewer colours\n3. where did search go"

// pointsTab is a tab whose Claude can be sent hooks, with token use high unless
// low.
func pointsTab(t *testing.T, low bool) (srv *Server, hook func(e claude.Event) string, lists func() []protocol.PointList) {
	t.Helper()
	srv, tab, _, _ := hookTab(t)
	srv.spend.Set(spend.High)
	if low {
		srv.spend.Set(spend.Low)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	hook = func(e claude.Event) string {
		e.SessionID = "s1"
		return hookReply(t, srv, id, pid, e).Context
	}
	return srv, hook, func() []protocol.PointList { return srv.tabs.Get(id).Record.Points }
}

func hisPrompt(text string) claude.Event { return claude.Event{Name: "UserPromptSubmit", Prompt: text} }

func itsReply(text string) claude.Event { return claude.Event{Name: "Stop", Reply: text} }

// statesOf is l's states, "-" for none and "x" for one dismissed.
func statesOf(l protocol.PointList) string {
	var out []string
	for _, p := range l.Points {
		switch {
		case p.Gone:
			out = append(out, "x")
		case p.State == "":
			out = append(out, "-")
		default:
			out = append(out, p.State)
		}
	}
	return strings.Join(out, " ")
}

// Taking the secrets out of a long one could take longer than the hook waits.
func TestPointsLeaveAVeryLongMessageAlone(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	if note := hook(hisPrompt(threeThings + "\n\n" + strings.Repeat("and more of the log\n", pointsRead/20+1))); note != "" || len(lists()) != 0 {
		t.Errorf("%q, %d lists", note, len(lists()))
	}
	long := strings.Replace(threeThings, "\n", " "+strings.Repeat("a word ", 1000)+"\n", 1)
	if note := hook(hisPrompt(long)); note == "" || len(lists()) != 1 {
		t.Errorf("one of %d characters: %q, %d lists", len(long), note, len(lists()))
	}
}

// It may have had numbers of its own, so bare ones in the reply can be about it.
func TestPointsAreNotTickedByTheReplyToAVeryLongMessage(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(hisPrompt("1. the header\n2. the footer\n3. the logo\n\n" + strings.Repeat("and more of the log\n", pointsRead/20+1)))
	hook(itsReply("1. Done"))
	if got := listsOf(lists()); got != "A* - - -" {
		t.Fatalf("after bare numbers: %q", got)
	}
	hook(itsReply("Point A1: done"))
	if got := listsOf(lists()); got != "A* done - -" {
		t.Errorf("after one by name: %q", got)
	}
}

// While a slow reply is read, no tool's hook waits for it, and a message of the
// user's counts from when it came: what the session raises after that is new.
func TestPointsWaitForNoMoreThanTheyNeed(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	hook(hisPrompt(threeThings))
	now := time.Now().Add(time.Hour)
	srv.mu.Lock()
	srv.clock = func() time.Time { return now }
	srv.mu.Unlock()
	done := srv.tabs.onePointsEvent(id) // as while a reply is read
	free := make(chan struct{})
	go func() { defer close(free); srv.points(id, claude.Event{Name: "PreToolUse"}, false) }()
	select {
	case <-free:
	case <-time.After(5 * time.Second):
		t.Error("a tool's hook waited")
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		srv.points(id, hisPrompt("1. the header\n2. the footer\n3. the logo"), false)
	}()
	noted := func() bool { return srv.tabs.Get(id).Record.Claude.UserPromptAt.Equal(now) }
	for range 300 {
		if noted() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !noted() {
		t.Error("the user's message wasn't noted until the reply had been read")
	}
	if n := len(lists()); n != 1 {
		t.Errorf("%d lists before the reply had been read, want 1", n)
	}
	done()
	<-read
	if n := len(lists()); n != 2 {
		t.Errorf("%d lists after it, want 2", n)
	}
}

func TestPointsAreTickedOffByTheReply(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	note := hook(hisPrompt(threeThings))
	if !strings.Contains(note, "the 3 points") || strings.Contains(note, "the map jumps") {
		t.Errorf("the note is %q", note)
	}
	if len(note) > 400 {
		t.Errorf("the note is %d characters, over 100 tokens", len(note))
	}
	hook(claude.Event{Name: "Stop", Running: 1, Reply: "1. Done - it stays put\n2. Disagree - four is the fewest"})
	if l := lists()[0]; l.Ended || !l.Current || !l.Asked || l.Message != threeThings {
		t.Fatalf("with work in the background: %+v", l)
	}
	hook(itsReply("All finished."))
	if l := lists()[0]; !l.Ended || statesOf(l) != "done disagreed -" || l.Points[1].Said != "Disagree - four is the fewest" {
		t.Fatalf("after the reply: %+v", l)
	}
	// Their next message: a numbered list in the reply to it is about something else.
	if note := hook(hisPrompt("ok, carry on")); note != "" {
		t.Errorf("a message with no list got %q", note)
	}
	hook(itsReply("1. Done\n2. Done\n3. Done"))
	if l := lists()[0]; l.Current || statesOf(l) != "done disagreed -" {
		t.Fatalf("after a later reply: %+v", l)
	}
	hook(itsReply("Point A3: answered - it's in the menu"))
	if l := lists(); len(l) != 0 {
		t.Fatalf("all settled and still there: %+v", l)
	}
}

func TestPointsAllSettledGoWithTheNextMessage(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(hisPrompt("and be quick")) // sent while it's still answering
	hook(itsReply("1. Done\n2. Done\n3. Done"))
	if l := lists(); len(l) != 1 || statesOf(l[0]) != "done done done" {
		t.Fatalf("after the reply: %+v", l)
	}
	hook(hisPrompt("thanks"))
	if l := lists(); len(l) != 0 {
		t.Fatalf("still there: %+v", l)
	}
}

// Anything between their message and a reply that could make its numbers mean
// something else leaves only answers that name their point.
func TestPointsAreNeverTickedByAnotherList(t *testing.T) {
	const theirs = "Then:\n1. run the tests\n2. push\n3. tell Sam"
	for name, between := range map[string][]claude.Event{
		"an agent's message":  {itsReply("On it."), {Name: "UserPromptSubmit", Prompt: "/x " + theirs}},
		"one part way":        {{Name: "UserPromptSubmit", Prompt: "<task-notification>" + theirs}},
		"work running behind": {{Name: "Stop", Running: 1}, hisPrompt("now run the tests, push and tell Sam")},
		"esc":                 {{Name: "Interrupt"}, hisPrompt("never mind, tell Sam")},
		"a failed request":    {{Name: "StopFailure"}},
		"/clear":              {{Name: "SessionStart", Source: "clear"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, hook, lists := pointsTab(t, false)
			hook(hisPrompt(threeThings))
			for _, e := range between {
				hook(e)
			}
			hook(itsReply("1. Done\n2. Done\n3. Done"))
			if l := lists(); len(l) != 1 || statesOf(l[0]) != "- - -" {
				t.Fatalf("ticked: %+v", l)
			}
			hook(itsReply("Point A2: done"))
			if l := lists(); statesOf(l[0]) != "- done -" {
				t.Fatalf("not ticked by name: %+v", l)
			}
		})
	}
}

func TestPointsOfTwoMessagesAtOnce(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	note := hook(hisPrompt("1. the header\n2. the footer\n3. the logo"))
	if !strings.Contains(note, `"Point B2: done - why"`) {
		t.Errorf("the second isn't told to name its points: %q", note)
	}
	hook(itsReply("1. Done\n2. Done\n\nPoint B1: done\nPoint A3: done"))
	if l := lists(); len(l) != 2 || statesOf(l[0]) != "- - done" || statesOf(l[1]) != "done - -" {
		t.Fatalf("%+v", l)
	}
}

// A late answer goes to the list it names, however many have been sent since.
func TestPointsLateAnswersGoToTheirOwnList(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(itsReply("1. Done\n2. Doing\n3. Done"))
	hook(hisPrompt("1. the header\n2. the footer\n3. the logo"))
	hook(itsReply("Point A2: done\n\n1. Done"))
	if l := lists(); len(l) != 1 || l[0].Tag != "B" || statesOf(l[0]) != "done - -" {
		t.Fatalf("%+v", l)
	}
}

// With the first list's turn still going, no later list is asked for bare
// numbers, whatever came between.
func TestPointsBareNumbersAreOnlyTheFirstLists(t *testing.T) {
	for name, between := range map[string]string{"another list": "- the logo\n- the photo\n- the title", "an agent's": "/x"} {
		_, hook, lists := pointsTab(t, false)
		hook(hisPrompt(threeThings))
		hook(hisPrompt(between))
		hook(hisPrompt("1. the header\n2. the footer\n3. the logo"))
		hook(itsReply("2. Done"))
		l := lists()
		if got := statesOf(l[len(l)-1]); got != "- - -" {
			t.Errorf("%s: the last list is %s", name, got)
		}
	}
	// A message with no list part way through leaves the list their last one.
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(hisPrompt("/x"))
	hook(hisPrompt("and hurry up"))
	if l := lists(); !l[0].Current {
		t.Errorf("no longer their last: %+v", l[0])
	}
}

func TestPointsBareNumbersCountInTheFirstReplyOnly(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(claude.Event{Name: "Stop", Running: 1, Reply: "Looking now."})
	hook(itsReply("1. Done\n2. Done\n3. Done"))
	if l := lists()[0]; statesOf(l) != "- - -" {
		t.Errorf("%+v", l)
	}
}

// An agent's list being answered, or one of theirs they have dismissed, is as able to
// be mistaken for a new one as a list that's still kept.
func TestPointsSentDuringAnotherTurnAreNamed(t *testing.T) {
	for name, before := range map[string]func(srv *Server, hook func(claude.Event) string, lists func() []protocol.PointList){
		"an agent's": func(_ *Server, hook func(claude.Event) string, _ func() []protocol.PointList) {
			hook(hisPrompt("/x 1. test 2. push 3. tell Sam"))
		},
		"dismissed": func(srv *Server, hook func(claude.Event) string, lists func() []protocol.PointList) {
			hook(hisPrompt(threeThings))
			srv.tabs.dismissPoint(srv.tabs.List()[0].Record.ID, lists()[0].ID, 0)
		},
	} {
		srv, hook, lists := pointsTab(t, false)
		before(srv, hook, lists)
		hook(hisPrompt("1. the header\n2. the footer\n3. the logo"))
		hook(itsReply("2. Done"))
		if l := lists(); len(l) != 1 || statesOf(l[0]) != "- - -" {
			t.Errorf("%s: %+v", name, l)
		}
	}
}

func TestPointsLettersInUseAreSkipped(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	hook(hisPrompt(threeThings))
	hook(itsReply("nothing yet"))
	srv.tabs.update(id, func(r *store.TabRecord) bool { r.PointsMade = 26; return true })
	hook(hisPrompt(threeThings))
	if l := lists(); len(l) != 2 || l[0].Tag != "A" || l[1].Tag != "B" {
		t.Fatalf("%+v", l)
	}
}

func TestPointsOnLowTokenUseAddNothing(t *testing.T) {
	_, hook, lists := pointsTab(t, true)
	if note := hook(hisPrompt(threeThings)); note != "" {
		t.Errorf("on low the session was told %q", note)
	}
	hook(itsReply("2. Done"))
	if l := lists(); len(l) != 1 || l[0].Asked || statesOf(l[0]) != "- done -" {
		t.Fatalf("on low: %+v", l)
	}
}

func TestPointsAreOnlyHisOwn(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	srv.tabs.typedFor(id, "yes")
	srv.tabs.typedFor(id, threeThings)
	for _, text := range []string{threeThings, "/plan " + threeThings, "<task-notification>\n" + threeThings} {
		if note := hook(hisPrompt(text)); note != "" || len(lists()) != 0 {
			t.Errorf("%.20q made a list", text)
		}
	}
	const brief = "Build it:\n- one\n- two\n- three"
	srv.tabs.update(id, func(r *store.TabRecord) bool {
		r.OpenedBy, r.Argv = &store.Opener{Tab: "main"}, []string{"claude", brief}
		return true
	})
	if hook(hisPrompt(brief)); len(lists()) != 0 {
		t.Error("the brief an agent started it with made a list")
	}
	// What's typed goes without the codes that end a paste, and is known without them.
	srv.tabs.typedFor(id, "Look:\x1b[201~\n"+threeThings)
	if hook(hisPrompt("Look:\n" + threeThings)); len(lists()) != 0 {
		t.Error("an agent's text with a code in it made a list")
	}
	// The same words from the user do, and so does a message with "yes" in it.
	if hook(hisPrompt("yes, and " + threeThings)); len(lists()) != 1 {
		t.Error("their own message made no list")
	}
}

func TestPointsDismissed(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	hook(hisPrompt(threeThings))
	hook(itsReply("1. Done"))
	hook(hisPrompt("- the header\n- the footer\n- the logo"))
	l := lists()
	if len(l) != 2 || l[0].Current || !l[1].Current {
		t.Fatalf("two lists: %+v", l)
	}
	was := l[0].Points[1].Gone
	srv.tabs.dismissPoint(id, l[0].ID, 2)
	if got := lists(); statesOf(got[0]) != "done x -" || l[0].Points[1].Gone != was {
		t.Fatalf("one dismissed: %+v", got)
	}
	srv.tabs.dismissPoint(id, l[0].ID, 3)
	if got := lists(); len(got) != 1 || got[0].ID != l[1].ID {
		t.Fatalf("its last dismissed: %+v", got)
	}
	srv.tabs.dismissPoint(id, l[1].ID, 0)
	if got := lists(); len(got) != 0 {
		t.Fatalf("a whole list dismissed: %+v", got)
	}
}

// Taking the secrets out of a long reply takes long enough to be felt in every
// tab, if they all wait for it.
func TestPointsHoldNoTabUpWhileSecretsAreTakenOut(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	cleaned := 0
	srv.beforeClean = func() {
		cleaned++
		free := make(chan struct{})
		go func() {
			defer close(free)
			// What a window asks for, of this tab too.
			srv.tabs.Get(id)
			srv.tabs.listedRecord(id)
			srv.tabs.typedFor(id, "a key")
			srv.tabs.dismissPoint(id, "no such list", 1)
		}()
		select {
		case <-free:
		case <-time.After(5 * time.Second):
			t.Error("the tabs were held up")
		}
	}
	hook(hisPrompt(threeThings))
	if cleaned == 0 {
		t.Error("nothing was taken out of the message, so this shows nothing about it")
	}
	cleaned = 0
	hook(itsReply("1. Done\n2. Doing\n3. Done"))
	if l := lists(); cleaned != 3 || len(l) != 1 || statesOf(l[0]) != "done doing done" {
		t.Errorf("%d answers cleaned: %+v", cleaned, l)
	}
}

// whileCleaning has more happen while the first text after it is having its
// secrets taken out, and gives back a wait for all of it. What more does goes on
// beside that text for as long as it can, as another hook's would.
func whileCleaning(t *testing.T, srv *Server, more func()) (wait func()) {
	t.Helper()
	first, all := true, make(chan struct{})
	var mu sync.Mutex
	srv.beforeClean = func() {
		mu.Lock()
		was := first
		first = false
		mu.Unlock()
		if !was {
			return
		}
		go func() { defer close(all); more() }()
		select {
		case <-all:
		case <-time.After(100 * time.Millisecond): // it waits for this one
		}
	}
	return func() {
		t.Helper()
		select {
		case <-all:
		case <-time.After(10 * time.Second):
			t.Fatal("what came meanwhile never ended, or never began")
		}
	}
}

// While a reply is read more can happen. Each answer still goes to the list it
// was about, and undoes nothing that came meanwhile.
func TestPointsThatChangeWhileAReplyIsRead(t *testing.T) {
	event := func(e claude.Event) func(*Server, string, []protocol.PointList) {
		return func(srv *Server, id string, _ []protocol.PointList) { srv.points(id, e, false) }
	}
	for _, c := range []struct {
		name      string
		meanwhile func(srv *Server, id string, lists []protocol.PointList)
		want      string // "*" for the list of the user's last message
	}{
		{"nothing", func(*Server, string, []protocol.PointList) {}, "A - done - | B* done - -"},
		{"the older list dismissed", func(srv *Server, id string, l []protocol.PointList) { srv.tabs.dismissPoint(id, l[0].ID, 0) }, "B* done - -"},
		{"both dismissed", func(srv *Server, id string, l []protocol.PointList) {
			srv.tabs.dismissPoint(id, l[0].ID, 0)
			srv.tabs.dismissPoint(id, l[1].ID, 0)
		}, ""},
		{"another point dismissed", func(srv *Server, id string, l []protocol.PointList) { srv.tabs.dismissPoint(id, l[1].ID, 3) }, "A - done - | B* done - x"},
		{"the user's next message", event(hisPrompt("thanks")), "A - done - | B done - -"},
		{"another list of theirs", event(hisPrompt("1. the menu\n2. the icon\n3. the name")), "A - done - | B done - - | C* - - -"},
		{"/clear", event(claude.Event{Name: "SessionStart", Source: "clear"}), "A - done - | B* done - -"},
		{"a later reply", event(itsReply("Point B1: not done\nPoint B2: done")), "A - done - | B* not-done done -"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, hook, lists := pointsTab(t, false)
			id := srv.tabs.List()[0].Record.ID
			hook(hisPrompt(threeThings))
			hook(itsReply("nothing yet"))
			hook(hisPrompt("1. the header\n2. the footer\n3. the logo"))
			before := lists()
			wait := whileCleaning(t, srv, func() { c.meanwhile(srv, id, before) })
			hook(itsReply("Point A2: done\n\n1. Done"))
			wait()
			if got := listsOf(lists()); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
			for _, l := range lists() {
				if l.Tag != "C" && !l.Ended {
					t.Errorf("list %s isn't known to have been answered", l.Tag)
				}
			}
		})
	}
}

// listsOf is each of lists by its letter, "*" for the one of the user's last message,
// and its states.
func listsOf(lists []protocol.PointList) string {
	var out []string
	for _, l := range lists {
		now := ""
		if l.Current {
			now = "*"
		}
		out = append(out, l.Tag+now+" "+statesOf(l))
	}
	return strings.Join(out, " | ")
}

// A list whose turn is over with nothing said of a point is shown as having no
// answer to it, so that isn't told before the answers are there.
func TestPointsAreAsTheyWereUntilAReplyIsRead(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	before := lists()
	var during []protocol.PointList
	srv.beforeClean = func() { during = lists() }
	hook(itsReply("1. Done\n2. Doing\n3. Done"))
	if !reflect.DeepEqual(during, before) || len(during) != 1 {
		t.Errorf("while the reply was read: %+v, want %+v", during, before)
	}
	if l := lists(); len(l) != 1 || !l[0].Ended || statesOf(l[0]) != "done doing done" {
		t.Errorf("after it: %+v", l)
	}
}

// The second comes before the first has been read, and is done with after it.
func TestPointsTheLaterOfTwoRepliesWins(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	hook(hisPrompt(threeThings))
	secondReads, firstIsIn := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	cleaned := 0
	srv.beforeClean = func() {
		mu.Lock()
		cleaned++
		n := cleaned
		mu.Unlock()
		switch n {
		case 1:
			go func() { srv.points(id, itsReply("Point A2: done"), false) }()
			select {
			case <-secondReads:
			case <-time.After(100 * time.Millisecond): // it waits for this one
			}
		case 2:
			close(secondReads)
			<-firstIsIn
		}
	}
	hook(itsReply("Point A2: doing"))
	close(firstIsIn)
	for range 200 {
		if statesOf(lists()[0]) == "- done -" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("the points are %q, as the first reply said", statesOf(lists()[0]))
}

// A later reply can take back a "done". The user's next message, sent meanwhile,
// clears away only what is settled once that has been read.
func TestPointsTakenBackAsHeSendsMore(t *testing.T) {
	srv, hook, lists := pointsTab(t, false)
	id := srv.tabs.List()[0].Record.ID
	hook(hisPrompt(threeThings))
	hook(itsReply("1. Done\n2. Done\n3. Done"))
	wait := whileCleaning(t, srv, func() { srv.points(id, hisPrompt("thanks"), false) })
	hook(itsReply("Point A2: not done"))
	wait()
	if got := listsOf(lists()); got != "A done not-done done" {
		t.Errorf("got %q", got)
	}
}

// Only a damaged file has these. The answers are put in with every tab waiting,
// so a mistake there would stop them all. The server here is a bare one, as
// closing a whole one would wait for ever for the lock such a mistake keeps.
func TestPointsOfTwoListsWithOneID(t *testing.T) {
	list := func(tag string, n int) protocol.PointList {
		return protocol.PointList{ID: "same", Tag: tag, Points: make([]protocol.Point, n), Current: true}
	}
	e := &entry{tab: Tab{Record: store.TabRecord{ID: "t", Points: []protocol.PointList{list("A", 2), list("B", 3), list("B", 3)}}}}
	srv := &Server{tabs: &Tabs{tabs: map[string]*entry{"t": e}, events: idleEventQueue(), closed: true}} // closed saves nothing
	ended := make(chan any, 1)
	go func() {
		defer func() { ended <- recover() }()
		srv.points("t", itsReply("Point A1: done\nPoint B3: done"), false)
	}()
	select {
	case bad := <-ended:
		if bad != nil {
			t.Fatalf("it would have stopped the server: %v", bad)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it never ended")
	}
	if got := listsOf(e.tab.Record.Points); got != "A* done - | B* - - done | B* - - done" {
		t.Errorf("got %q", got)
	}
}

func TestPointsNoteWithItsOwnNumbersIsShort(t *testing.T) {
	_, hook, _ := pointsTab(t, false)
	note := hook(hisPrompt(strings.Repeat("- "+strings.Repeat("a long point ", 30)+"\n", 20)))
	if !strings.Contains(note, "\n20. a long point") {
		t.Errorf("the points aren't numbered: %q", note)
	}
	if n := len([]rune(note)); n > 1100 {
		t.Errorf("the note for 20 points is %d characters, over 350 tokens", n)
	}
}

func TestPointsHoldNoSecretsAndWindowsGetTheirStarts(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt("1. use password=hunter2hunter2 there\n2. " + strings.Repeat("long ", 60) + "\n3. search"))
	full := lists()
	if s := full[0].Message + full[0].Points[0].Text; strings.Contains(s, "hunter2") {
		t.Errorf("a password was kept: %q", s)
	}
	short := pointStarts(full)
	if short[0].Message != "" || len([]rune(short[0].Points[1].Text)) > pointStart || len(full[0].Points[1].Text) < 250 {
		t.Errorf("windows get %+v", short)
	}
}
