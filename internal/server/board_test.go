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
	"github.com/AaronMachin/inout/internal/work"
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

// boardTab is a tab in ab-642 with Kind "board".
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

// The board tab deletes any card, and a session one it added. A float over the
// board tab isn't the board, and another session's card or the user's stays.
// A deleted card can be brought back by whoever could delete it.
func TestDeletingAndBringingBack(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	float, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool { r.Claude, r.FloatOf = nil, tab; return true })
	call := func(op, caller, id string, out any) string {
		t.Helper()
		return boardCall(t, srv, op, caller, map[string]any{"id": id}, out)
	}
	boardCall(t, srv, "board-add", session, map[string]any{"title": "Its own"}, nil)
	boardCall(t, srv, "board-add", tab, map[string]any{"title": "The user's"}, nil)
	for _, c := range []struct{ caller, id string }{{other, "b1"}, {float, "b1"}, {session, "b2"}} {
		if fail := call("board-delete", c.caller, c.id, nil); fail != errNotItsCard.Error() {
			t.Errorf("deleting %s gave %q", c.id, fail)
		}
	}
	var gone struct {
		Deleted board.Card
		Undo    string
	}
	if fail := call("board-delete", session, "b1", &gone); fail != "" || gone.Deleted.Title != "Its own" || !strings.Contains(gone.Undo, "do restore") {
		t.Fatalf("deleted %+v, %q", gone, fail)
	}
	if fail := call("board-delete", tab, "b2", nil); fail != "" {
		t.Fatal(fail)
	}
	if todo, _ := srv.boardFacts("ab-642"); todo != 0 {
		t.Errorf("%d still counted", todo)
	}
	var kept []board.Gone
	if fail := boardCall(t, srv, "board-list", other, map[string]any{"deleted": true}, &kept); fail != "" || len(kept) != 2 {
		t.Fatalf("deleted cards %+v, %q", kept, fail)
	}
	for _, c := range []struct{ caller, id string }{{other, "b1"}, {session, "b2"}} {
		if fail := call("board-restore", c.caller, c.id, nil); fail != errNotItsCard.Error() {
			t.Errorf("bringing back %s gave %q", c.id, fail)
		}
	}
	var back board.Card
	if fail := call("board-restore", session, "b1", &back); fail != "" || back.ID != "b1" || back.Title != "Its own" {
		t.Fatalf("back %+v, %q", back, fail)
	}
	if fail := call("board-restore", session, "b1", nil); fail != board.ErrNotDeleted.Error() {
		t.Errorf("back twice: %q", fail)
	}
	if todo, _ := srv.boardFacts("ab-642"); todo != 1 {
		t.Errorf("%d counted", todo)
	}
}

// A session comes off a card it's on, and not off another's.
func TestSessionLeavesACard(t *testing.T) {
	srv, ts, dir := forumServer(t)
	on, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	keyless, _ := sessionTab(t, ts, dir, "", claude.Done)
	var c board.Card
	boardCall(t, srv, "board-add", on, map[string]any{"title": "x", "column": "doing"}, &c)
	for caller, want := range map[string]string{other: "1B1 is on that card, and you're not", keyless: "this tab has no key, so it isn't on a card"} {
		if fail := boardCall(t, srv, "board-update", caller, map[string]any{"id": c.ID, "take": false}, nil); fail != want {
			t.Errorf("%q, want %q", fail, want)
		}
	}
	if fail := boardCall(t, srv, "board-update", on, map[string]any{"id": c.ID, "take": false}, &c); fail != "" || c.On != "" {
		t.Errorf("left %+v, %q", c, fail)
	}
	boardCall(t, srv, "board-update", on, map[string]any{"id": c.ID, "take": true}, nil)
	if fail := boardCall(t, srv, "board-update", boardTab(t, ts, dir), map[string]any{"id": c.ID, "take": false}, &c); fail != "" || c.On != "" {
		t.Errorf("the board took it off: %+v, %q", c, fail)
	}
}

// A tab at the top level has no board.
func TestBoardTopLevelRefused(t *testing.T) {
	srv, _, ids, _ := callServer(t, "top")
	for _, op := range []string{"board-add", "board-list", "board-update", "board-delete", "board-restore", "board-move", "board-send"} {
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
	if got := forumInfoOf(t, srv, ts, "ab-642"); got.BoardTodo != 0 || got.BoardDoing != 0 {
		t.Fatalf("an empty board: %+v", got)
	}
	for _, title := range []string{"one", "two"} {
		if fail := boardCall(t, srv, "board-add", ids["a2"], map[string]any{"title": title}, nil); fail != "" {
			t.Fatal(fail)
		}
	}
	if got := forumInfoOf(t, srv, ts, "ab-642"); got.BoardTodo != 2 || got.BoardDoing != 0 {
		t.Fatalf("after two adds: %+v", got)
	}
	if fail := boardCall(t, srv, "board-update", ids["a2"], map[string]any{"id": "b1", "column": "doing"}, nil); fail != "" {
		t.Fatal(fail)
	}
	if got := forumInfoOf(t, srv, ts, "ab-642"); got.BoardTodo != 1 || got.BoardDoing != 1 {
		t.Fatalf("after a move: %+v", got)
	}
	if other := forumInfoOf(t, srv, ts, "ab-700"); other.BoardTodo != 0 || other.BoardDoing != 0 {
		t.Fatalf("another project: %+v", other)
	}
	b, err := srv.boardFor("ab-642")
	if err != nil {
		t.Fatal(err)
	}
	if srv.refreshBoardFacts("ab-642", false) {
		t.Fatal("a check with nothing new said it changed")
	}
	// Another process writing the file is noticed by the periodic check.
	if _, err := b.Add(board.Card{Title: "from elsewhere"}, srv.clock()); err != nil {
		t.Fatal(err)
	}
	if !srv.refreshBoardFacts("ab-642", false) {
		t.Fatal("a card written by another process wasn't noticed")
	}
	if got := forumInfoOf(t, srv, ts, "ab-642"); got.BoardTodo != 2 {
		t.Fatalf("after an outside card: %+v", got)
	}
}

// A project whose board can't be read has counts of 0, and its own back once
// the file can be read again, though neither changes its time or size.
func TestBoardCountsWhileUnreadable(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	if fail := boardCall(t, srv, "board-add", tab, map[string]any{"title": "one"}, nil); fail != "" {
		t.Fatal(fail)
	}
	path := boardFile(forumProject)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{}, nil); fail != "The board's file can't be read: "+path {
		t.Fatalf("the list gave %q", fail)
	}
	srv.refreshBoardFacts(forumProject, false)
	if todo, _ := srv.boardFacts(forumProject); todo != 0 {
		t.Fatalf("%d to do while it can't be read", todo)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	srv.refreshBoardFacts(forumProject, false)
	if todo, _ := srv.boardFacts(forumProject); todo != 1 {
		t.Fatalf("%d to do once it can, want 1", todo)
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
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{"column": "later"}, nil); fail != `unknown column "later": it's todo, doing or done` {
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
					told = told || p.ID == "ab-642" && p.BoardTodo == n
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
	sentNoPrompt  = "The main agent hasn't had a prompt since it started, so nothing was sent. Type to it first."
	sentDraft     = "You've started typing to the main agent, so nothing was sent."
)

// mainTab is ab-642's main agent.
func mainTab(t *testing.T, ts *Tabs, dir string, state claude.State) (string, string) {
	t.Helper()
	return sessionTab(t, ts, dir, "main", state)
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
	const head = "The user sent you card b12 from the project board. It's now in doing, with you on it.\n\n"
	const foot = "\n\nAct on it, and move it to done with board_update id b12 when it's finished and checked."
	for _, tc := range []struct{ name, title, notes, want string }{
		{"title and notes", "Retry on socket close", "Once is enough.\n\nSee client.go", "Retry on socket close\nOnce is enough.\n\nSee client.go"},
		{"no notes", "Retry on socket close", "", "Retry on socket close"},
		{"blank notes", "Retry on socket close", " \n\t\n", "Retry on socket close"},
		{"the end of a paste, then enter", "Retry", "one\x1b[201~\rtwo", "Retry\none two"},
		{"that in the title", "Re\x1b[201~\rtry", "", "Re try"},
		{"an eight-bit escape", "Retry", "one\u009b201~two", "Retry\none201~two (1 hidden character taken out)"}, // plain text once the escape is gone
		{"control characters", "Retry\x03", "one\x04\x15\x00\x7ftwo", "Retry (1 hidden character taken out)\nonetwo (4 hidden characters taken out)"},
		{"an escape inside an escape", "Retry", "one\x1b\x1b[201~[201~two", "Retry\none[201~two (1 hidden character taken out)"},
		{"Windows line ends", "Retry", "one\r\ntwo", "Retry\none\ntwo"},
		{"notes that are only escapes", "Retry", "\x1b[201~\r", "Retry"},
	} {
		if got := boardPrompt(board.Card{ID: "b12", Title: tc.title, Notes: tc.notes}); got != head+tc.want+foot {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

// A card sent from the board is typed into the main agent's tab with Enter
// while main is done, also while a window shows it, and is then in doing with
// main on it, whichever column it was in and whoever was on it.
func TestSendTypesPrompt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state claude.State
		card  map[string]any
		shown bool
	}{
		{"main done", claude.Done, map[string]any{"title": "Retry", "notes": "Once.\nThen stop."}, false},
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
	want := "The user sent you card b1 from the project board. It's now in doing, with you on it.\n\nRetry\none /clear\n\n" +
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

// claudeInShell is a Claude tab in ab-642 with key whose program is a shell,
// and whose Claude, done, was typed into it: cat, writing to the file it
// returns. It also gives that Claude's pid.
func claudeInShell(t *testing.T, ts *Tabs, dir, key string) (id string, pid int, out string) {
	t.Helper()
	shell, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id, out = shell.Record.ID, filepath.Join(dir, "typed-"+key)
	program := shell.Term.ProgramPID()
	typeInShell(t, ts, id, "cat "+file(t, dir, "box-"+key, emptyBox+"\n")+"; cat > "+out)
	eventually(t, 10*time.Second, "the program in the foreground", func() bool {
		pid, _, _ = ts.Get(id).Term.Info()
		return pid != 0 && pid != program
	})
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key = "claude", forumProject, key
		r.Claude = &claude.Session{ID: "s", PID: pid, State: claude.Done}
		return true
	})
	return id, pid, out
}

// suspend presses Ctrl+Z in tab id and waits for pid to stop.
func suspend(t *testing.T, ts *Tabs, id string, pid int) {
	t.Helper()
	ts.Get(id).Term.SendKey(uv.Key{Code: 'z', Mod: uv.ModCtrl})
	eventually(t, 10*time.Second, "the program to stop", func() bool {
		state, _ := exec.Command("ps", "-o", "state=", "-p", fmt.Sprint(pid)).Output()
		return strings.HasPrefix(string(state), "T")
	})
}

// A Claude typed in a shell tab can be sent a card, but not once Ctrl+Z has
// suspended it: its record still says it is done, and the shell has the
// terminal. The second send comes as soon as it is suspended, while the
// holder's last answer (Info) still has it in the foreground.
func TestSendRefusesSuspendedClaude(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, pid, out := claudeInShell(t, ts, dir, "main")
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatalf("a Claude typed in a shell: %q", fail)
	}
	eventually(t, 10*time.Second, "the card to be typed", func() bool { return typed(out) == boardPrompt(card)+"\n" })
	knownAsInOuts(t, ts, main, boardPrompt(card))

	second := addCard(t, srv, tab, map[string]any{"title": "Another"})
	time.Sleep(2 * time.Second) // so Info asks again, and its answer is new
	ts.Get(main).Term.Info()
	suspend(t, ts, main, pid)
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
		if fail := boardCall(t, srv, "board-send", from, map[string]any{"id": card.ID}, nil); fail != "Only the user can send cards, from the board." {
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

// mainHook sends main's Claude's hook e to the server.
func mainHook(t *testing.T, srv *Server, ts *Tabs, main string, e claude.Event) {
	t.Helper()
	e.SessionID = "s-main"
	hookVia(t, srv, main, pidOf(ts, main), e)
}

// stop ends main's turn.
func stop(t *testing.T, srv *Server, ts *Tabs, main string) {
	t.Helper()
	mainHook(t, srv, ts, main, claude.Event{Name: "Stop"})
}

// begin starts main's next turn.
func begin(t *testing.T, srv *Server, ts *Tabs, main string) {
	t.Helper()
	mainHook(t, srv, ts, main, claude.Event{Name: "UserPromptSubmit", Prompt: "go"})
}

// holdsCard sends card and wants it held.
func holdsCard(t *testing.T, srv *Server, tab string, card board.Card) {
	t.Helper()
	var got board.Card
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, &got); fail != "" {
		t.Fatal(fail)
	}
	card.Waiting = true
	if got != card {
		t.Fatalf("the send answered %+v, want %+v", got, card)
	}
	if now := cardNow(t, srv, tab, card.ID); now != card {
		t.Fatalf("the board has %+v, want %+v", now, card)
	}
}

// stillTyped checks that what was typed into out stays want once everything
// the server may be doing about main's stop has been done.
func stillTyped(t *testing.T, srv *Server, main, out, want string) {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	drained(t, srv, main)
	time.Sleep(100 * time.Millisecond)
	if got := typed(out); got != want {
		t.Fatalf("typed %q, want %q", got, want)
	}
}

// starts has main's Claude start, or start again, as source says.
func starts(t *testing.T, srv *Server, ts *Tabs, main, source string) {
	t.Helper()
	mainHook(t, srv, ts, main, claude.Event{Name: "SessionStart", Source: source})
}

// clears is A typing /clear to main: its session ends and another starts.
func clears(t *testing.T, srv *Server, ts *Tabs, main string) {
	t.Helper()
	mainHook(t, srv, ts, main, claude.Event{Name: "SessionEnd", Reason: "clear"})
	starts(t, srv, ts, main, "clear")
	if got := state(ts, main); got != "" {
		t.Fatalf("main is %q after /clear", got)
	}
}

// stopsAndClears is main finishing its turn with nothing left running, and
// then A typing /clear to it.
func stopsAndClears(t *testing.T, srv *Server, ts *Tabs, main string) {
	t.Helper()
	stop(t, srv, ts, main)
	clears(t, srv, ts, main)
}

// waits has cards wait for main, in that order, without sending them: main
// has stopped, and something A had half typed kept them back.
func waits(srv *Server, cards ...board.Card) {
	srv.heldMu.Lock()
	defer srv.heldMu.Unlock()
	h := &heldCards{}
	for _, c := range cards {
		h.cards = append(h.cards, heldCard{c.ID, c.Column, c.On})
	}
	srv.held[forumProject] = h
}

// stopsWith is main's stop, as e says it, while cards wait for it, in that
// order, and something half typed keeps them back. What the stop sends has been tried
// by the time it returns, so nothing but a clear or another stop sends them.
func stopsWith(t *testing.T, srv *Server, ts *Tabs, main string, e claude.Event, cards ...board.Card) {
	t.Helper()
	srv.drafting(main, true)
	waits(srv, cards...)
	mainHook(t, srv, ts, main, e)
	eventually(t, 10*time.Second, "the stop to try the cards", func() bool { return !srv.cardFirst(ts.Get(main).Record) })
	srv.drafting(main, false)
}

// A main agent A has just cleared can be sent a card, as one that has
// finished can, and only one: the next waits for its stop.
func TestSendToAClearedMain(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	stopsAndClears(t, srv, ts, main)
	first := addCard(t, srv, tab, map[string]any{"title": "First"})
	second := addCard(t, srv, tab, map[string]any{"title": "Second"})
	eventually(t, 10*time.Second, "the clear to settle", func() bool { return !srv.wakeFactsOf(main).Cleared.settling() })
	var sent board.Card
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": first.ID}, &sent); fail != "" || sent.Waiting || sent.On != "main" {
		t.Fatalf("the send answered %+v, %q", sent, fail)
	}
	want := boardPrompt(first) + "\n"
	eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == want })
	holdsCard(t, srv, tab, second)
	stillTyped(t, srv, main, out, want)
	begin(t, srv, ts, main)
	stop(t, srv, ts, main)
	want += boardPrompt(second) + "\n"
	eventually(t, 10*time.Second, "the second at the stop", func() bool { return typed(out) == want })
}

// A main agent left alone after /clear can still be sent a card: Claude saying
// it is idle asks nothing.
func TestSendToAClearedMainLeftIdle(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	stopsAndClears(t, srv, ts, main)
	mainHook(t, srv, ts, main, claude.Event{Name: "Notification", NotificationType: "idle_prompt", Message: "Claude is waiting for your input"})
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// asClearSettles runs try, which clears main and does something before the
// clear has settled, and then what try gives to check it. When a busy Mac held
// it up past that, it's run again with twice as long. try also gives when it
// began the clear.
func asClearSettles(t *testing.T, try func(t *testing.T) (cleared time.Time, check func())) {
	t.Helper()
	was := clearSettle
	t.Cleanup(func() { clearSettle = was })
	for settle := 1500 * time.Millisecond; settle < 30*time.Second; settle *= 2 {
		inTime := false
		clearSettle = settle
		t.Run(settle.String(), func(t *testing.T) {
			cleared, check := try(t)
			if inTime = time.Since(cleared) < settle; inTime {
				check()
			}
		})
		if inTime || t.Failed() {
			return
		}
	}
	t.Fatal("the Mac is too busy to do it in time")
}

// typedOnceSettled waits for what's typed into out to be want, and checks
// that was no sooner than clearSettle after cleared.
func typedOnceSettled(t *testing.T, srv *Server, main, out, want string, cleared time.Time) {
	t.Helper()
	eventually(t, clearSettle+10*time.Second, "the card", func() bool { return typed(out) == want })
	stillTyped(t, srv, main, out, want)
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if after := fi.ModTime().Sub(cleared); after < clearSettle {
		t.Errorf("typed %v after the clear, want %v or more", after, clearSettle)
	}
}

// A card sent in the second after /clear is held like one that waited, and
// goes when the second is up.
func TestSendAsAClearSettles(t *testing.T) {
	asClearSettles(t, func(t *testing.T) (time.Time, func()) {
		srv, ts, tab, main, out := heldServer(t)
		card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
		another := addCard(t, srv, tab, map[string]any{"title": "Another"})
		cleared := time.Now()
		stopsAndClears(t, srv, ts, main)
		var first, second board.Sent
		fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, &first)
		fail += boardCall(t, srv, "board-send", tab, map[string]any{"id": another.ID}, &second)
		return cleared, func() {
			if fail != "" || !first.Waiting || !second.Waiting {
				t.Fatalf("the sends answered %+v and %+v, %q", first, second, fail)
			}
			if !first.Cleared {
				t.Fatal("the answer doesn't say main has just been cleared")
			}
			// One behind it goes when main has done the first, not in a moment.
			if second.Cleared {
				t.Fatal("the second card's answer says it goes in a moment")
			}
			typedOnceSettled(t, srv, main, out, boardPrompt(card)+"\n", cleared)
		}
	})
}

// A clear counts only for a main this server saw finish with nothing left
// running. Anything else may have work in the background that goes on after
// the clear and asks for permission at any moment, so main isn't sent a card:
// not one sent then, nor one that waited.
func TestClearCountsOnlyAfterAQuietStop(t *testing.T) {
	was := clearSettle
	clearSettle = 300 * time.Millisecond // the nothing that happens is waited for ten times
	t.Cleanup(func() { clearSettle = was })
	stopped := claude.Event{Name: "Stop"}
	running := claude.Event{Name: "Stop", Running: 1}
	prompt := claude.Event{Name: "UserPromptSubmit", Prompt: "go"}
	subagent := claude.Event{Name: "PostToolUse", ToolName: "Read", AgentID: "a1"}
	for _, tc := range []struct {
		name   string
		before []claude.Event
		after  func(srv *Server, main string)
		goes   bool
	}{
		{"stopped", []claude.Event{stopped}, nil, true},
		{"nothing heard", nil, nil, false},
		{"running at the stop", []claude.Event{running}, nil, false},
		{"a subagent heard since the stop", []claude.Event{stopped, subagent}, nil, false},
		{"a subagent heard, then a stop", []claude.Event{subagent, stopped}, nil, true},
		{"finished by the last stop", []claude.Event{running, stopped}, nil, true},
		{"a turn A interrupted", []claude.Event{stopped, prompt}, nil, false},
		{"carried on by a Stop hook", []claude.Event{stopped, {Name: "PreToolUse", ToolName: "Agent"}}, nil, false},
		{"asking since the stop", []claude.Event{stopped, {Name: "Notification", NotificationType: "permission_prompt"}}, nil, false},
		{"idle since the stop", []claude.Event{stopped, {Name: "Notification", NotificationType: "idle_prompt"}}, nil, true},
		{"another Claude's stop", []claude.Event{stopped}, func(srv *Server, main string) {
			srv.setWakeFact(main, func(f *wakeFacts) { f.Quiet++ })
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, tab, main, out := heldServer(t)
			waited, sent := addCard(t, srv, tab, map[string]any{"title": "Waited"}), addCard(t, srv, tab, map[string]any{"title": "Sent"})
			for _, e := range tc.before {
				if e.Name == "Stop" {
					stopsWith(t, srv, ts, main, e, waited)
				} else {
					mainHook(t, srv, ts, main, e)
				}
			}
			if tc.after != nil {
				tc.after(srv, main)
			}
			b, err := srv.boardFor(forumProject)
			if err != nil {
				t.Fatal(err)
			}
			waits(srv, waited)
			clears(t, srv, ts, main)
			if tc.goes {
				eventually(t, 10*time.Second, "the card that waited", func() bool { return typed(out) == boardPrompt(waited)+"\n" })
				return
			}
			fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": sent.ID}, nil)
			if fail != sentNoPrompt {
				t.Fatalf("the send gave %q", fail)
			}
			time.Sleep(clearSettle + 200*time.Millisecond)
			stillTyped(t, srv, main, out, "")
			if c, err := cardOn(b, waited.ID); err != nil || !srv.isHeld(forumProject, c) {
				t.Fatalf("the card no longer waits: %+v, %v", c, err)
			}
		})
	}
}

// A server that has just started knows nothing of what main was doing, so a
// clear counts only once it has seen main finish a turn.
func TestClearAfterAServerRestart(t *testing.T) {
	before, ts, tab, main, out := heldServer(t)
	stop(t, before, ts, main)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	clears(t, srv, ts, main)
	sendRefused(t, srv, tab, main, out, card, sentNoPrompt)
	begin(t, srv, ts, main)
	stopsAndClears(t, srv, ts, main)
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// A card that waited isn't typed the moment main is cleared, as Claude may
// not be reading yet, and by the time it would be, all is checked again.
// Sending another meanwhile doesn't hurry it.
func TestHeldCardWaitsForAClearToSettle(t *testing.T) {
	for _, tc := range []struct {
		name string
		// do gives what went wrong, which only counts when it was in time.
		do   func(t *testing.T, srv *Server, ts *Tabs, tab, main string) string
		goes bool
	}{
		{"left alone", func(*testing.T, *Server, *Tabs, string, string) string { return "" }, true},
		{"another sent", func(t *testing.T, srv *Server, _ *Tabs, tab, _ string) string {
			var got board.Card
			fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": addCard(t, srv, tab, map[string]any{"title": "Another"}).ID}, &got)
			if fail != "" || !got.Waiting {
				return fmt.Sprintf("the send answered %+v, %q", got, fail)
			}
			return ""
		}, true},
		{"A typing", func(_ *testing.T, srv *Server, _ *Tabs, _, main string) string {
			srv.drafting(main, true)
			return ""
		}, false},
		{"a question", func(t *testing.T, srv *Server, ts *Tabs, _, main string) string {
			mainHook(t, srv, ts, main, claude.Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Use Bash?"})
			return ""
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asClearSettles(t, func(t *testing.T) (time.Time, func()) {
				srv, ts, tab, main, out := heldServer(t)
				card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
				stopsWith(t, srv, ts, main, claude.Event{Name: "Stop"}, card)
				cleared := time.Now()
				clears(t, srv, ts, main)
				wrong := tc.do(t, srv, ts, tab, main)
				return cleared, func() {
					if wrong != "" {
						t.Fatal(wrong)
					}
					if tc.goes {
						typedOnceSettled(t, srv, main, out, boardPrompt(card)+"\n", cleared)
						return
					}
					time.Sleep(time.Until(cleared.Add(clearSettle + 300*time.Millisecond)))
					stillTyped(t, srv, main, out, "")
				}
			})
		})
	}
}

// A Claude with no prompt yet that A hasn't just cleared could have a
// startup question up, so nothing is typed into it. Nor is it into a cleared
// one once anything has happened in it, or with A's words in it.
func TestSendRefusesAClaudeWithNoPromptYet(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, srv *Server, ts *Tabs, main string)
		want string
	}{
		{"started", func(t *testing.T, srv *Server, ts *Tabs, main string) { starts(t, srv, ts, main, "startup") }, sentNoPrompt},
		{"resumed", func(t *testing.T, srv *Server, ts *Tabs, main string) { starts(t, srv, ts, main, "resume") }, sentNoPrompt},
		{"cleared, then resumed another", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			starts(t, srv, ts, main, "resume")
		}, sentNoPrompt},
		{"cleared, then a tool ran", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			mainHook(t, srv, ts, main, claude.Event{Name: "PreToolUse", ToolName: "Bash", AgentID: "a1"})
		}, sentNoPrompt},
		{"cleared, then another Claude in its place", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			// Its start is in the record and the server hasn't been told.
			f := srv.wakeFactsOf(main)
			f.Cleared.pid++
			srv.setWakeFact(main, func(now *wakeFacts) { *now = f })
		}, sentNoPrompt},
		{"cleared, then a notification of some other kind", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			mainHook(t, srv, ts, main, claude.Event{Name: "Notification", NotificationType: "something_new", Message: "Hello"})
		}, sentNoPrompt},
		{"cleared, then asking", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			mainHook(t, srv, ts, main, claude.Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Use Bash?"})
		}, sentNeedsYou},
		{"cleared, then A typing", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			srv.drafting(main, true)
		}, sentDraft},
		{"cleared, then gone", func(t *testing.T, srv *Server, ts *Tabs, main string) {
			stopsAndClears(t, srv, ts, main)
			mainHook(t, srv, ts, main, claude.Event{Name: "SessionEnd", Reason: "prompt_input_exit"})
		}, sentNotClaude},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			tab := boardTab(t, ts, dir)
			main, out := mainTab(t, ts, dir, "")
			tc.do(t, srv, ts, main)
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			sendRefused(t, srv, tab, main, out, card, tc.want)
		})
	}
}

// A card that waits for main goes when A clears it, and the next goes when A
// clears it again.
func TestHeldCardGoesWhenMainIsCleared(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	first := addCard(t, srv, tab, map[string]any{"title": "First"})
	second := addCard(t, srv, tab, map[string]any{"title": "Second"})
	stopsWith(t, srv, ts, main, claude.Event{Name: "Stop"}, first, second)
	clears(t, srv, ts, main)
	want := boardPrompt(first) + "\n"
	eventually(t, 10*time.Second, "the first card", func() bool { return typed(out) == want })
	stillTyped(t, srv, main, out, want)

	// A clears it again before it has said it started: that let go of what
	// the first clear was used for.
	clears(t, srv, ts, main)
	want += boardPrompt(second) + "\n"
	eventually(t, 10*time.Second, "the second card", func() bool { return typed(out) == want })
}

// That a tab's Claude finished, and that A cleared it, go with the tab.
func TestClearedForgottenWithTheTab(t *testing.T) {
	srv, ts, _, main, _ := heldServer(t)
	stopsAndClears(t, srv, ts, main)
	if f := srv.wakeFactsOf(main); f.Cleared == (clearedAt{}) || f.Quiet == 0 {
		t.Fatalf("not noted: %+v", f)
	}
	ts.Close(main)
	eventually(t, 10*time.Second, "them to be forgotten", func() bool {
		f := srv.wakeFactsOf(main)
		return f.Cleared == (clearedAt{}) && f.Quiet == 0
	})
}

// heldServer is a project with its board tab and a main agent at work.
func heldServer(t *testing.T) (srv *Server, ts *Tabs, tab, main, out string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	tab = boardTab(t, ts, dir)
	main, out = mainTab(t, ts, dir, claude.Working)
	return srv, ts, tab, main, out
}

// A card sent while main works is held, then typed once when main stops,
// also while a window shows main.
func TestSendWaitsForMainToStop(t *testing.T) {
	for _, shown := range []bool{false, true} {
		t.Run(fmt.Sprintf("shown %v", shown), func(t *testing.T) {
			srv, ts, tab, main, out := heldServer(t)
			if shown {
				c := pipeClient(t, srv)
				c.hello()
				c.show(main, 80, 24, main)
				eventually(t, 10*time.Second, "the window to show main", func() bool { return srv.shownInWindow(main) })
			}
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			holdsCard(t, srv, tab, card)
			holdsCard(t, srv, tab, card) // again gives the same answer
			stillTyped(t, srv, main, out, "")
			b, err := os.ReadFile(boardFile(forumProject))
			if err != nil || strings.Contains(string(b), "waiting") {
				t.Fatalf("board.json: %s, %v", b, err)
			}
			stop(t, srv, ts, main)
			want := boardPrompt(card) + "\n"
			eventually(t, 10*time.Second, "the card once main stopped", func() bool { return typed(out) == want })
			eventually(t, 10*time.Second, "the card to be main's", func() bool {
				c := cardNow(t, srv, tab, card.ID)
				return c.Column == board.Doing && c.On == "main" && !c.Waiting
			})
			begin(t, srv, ts, main)
			stop(t, srv, ts, main)
			stillTyped(t, srv, main, out, want)
		})
	}
}

// A permission prompt can be up while main's state says working: a tool one
// of its subagents finished moved it on. Nothing is typed then.
func TestSendNotTypedUnderAPrompt(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	mainHook(t, srv, ts, main, claude.Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Use Bash?"})
	mainHook(t, srv, ts, main, claude.Event{Name: "PostToolUse", ToolName: "Read", AgentID: "a1"})
	if got := state(ts, main); got != claude.Working {
		t.Fatalf("main is %q", got)
	}
	holdsCard(t, srv, tab, addCard(t, srv, tab, map[string]any{"title": "Retry"}))
	stillTyped(t, srv, main, out, "")
}

// A delivery queued for main keeps it going after its Stop, so a permission
// prompt can come up with no new prompt first. A card sent then is held.
func TestSendHeldWhenAStopKeepsMainGoing(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	queue(t, srv, main, "d3", "go on", "")
	if a := hookReply(t, srv, main, pidOf(ts, main), claude.Event{Name: "Stop", SessionID: "s-main"}); a.Block != "go on" {
		t.Fatalf("the stop was answered %+v", a)
	}
	mainHook(t, srv, ts, main, claude.Event{Name: "PreToolUse", ToolName: "Bash"})
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	stillTyped(t, srv, main, out, "")
	stop(t, srv, ts, main)
	want := boardPrompt(card) + "\n"
	eventually(t, 10*time.Second, "the card at the next stop", func() bool { return typed(out) == want })
	stillTyped(t, srv, main, out, want)
}

// Two held cards go one to a stop, the one that has waited longest first,
// and sending one again doesn't lose it its place.
func TestHeldCardsGoInOrder(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	first := addCard(t, srv, tab, map[string]any{"title": "First"})
	second := addCard(t, srv, tab, map[string]any{"title": "Second"})
	holdsCard(t, srv, tab, second)
	holdsCard(t, srv, tab, first)
	holdsCard(t, srv, tab, second)
	stop(t, srv, ts, main)
	want := boardPrompt(second) + "\n"
	eventually(t, 10*time.Second, "the card sent first", func() bool { return typed(out) == want })
	stillTyped(t, srv, main, out, want)
	if !cardNow(t, srv, tab, first.ID).Waiting {
		t.Fatal("the other card no longer waits")
	}
	begin(t, srv, ts, main)
	stop(t, srv, ts, main)
	want += boardPrompt(first) + "\n"
	eventually(t, 10*time.Second, "the other card at the next stop", func() bool { return typed(out) == want })
}

// A card sent in the moment after main stops doesn't go ahead of one that
// waited for the stop.
func TestSendAtTheStopGoesAfterHeldCards(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	first := addCard(t, srv, tab, map[string]any{"title": "First"})
	second := addCard(t, srv, tab, map[string]any{"title": "Second"})
	holdsCard(t, srv, tab, first)
	// Main's record says done before the server has been told.
	changeClaude(ts, main, func(c *claude.Session) { c.State, c.Since = claude.Done, time.Now() })
	holdsCard(t, srv, tab, second)
	want := boardPrompt(first) + "\n"
	eventually(t, 10*time.Second, "the card that waited", func() bool { return typed(out) == want })
	stillTyped(t, srv, main, out, want)
}

// A card typed at a stop is that stop's: another sent before main has
// started on it waits for the next.
func TestSendAfterASendWaits(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	stop(t, srv, ts, main)
	first := addCard(t, srv, tab, map[string]any{"title": "First"})
	second := addCard(t, srv, tab, map[string]any{"title": "Second"})
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": first.ID}, nil); fail != "" {
		t.Fatal(fail)
	}
	holdsCard(t, srv, tab, second)
	eventually(t, 10*time.Second, "the first card", func() bool { return typed(out) != "" })
	stillTyped(t, srv, main, out, boardPrompt(first)+"\n")
	begin(t, srv, ts, main)
	stop(t, srv, ts, main)
	want := boardPrompt(first) + "\n" + boardPrompt(second) + "\n"
	eventually(t, 10*time.Second, "the second at the next stop", func() bool { return typed(out) == want })
}

// A held card that is deleted, moved or taken isn't sent, even once it is
// back as it was.
func TestHeldCardStopsWaiting(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   string
		args []map[string]any
	}{
		{"deleted", "board-delete", []map[string]any{{}}},
		{"moved to another project", "board-move", []map[string]any{{"project": "one"}}},
		{"moved", "board-update", []map[string]any{{"column": "doing"}}},
		{"moved and back", "board-update", []map[string]any{{"column": "done"}, {"column": "todo"}}},
		{"taken", "board-update", []map[string]any{{"take": true}}},
		{"taken and left", "board-update", []map[string]any{{"take": true}, {"take": false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, tab, main, out := heldServer(t)
			if tc.op == "board-move" { // to another project of the same repo
				for _, name := range []string{"AB-642", "One"} {
					p, err := srv.work.Create(name, "", time.Unix(1, 0))
					must(t, err)
					must(t, os.MkdirAll(paths.ProjectDir(p.ID), 0o700))
					must(t, srv.work.SetRepo(p.ID, "/r"))
				}
			}
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			holdsCard(t, srv, tab, card)
			for _, args := range tc.args {
				args["id"] = card.ID
				var got board.Card
				var into any = &got
				if tc.op == "board-delete" {
					into = nil
				}
				if fail := boardCall(t, srv, tc.op, tab, args, into); fail != "" || got.Waiting {
					t.Fatalf("%v: %+v, %q", args, got, fail)
				}
			}
			stop(t, srv, ts, main)
			stillTyped(t, srv, main, out, "")
		})
	}
}

// An edited card still waits, and goes with its new text.
func TestHeldCardSentAsEdited(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	var edited board.Card
	if fail := boardCall(t, srv, "board-update", tab, map[string]any{"id": card.ID, "title": "Retry twice", "notes": "Then stop."}, &edited); fail != "" || !edited.Waiting {
		t.Fatalf("edited %+v, %q", edited, fail)
	}
	stop(t, srv, ts, main)
	eventually(t, 10*time.Second, "the new text", func() bool { return typed(out) == boardPrompt(edited)+"\n" })
}

// What A has half typed when main stops keeps the card waiting for the stop
// after.
func TestHeldCardWaitsOutADraft(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	srv.drafting(main, true)
	stop(t, srv, ts, main)
	stillTyped(t, srv, main, out, "")
	if !cardNow(t, srv, tab, card.ID).Waiting {
		t.Fatal("the card no longer waits")
	}
	srv.keyTyped(main, uv.Key{Code: uv.KeyEnter}) // A sent it
	begin(t, srv, ts, main)
	stop(t, srv, ts, main)
	eventually(t, 10*time.Second, "the card at the next stop", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// A forum post and a held card at one stop: only the card is typed, also
// when the post comes as main stops. The post is left for main's hook.
func TestHeldCardBeforeAForumWake(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("post as it stops %v", late), func(t *testing.T) {
			srv, ts, tab, main, out := heldServer(t)
			card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
			holdsCard(t, srv, tab, card)
			post := func() work.Post {
				p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1B1"}, Kind: "status", Text: "Done", Affects: []string{"main"}})
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			var p work.Post
			if late {
				// Main's record says done before the server has been told.
				changeClaude(ts, main, func(c *claude.Session) { c.State, c.Since = claude.Done, time.Now() })
				p = post()
				srv.claudeMoved(main, claude.Event{Name: "Stop"}, claude.Working, claude.Done)
			} else {
				p = post()
				stop(t, srv, ts, main)
			}
			want := boardPrompt(card) + "\n"
			eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == want })
			stillTyped(t, srv, main, out, want)
			if got := srv.unseenPosts(main); len(got) != 1 || got[0].ID != p.ID {
				t.Fatalf("waiting for the hook: %+v, want %s", got, p.ID)
			}
		})
	}
}

// A card that missed its stop, to a draft since cleared, waits for the next
// without keeping a forum post from waking main.
func TestForumWakeAfterAHeldCardStays(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	srv.drafting(main, true)
	stop(t, srv, ts, main)
	stillTyped(t, srv, main, out, "")
	srv.drafting(main, false) // A cleared it with ctrl+c
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1B1"}, Kind: "status", Text: "Done", Affects: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	want := wakeText(p) + "\n"
	eventually(t, 10*time.Second, "the wake", func() bool { return typed(out) == want })
	// The wake has this stop: the card sent again now still waits.
	holdsCard(t, srv, tab, card)
	stillTyped(t, srv, main, out, want)
}

// A wake that claimed the stop and then typed nothing lets a card that was
// sent in between go.
func TestHeldCardGoesWhenAWakeLetsGo(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	stop(t, srv, ts, main)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	c := pipeClient(t, srv) // A is looking at main, so the wake types nothing
	c.hello()
	c.show(main, 80, 24, main)
	eventually(t, 10*time.Second, "the window to show main", func() bool { return srv.shownInWindow(main) })
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	if !srv.claimStart(main) {
		t.Fatal("main was already claimed")
	}
	holdsCard(t, srv, tab, card)
	stillTyped(t, srv, main, out, "")
	srv.typeWake(pf, ts.Get(main).Record, work.Post{ID: "p1", Kind: "status", Text: "Done"})
	eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// Main's next turn can start between a send seeing it done and claiming it.
// The claim is let go then, so the card is held and goes at the next stop.
// Holding the held-cards lock stops cardFirst, which runs between the two.
func TestSendLetsGoOfItsClaimWhenMainStartsFirst(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	stop(t, srv, ts, main)
	time.Sleep(100 * time.Millisecond) // the stop has been dealt with
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	srv.heldMu.Lock()
	sent := make(chan string, 1)
	var got board.Card
	go func() { sent <- boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, &got) }()
	time.Sleep(300 * time.Millisecond) // the send is at cardFirst
	begin(t, srv, ts, main)
	srv.heldMu.Unlock()
	if fail := <-sent; fail != "" {
		t.Fatal(fail)
	}
	if !got.Waiting {
		t.Fatalf("the send answered %+v, want the card held", got)
	}
	if srv.wakeFactsOf(main).Starting {
		t.Fatal("main is still marked as starting")
	}
	stillTyped(t, srv, main, out, "")
	stop(t, srv, ts, main)
	want := boardPrompt(card) + "\n"
	eventually(t, 10*time.Second, "the card once main stopped", func() bool { return typed(out) == want })
}

// Main can stop between a send seeing it at work and the card being held:
// the card goes then, not at the stop after.
func TestCardHeldJustAfterTheStopIsSent(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	stop(t, srv, ts, main)
	time.Sleep(100 * time.Millisecond) // the stop has been dealt with
	b, err := srv.boardFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	got, err := srv.holdCard(b, forumProject, main, card)
	if err != nil {
		t.Fatal(err)
	}
	if got.Waiting || got.Column != board.Doing || got.On != "main" {
		t.Fatalf("the answer is %+v", got)
	}
	eventually(t, 10*time.Second, "the card", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// Sends as main stops, at any moment, are typed once each stop and never
// left behind.
func TestSendsAsMainStops(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	main, out := boxedTab(t, ts, dir, "main", emptyBox) // so 15 cards don't push the box off its screen
	want := 0
	for n := range 15 {
		card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
		done := make(chan string, 1)
		go func() { done <- boardCall(t, srv, "board-send", tab, map[string]any{"id": card.ID}, nil) }()
		time.Sleep(time.Duration(n) * 200 * time.Microsecond)
		stop(t, srv, ts, main)
		if fail := <-done; fail != "" {
			t.Fatal(fail)
		}
		want++
		eventually(t, 10*time.Second, "the card", func() bool { return strings.Count(typed(out), "The user sent you card") == want })
		eventually(t, 10*time.Second, "the card to be main's", func() bool { return cardNow(t, srv, tab, card.ID).On == "main" })
		begin(t, srv, ts, main)
	}
	if got := strings.Count(typed(out), "The user sent you card"); got != want {
		t.Fatalf("typed %d cards, want %d", got, want)
	}
}

// Held cards are the project's: a new main agent gets them when it first
// stops.
func TestHeldCardsGoToANewMain(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	ts.Close(main)
	eventually(t, 10*time.Second, "main to close", func() bool { return ts.Get(main) == nil })
	if !cardNow(t, srv, tab, card.ID).Waiting {
		t.Fatal("the card stopped waiting when main closed")
	}
	next, nextOut := mainTab(t, ts, t.TempDir(), claude.Working)
	stop(t, srv, ts, next)
	eventually(t, 10*time.Second, "the new main to get it", func() bool { return typed(nextOut) == boardPrompt(card)+"\n" })
	if got := typed(out); got != "" {
		t.Fatalf("the old main got %q", got)
	}
}

// Archiving a project drops its held cards.
func TestArchivingDropsHeldCards(t *testing.T) {
	srv, ts, tab, main, _ := heldServer(t)
	if _, err := srv.work.Create("AB-642", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	if err := srv.archiveProject(forumProject, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "its tabs to close", func() bool { return ts.Get(main) == nil && ts.Get(tab) == nil })
	if again := boardTab(t, ts, t.TempDir()); cardNow(t, srv, again, card.ID).Waiting {
		t.Fatal("the card still waits")
	}
}

// A card that waits for main still goes to it after a restart, once, and one
// that has gone isn't sent again.
func TestHeldCardsLastThroughARestart(t *testing.T) {
	srv, ts, tab, main, out := heldServer(t)
	first := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	second := addCard(t, srv, tab, map[string]any{"title": "Search"})
	holdsCard(t, srv, tab, first)
	holdsCard(t, srv, tab, second)

	again := newServer(ts, "")
	if !cardNow(t, again, tab, first.ID).Waiting || !cardNow(t, again, tab, second.ID).Waiting {
		t.Fatal("a card stopped waiting over the restart")
	}
	setState(ts, main, claude.Done) // while no server listened
	again.cameBackAsleep(main)
	eventually(t, 10*time.Second, "main to get the first", func() bool { return typed(out) == boardPrompt(first)+"\n" })
	again.close()

	last := newServer(ts, "")
	t.Cleanup(last.close)
	if cardNow(t, last, tab, first.ID).Waiting || !cardNow(t, last, tab, second.ID).Waiting {
		t.Fatal("after another restart the wrong card waits")
	}
	last.dropHeld(forumProject, second.ID)
	if _, err := os.Stat(heldFile()); !os.IsNotExist(err) {
		t.Fatalf("the file is still there with none waiting: %v", err)
	}
}
