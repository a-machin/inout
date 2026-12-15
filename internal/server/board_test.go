package server

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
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
	for _, op := range []string{"board-add", "board-list", "board-update", "board-delete"} {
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
