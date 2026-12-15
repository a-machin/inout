package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// boardCall makes a board op from tab caller and decodes its answer into
// out (nil for none). It gives the error text the call failed with.
func boardCall(t *testing.T, srv *Server, op, caller string, args, out any) string {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	if reply.Error != "" {
		return reply.Error
	}
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero() // not what an earlier answer left in it
		if err := json.Unmarshal(reply.Data, out); err != nil {
			t.Fatalf("the answer to %s %s: %v", op, reply.Data, err)
		}
	}
	return ""
}

// boardTab is a tab in sd-616 with Kind "board".
func boardTab(t *testing.T, ts *Tabs, dir string) string {
	t.Helper()
	id, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(id, func(r *store.TabRecord) bool { r.Kind, r.Claude = "board", nil; return true })
	return id
}

// A session adds, lists and updates cards: the card says it came from the
// session's key, and moving it to doing puts the session on it.
func TestBoardOpsFromSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	var card board.Card
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "Try caching", "notes": "later"}, &card); fail != "" {
		t.Fatal(fail)
	}
	if card.ID != "b1" || card.Column != board.Todo || card.By.Key != "1B2" || card.By.Tab != tab || card.By.Title != "Work on 1B2" || card.On != "" {
		t.Fatalf("added %+v", card)
	}
	var moved board.Card
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b1", "column": "doing"}, &moved); fail != "" {
		t.Fatal(fail)
	}
	if moved.Column != board.Doing || moved.On != "1B2" {
		t.Fatalf("moved %+v", moved)
	}
	var cards []board.Card
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{"search": "caching", "column": "doing"}, &cards); fail != "" {
		t.Fatal(fail)
	}
	if len(cards) != 1 || cards[0].ID != "b1" {
		t.Fatalf("listed %+v", cards)
	}
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{"column": "done"}, &cards); fail != "" || cards == nil || len(cards) != 0 {
		t.Fatalf("an empty column gave %+v, %q", cards, fail)
	}
	// take:false lets go of it; take:true on a card someone else is on takes it.
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b1", "take": false}, &moved); fail != "" || moved.On != "" {
		t.Fatalf("take false: %+v, %q", moved, fail)
	}
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	if fail := boardCall(t, srv, "board-update", other, map[string]any{"id": "b1", "take": true}, &moved); fail != "" || moved.On != "1C1" {
		t.Fatalf("take true: %+v, %q", moved, fail)
	}
	// Moved to doing with someone already on it leaves them on it.
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b1", "column": "done"}, &moved); fail != "" {
		t.Fatal(fail)
	}
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b1", "column": "doing"}, &moved); fail != "" || moved.On != "1C1" {
		t.Fatalf("back to doing: %+v, %q", moved, fail)
	}
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b9", "title": "x"}, nil); fail == "" {
		t.Fatal("an unknown card was updated")
	}
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": ""}, nil); fail == "" {
		t.Fatal("a card with no title was added")
	}
}

// A tab with A's key can't act as A, as with the forum.
func TestBoardRefusesTabKeyedA(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab, _ := sessionTab(t, ts, dir, "A", claude.Done)
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "x"}, nil); fail == "" {
		t.Fatal("a tab keyed A added a card")
	}
}

// The board tab's program is A's: its cards come from A, and a card it
// moves to doing or takes has A on it.
func TestBoardTabActsAsA(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	var card board.Card
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "Ship it", "column": "doing"}, &card); fail != "" {
		t.Fatal(fail)
	}
	if card.By.Key != "A" || card.By.Tab != "" || card.On != "A" || card.Column != board.Doing {
		t.Fatalf("added %+v", card)
	}
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "Later"}, &card); fail != "" || card.By.Key != "A" || card.On != "" {
		t.Fatalf("added %+v, %q", card, fail)
	}
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": card.ID, "column": "doing"}, &card); fail != "" || card.On != "A" {
		t.Fatalf("moved %+v, %q", card, fail)
	}
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": card.ID, "take": false}, &card); fail != "" || card.On != "" {
		t.Fatalf("let go %+v, %q", card, fail)
	}
}

// Only the board tab itself deletes: a session, or a float over the board
// tab, is refused and the card stays.
func TestOnlyBoardTabDeletes(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	if fail := boardCall(t, srv, "board-add", session, map[string]any{"title": "Keep me"}, nil); fail != "" {
		t.Fatal(fail)
	}
	if fail := boardCall(t, srv, "board-delete", session, map[string]any{"id": "b1"}, nil); fail != "Only A can delete cards, from the board." {
		t.Fatalf("a session's delete gave %q", fail)
	}
	float, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool { r.Claude, r.FloatOf = nil, tab; return true })
	if fail := boardCall(t, srv, "board-delete", float, map[string]any{"id": "b1"}, nil); fail != "Only A can delete cards, from the board." {
		t.Fatalf("a float's delete gave %q", fail)
	}
	var cards []board.Card
	if fail := boardCall(t, srv, "board-list", session, map[string]any{}, &cards); fail != "" || len(cards) != 1 {
		t.Fatalf("after refused deletes: %+v, %q", cards, fail)
	}
	if fail := boardCall(t, srv, "board-delete", tab, map[string]any{"id": "b1"}, nil); fail != "" {
		t.Fatal(fail)
	}
	if fail := boardCall(t, srv, "board-list", session, map[string]any{}, &cards); fail != "" || len(cards) != 0 {
		t.Fatalf("after delete: %+v, %q", cards, fail)
	}
}

// A tab at the top level has no board.
func TestBoardTopLevelRefused(t *testing.T) {
	srv, _, ids, _ := callServer(t, "top")
	for _, op := range []string{"board-add", "board-list", "board-update", "board-delete", "board-send"} {
		if fail := boardCall(t, srv, op, ids["top"], map[string]any{"id": "b1", "title": "x"}, nil); fail != errNotInProject.Error() {
			t.Errorf("%s gave %q", op, fail)
		}
	}
}

// After a change the next tabs message says how many cards are to do and
// doing, and a card another process wrote shows once the file is checked.
func TestBoardCountsInProjectInfos(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Key = "1B2"; return true })
	if got := forumInfoOf(t, srv, ts, "sd-616"); got.BoardTodo != 0 || got.BoardDoing != 0 {
		t.Fatalf("an empty board: %+v", got)
	}
	for _, title := range []string{"one", "two"} {
		if fail := boardCall(t, srv, "board-add", ids["a2"], map[string]any{"title": title}, nil); fail != "" {
			t.Fatal(fail)
		}
	}
	if got := forumInfoOf(t, srv, ts, "sd-616"); got.BoardTodo != 2 || got.BoardDoing != 0 {
		t.Fatalf("after two adds: %+v", got)
	}
	if fail := boardCall(t, srv, "board-update", ids["a2"], map[string]any{"id": "b1", "column": "doing"}, nil); fail != "" {
		t.Fatal(fail)
	}
	if got := forumInfoOf(t, srv, ts, "sd-616"); got.BoardTodo != 1 || got.BoardDoing != 1 {
		t.Fatalf("after a move: %+v", got)
	}
	if other := forumInfoOf(t, srv, ts, "sd-700"); other.BoardTodo != 0 || other.BoardDoing != 0 {
		t.Fatalf("another project: %+v", other)
	}
	b, err := srv.boardFor("sd-616")
	if err != nil {
		t.Fatal(err)
	}
	if srv.refreshBoardFacts("sd-616", false) {
		t.Fatal("a check with nothing new said it changed")
	}
	// Another process writing the file is noticed by the periodic check.
	if _, err := b.Add(board.Card{Title: "from elsewhere"}, srv.clock()); err != nil {
		t.Fatal(err)
	}
	if !srv.refreshBoardFacts("sd-616", false) {
		t.Fatal("a card written by another process wasn't noticed")
	}
	if got := forumInfoOf(t, srv, ts, "sd-616"); got.BoardTodo != 2 {
		t.Fatalf("after an outside card: %+v", got)
	}
}

// A card in todo can be taken, and stays in todo with that session on it.
func TestBoardTakeOnTodoCard(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "x"}, nil); fail != "" {
		t.Fatal(fail)
	}
	var card board.Card
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b1", "take": true}, &card); fail != "" {
		t.Fatal(fail)
	}
	if card.Column != board.Todo || card.On != "1B2" {
		t.Fatalf("taken in todo: %+v", card)
	}
}

// Two sessions moving a card to doing: the second is told the first is on
// it, also when they call at the same moment. take:false with the move
// leaves nobody on it.
func TestBoardMoversAgree(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	two, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	for _, title := range []string{"a", "b", "c"} {
		if fail := boardCall(t, srv, "board-add", one, map[string]any{"title": title}, nil); fail != "" {
			t.Fatal(fail)
		}
	}
	var first, second board.Card
	if fail := boardCall(t, srv, "board-update", one, map[string]any{"id": "b1", "column": "doing"}, &first); fail != "" {
		t.Fatal(fail)
	}
	if fail := boardCall(t, srv, "board-update", two, map[string]any{"id": "b1", "column": "doing"}, &second); fail != "" || second.On != "1B1" {
		t.Fatalf("second mover: %+v, %q", second, fail)
	}
	got := make([]board.Card, 2)
	var wg sync.WaitGroup
	for i, tab := range []string{one, two} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": "b2", "column": "doing"}, &got[i]); fail != "" {
				t.Error(fail)
			}
		}()
	}
	wg.Wait()
	if got[0].On == "" || got[0].On != got[1].On {
		t.Fatalf("concurrent movers were told %q and %q", got[0].On, got[1].On)
	}
	var none board.Card
	if fail := boardCall(t, srv, "board-update", one, map[string]any{"id": "b3", "column": "doing", "take": false}, &none); fail != "" || none.Column != board.Doing || none.On != "" {
		t.Fatalf("take false with a move: %+v, %q", none, fail)
	}
}

// A tab with no key can move or add to doing, with nobody on it, but can't
// take a card: that would put nobody on it and take off whoever was.
func TestBoardKeylessTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	keyed, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	keyless, _ := sessionTab(t, ts, dir, "", claude.Done)
	var card board.Card
	if fail := boardCall(t, srv, "board-add", keyed, map[string]any{"title": "x", "column": "doing"}, &card); fail != "" || card.On != "1B1" {
		t.Fatalf("added: %+v, %q", card, fail)
	}
	if fail := boardCall(t, srv, "board-update", keyless, map[string]any{"id": "b1", "take": true}, nil); fail != "this tab has no key, so it can't be put on a card" {
		t.Fatalf("keyless take gave %q", fail)
	}
	var cards []board.Card
	if fail := boardCall(t, srv, "board-list", keyed, map[string]any{}, &cards); fail != "" || len(cards) != 1 || cards[0].On != "1B1" {
		t.Fatalf("after the refused take: %+v, %q", cards, fail)
	}
	if fail := boardCall(t, srv, "board-add", keyless, map[string]any{"title": "y", "column": "doing"}, &card); fail != "" || card.Column != board.Doing || card.On != "" {
		t.Fatalf("keyless add to doing: %+v, %q", card, fail)
	}
	if fail := boardCall(t, srv, "board-add", keyless, map[string]any{"title": "z"}, &card); fail != "" {
		t.Fatal(fail)
	}
	if fail := boardCall(t, srv, "board-update", keyless, map[string]any{"id": card.ID, "column": "doing"}, &card); fail != "" || card.Column != board.Doing || card.On != "" {
		t.Fatalf("keyless move to doing: %+v, %q", card, fail)
	}
}

// board-list refuses a column that isn't one, as add and update do; "" is
// every column.
func TestBoardListUnknownColumn(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{"column": "later"}, nil); fail != `unknown column "later"` {
		t.Fatalf("an unknown column gave %q", fail)
	}
}

// A window connected to the server is sent a tabs message with the new count
// after a card is added.
func TestBoardAddResendsTabs(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Key = "1B2"; return true })
	// Wait out the tabs messages the key change itself causes, so one of
	// those can't be taken for the resend.
	c.next("the tabs message for the key", func(m protocol.Message) bool {
		for _, ti := range m.Tabs {
			if ti.ID == ids["a2"] && ti.Key == "1B2" {
				return true
			}
		}
		return false
	})
	// The add sends the tabs before it returns, so a request the window
	// makes after that is answered after them: the new count has to come
	// before the answer. Tabs also go out now and then for other reasons (a
	// tab's program name refreshing), so it has to hold five times in a row.
	for n := 1; n <= 5; n++ {
		if fail := boardCall(t, srv, "board-add", ids["a2"], map[string]any{"title": "card"}, nil); fail != "" {
			t.Fatal(fail)
		}
		ask := fmt.Sprintf("h%d", n)
		c.send(protocol.Message{Type: protocol.TypeHistory, ID: ask, Tab: ids["a2"], Count: 1, Plain: true})
		told := false
		c.next("the history reply", func(m protocol.Message) bool {
			if m.Type == protocol.TypeTabs {
				for _, p := range m.Projects {
					told = told || p.ID == "sd-616" && p.BoardTodo == n
				}
			}
			return m.Type == protocol.TypeHistory && m.ID == ask
		})
		if !told {
			t.Fatalf("no tabs message with %d cards to do came before the answer to a request made after the add", n)
		}
	}
}

// The board's answers when a card isn't sent, as A reads them.
const (
	sentNoMain    = "No main agent is running in this project, so nothing was sent."
	sentNotClaude = "The main agent isn't running Claude right now, so nothing was sent."
	sentNeedsYou  = "The main agent is waiting on you, so nothing was sent."
	sentDraft     = "You've started typing to the main agent, so nothing was sent."
)

// mainTab is sd-616's main agent: a sessionTab whose program is the Claude
// its record names.
func mainTab(t *testing.T, ts *Tabs, dir string, state claude.State) (string, string) {
	t.Helper()
	id, out := sessionTab(t, ts, dir, "main", state)
	program := ts.Get(id).Term.ProgramPID()
	changeClaude(ts, id, func(c *claude.Session) { c.PID = program })
	return id, out
}

// changeClaude changes what tab id's record says of its Claude.
func changeClaude(ts *Tabs, id string, change func(*claude.Session)) {
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		change(&c)
		r.Claude = &c
		return true
	})
}

// addCard adds a card from the board tab and gives it back.
func addCard(t *testing.T, srv *Server, tab string, args map[string]any) board.Card {
	t.Helper()
	var card board.Card
	if fail := boardCall(t, srv, "board-add", tab, args, &card); fail != "" {
		t.Fatal(fail)
	}
	return card
}

// cardNow is card id as the board has it.
func cardNow(t *testing.T, srv *Server, tab, id string) board.Card {
	t.Helper()
	var cards []board.Card
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{}, &cards); fail != "" {
		t.Fatal(fail)
	}
	for _, c := range cards {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no card %s on the board", id)
	return board.Card{}
}

// sendRefused sends card from the board tab, wants it refused with want, and
// checks the card is as it was and nothing is typed into out, also once
// everything queued for tab main has been done.
func sendRefused(t *testing.T, srv *Server, tab, main, out string, card board.Card, want string) {
	t.Helper()
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != want {
		t.Errorf("the send gave %q, want %q", fail, want)
	}
	if main != "" {
		drained(t, srv, main)
	}
	time.Sleep(100 * time.Millisecond) // for the tab's program to write what it was given
	if got := typed(out); got != "" {
		t.Errorf("a refused send typed %q", got)
	}
	if got := cardNow(t, srv, tab, card.ID); got != card {
		t.Errorf("a refused send changed the card to %+v", got)
	}
}

// drained waits for everything queued for tab id so far to be done.
func drained(t *testing.T, srv *Server, id string) {
	t.Helper()
	done := make(chan struct{})
	if !srv.input(id, "a test", func(*tabInput) { close(done) }) {
		t.Fatal("the tab isn't taking input")
	}
	<-done
}

// heldInput holds tab id's input queue until the func it returns is called.
func heldInput(t *testing.T, srv *Server, id string) func() {
	t.Helper()
	held, let := make(chan struct{}), make(chan struct{})
	if !srv.input(id, "a test", func(*tabInput) { close(held); <-let }) {
		t.Fatal("the tab isn't taking input")
	}
	<-held
	release := sync.OnceFunc(func() { close(let) })
	t.Cleanup(release)
	return release
}

// queuedFor waits for tab id to have something waiting in its input queue.
func queuedFor(t *testing.T, srv *Server, id string) {
	t.Helper()
	eventually(t, 10*time.Second, "the send to be queued", func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.inputs[id].ops) > 0
	})
}

func TestBoardPrompt(t *testing.T) {
	const head = "A sent you card b12 from the project board. It's now in doing, with you on it.\n\n"
	const foot = "\n\nAct on it, and move it to done with board_update id b12 when it's finished and checked."
	for _, tc := range []struct{ name, title, notes, want string }{
		{"title and notes", "Retry on socket close", "Once is enough.\n\nSee client.go", "Retry on socket close\nOnce is enough.\n\nSee client.go"},
		{"no notes", "Retry on socket close", "", "Retry on socket close"},
		{"blank notes", "Retry on socket close", " \n\t\n", "Retry on socket close"},
		{"the end of a paste, then enter", "Retry", "one\x1b[201~\rtwo", "Retry\none two"},
		{"that in the title", "Re\x1b[201~\rtry", "", "Re try"},
		{"an eight-bit escape", "Retry", "one\u009b201~two", "Retry\none201~two"}, // plain text once the escape is gone
		{"control characters", "Retry\x03", "one\x04\x15\x00\x7ftwo", "Retry\nonetwo"},
		{"an escape inside an escape", "Retry", "one\x1b\x1b[201~[201~two", "Retry\none[201~two"},
		{"Windows line ends", "Retry", "one\r\ntwo", "Retry\none\ntwo"},
		{"notes that are only escapes", "Retry", "\x1b[201~\r", "Retry"},
	} {
		if got := boardPrompt(board.Card{ID: "b12", Title: tc.title, Notes: tc.notes}); got != head+tc.want+foot {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

// A card sent from the board is typed into the main agent's tab with Enter,
// while main is done or working and while a window shows it, and is then in
// doing with main on it, whichever column it was in and whoever was on it.
func TestSendTypesPrompt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state claude.State
		card  map[string]any
		shown bool
	}{
		{"main done", claude.Done, map[string]any{"title": "Retry", "notes": "Once.\nThen stop."}, false},
		{"main working", claude.Working, map[string]any{"title": "Retry"}, false},
		{"main shown", claude.Done, map[string]any{"title": "Retry"}, true},
		{"already in doing", claude.Done, map[string]any{"title": "Retry", "column": "doing"}, false},
		{"already done", claude.Done, map[string]any{"title": "Retry", "column": "done"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			tab := boardTab(t, ts, dir)
			main, out := mainTab(t, ts, dir, tc.state)
			if tc.shown {
				c := pipeClient(t, srv)
				c.hello()
				c.show(main, 80, 24, main)
				eventually(t, 10*time.Second, "the window to show main", func() bool { return srv.shownInWindow(main) })
			}
			card := addCard(t, srv, tab, tc.card)
			var sent board.Card
			if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, &sent); fail != "" {
				t.Fatal(fail)
			}
			want := boardPrompt(card) + "\n"
			eventually(t, 10*time.Second, "the card to be typed into main", func() bool { return typed(out) == want })
			now := cardNow(t, srv, tab, card.ID)
			if now.Column != board.Doing || now.On != "main" || sent != now {
				t.Fatalf("the card is %+v, and the answer was %+v", now, sent)
			}
			if _, doing := srv.boardFacts(forumProject); doing != 1 {
				t.Fatalf("the windows are told %d cards are in doing, want 1", doing)
			}
		})
	}
}

// Notes that end the paste and press Enter themselves are typed as text.
func TestSendCardCantPressKeys(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	_, out := mainTab(t, ts, dir, claude.Done)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry", "notes": "one\x1b[201~\r/clear\r"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	want := "A sent you card b1 from the project board. It's now in doing, with you on it.\n\nRetry\none /clear\n\n" +
		"Act on it, and move it to done with board_update id b1 when it's finished and checked.\n"
	eventually(t, 10*time.Second, "the card to be typed", func() bool { return len(typed(out)) >= len(want) })
	if got := typed(out); got != want {
		t.Fatalf("typed %q", got)
	}
}

func TestSendNoMain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	other, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	sendRefused(t, srv, tab, other, out, card, sentNoMain)
}

// A main tab that isn't running Claude, in any of the ways that can be, is
// never typed into: in a shell the card would run as commands.
func TestSendRefusesShell(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*store.TabRecord)
	}{
		{"a shell keyed main", func(r *store.TabRecord) { r.Kind, r.Claude = "shell", nil }},
		{"Claude ended", func(r *store.TabRecord) { endClaude(r, r.Claude.ID, false) }},
		{"Claude never seen", func(r *store.TabRecord) { r.Claude = nil }},
		{"Claude starting", func(r *store.TabRecord) { r.Claude = &claude.Session{ID: "s", PID: r.Claude.PID} }},
		{"Claude being brought back", func(r *store.TabRecord) { forgetClaudeProcess(r) }},
		{"Claude killed and not noticed yet", func(r *store.TabRecord) {
			c := *r.Claude
			c.PID = gone.Process.Pid
			r.Claude = &c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			tab := boardTab(t, ts, dir)
			main, out := mainTab(t, ts, dir, claude.Done)
			ts.update(main, func(r *store.TabRecord) bool { tc.change(r); return true })
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			sendRefused(t, srv, tab, main, out, card, sentNotClaude)
		})
	}
}

// A Claude typed in a shell tab can be sent a card, but not once Ctrl+Z has
// suspended it: its record still says it is done, and the shell has the
// terminal.
func TestSendRefusesSuspendedClaude(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	shell, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	main, out := shell.Record.ID, filepath.Join(dir, "typed-main")
	foreground := func() int {
		pid, _, _ := ts.Get(main).Term.Info()
		return pid
	}
	program := shell.Term.ProgramPID()
	typeInShell(t, ts, main, "cat > "+out)
	eventually(t, 10*time.Second, "the program in the foreground", func() bool { pid := foreground(); return pid != 0 && pid != program })
	pid := foreground()
	ts.update(main, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key = "claude", forumProject, "main"
		r.Claude = &claude.Session{ID: "s", PID: pid, State: claude.Done}
		return true
	})
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatalf("a Claude typed in a shell: %q", fail)
	}
	eventually(t, 10*time.Second, "the card to be typed", func() bool { return typed(out) == boardPrompt(card)+"\n" })

	ts.Get(main).Term.SendKey(uv.Key{Code: 'z', Mod: uv.ModCtrl})
	eventually(t, 10*time.Second, "the shell to have the terminal", func() bool { return foreground() == program })
	second := addCard(t, srv, tab, map[string]any{"title": "Another"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": second.ID}, nil); fail != sentNotClaude {
		t.Fatalf("a suspended Claude gave %q", fail)
	}
	if got := cardNow(t, srv, tab, second.ID); got != second {
		t.Fatalf("the card changed to %+v", got)
	}
	drained(t, srv, main)
	time.Sleep(100 * time.Millisecond)
	if lines, _, _ := ts.Get(main).Term.Screen(); strings.Contains(strings.Join(lines, "\n"), second.ID) {
		t.Fatalf("the card was typed into the shell: %q", lines)
	}
}

func TestSendMainNeedsYou(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, out := mainTab(t, ts, dir, claude.NeedsYou)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	sendRefused(t, srv, tab, main, out, card, sentNeedsYou)
}

// What A has typed to main and not sent holds a card back, and once A has
// sent it the card goes.
func TestSendMainHasDraft(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, out := mainTab(t, ts, dir, claude.Done)
	c := pipeClient(t, srv)
	c.hello()
	c.show(main, 80, 24, main)
	c.typeText(main, "let's")
	eventually(t, 10*time.Second, "the draft to be noted", func() bool { return srv.wakeFactsOf(main).Draft })
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	sendRefused(t, srv, tab, main, out, card, sentDraft)

	c.typeText(main, "\r")
	eventually(t, 10*time.Second, "Enter to clear the draft", func() bool { return !srv.wakeFactsOf(main).Draft })
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	want := boardPrompt(card) + "\n"
	eventually(t, 10*time.Second, "the card after A's line", func() bool {
		got := typed(out)
		return strings.HasPrefix(got, "let's") && strings.HasSuffix(got, "\n"+want)
	})
}

// What changes while a send waits behind other input for main's tab is seen
// before anything is typed: A starting to type, or Claude asking something
// or ending.
func TestSendLooksAgainBeforeTyping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(srv *Server, ts *Tabs, main string)
		want   string
	}{
		{"A starts typing", func(srv *Server, _ *Tabs, main string) { srv.drafting(main, true) }, sentDraft},
		{"Claude asks", func(_ *Server, ts *Tabs, main string) {
			changeClaude(ts, main, func(c *claude.Session) { c.State = claude.NeedsYou })
		}, sentNeedsYou},
		{"Claude ends", func(_ *Server, ts *Tabs, main string) {
			ts.update(main, func(r *store.TabRecord) bool { endClaude(r, "s", true); return true })
		}, sentNotClaude},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			tab := boardTab(t, ts, dir)
			main, out := mainTab(t, ts, dir, claude.Done)
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			release := heldInput(t, srv, main)
			refused := make(chan struct{})
			go func() {
				defer close(refused)
				sendRefused(t, srv, tab, main, out, card, tc.want)
			}()
			queuedFor(t, srv, main)
			tc.change(srv, ts, main)
			release()
			<-refused
		})
	}
}

// A card that isn't on the board, or is deleted while the send waits its
// turn, is refused and nothing is typed.
func TestSendNoSuchCard(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, out := mainTab(t, ts, dir, claude.Done)
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": "b9"}, nil); fail != board.ErrNoCard.Error() {
		t.Fatalf("an unknown card gave %q", fail)
	}
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	release := heldInput(t, srv, main)
	answer := make(chan string, 1)
	go func() { answer <- boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil) }()
	queuedFor(t, srv, main)
	if fail := boardCall(t, srv, "board-delete", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	release()
	if fail := <-answer; fail != board.ErrNoCard.Error() {
		t.Fatalf("a card deleted meanwhile gave %q", fail)
	}
	drained(t, srv, main)
	time.Sleep(100 * time.Millisecond)
	if got := typed(out); got != "" {
		t.Fatalf("typed %q", got)
	}
}

// A tab that isn't taking input, with its queue full or stuck, is refused
// and the card left alone, and a send given up on isn't typed later.
func TestSendMainNotTakingInput(t *testing.T) {
	was := sendWait
	sendWait = 200 * time.Millisecond
	t.Cleanup(func() { sendWait = was })
	for _, full := range []bool{false, true} {
		t.Run(fmt.Sprintf("full %v", full), func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			tab := boardTab(t, ts, dir)
			main, out := mainTab(t, ts, dir, claude.Done)
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			release := heldInput(t, srv, main)
			for full && srv.input(main, "a test", func(*tabInput) {}) {
			}
			if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != sentNotClaude {
				t.Fatalf("the send gave %q", fail)
			}
			release()
			eventually(t, 10*time.Second, "the queue to empty", func() bool {
				srv.mu.Lock()
				defer srv.mu.Unlock()
				return len(srv.inputs[main].ops) == 0
			})
			drained(t, srv, main)
			time.Sleep(100 * time.Millisecond)
			if got := typed(out); got != "" {
				t.Fatalf("typed %q after the send was refused", got)
			}
			if got := cardNow(t, srv, tab, card.ID); got != card {
				t.Fatalf("the card changed to %+v", got)
			}
		})
	}
}

// A card that was typed but can't be moved says both, with the reason.
func TestSendTypedButNotMoved(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	_, out := mainTab(t, ts, dir, claude.Done)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	folder := paths.ProjectDir(forumProject)
	if err := os.Chmod(folder, 0o500); err != nil { // the board can be read, not written
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o700) })
	fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil)
	const want = "The card was sent to the main agent, but it couldn't be moved: "
	if !strings.HasPrefix(fail, want) || !strings.Contains(fail, "permission denied") {
		t.Fatalf("the send gave %q", fail)
	}
	eventually(t, 10*time.Second, "the card to be typed", func() bool { return typed(out) == boardPrompt(card)+"\n" })
	if got := cardNow(t, srv, tab, card.ID); got != card {
		t.Fatalf("the card changed to %+v", got)
	}
}

// Only the board tab itself sends: the prompt says it comes from A.
func TestSendOnlyFromBoardTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, out := mainTab(t, ts, dir, claude.Done)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	float, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool { r.Claude, r.FloatOf = nil, tab; return true })
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	for _, from := range []string{session, main, float} {
		if fail := boardCall(t, srv, "board-send", from, map[string]any{"id": card.ID}, nil); fail != "Only A can send cards, from the board." {
			t.Errorf("a send from another tab gave %q", fail)
		}
	}
	drained(t, srv, main)
	time.Sleep(100 * time.Millisecond)
	if got := typed(out); got != "" {
		t.Fatalf("typed %q", got)
	}
	if got := cardNow(t, srv, tab, card.ID); got != card {
		t.Fatalf("the card changed to %+v", got)
	}
}
