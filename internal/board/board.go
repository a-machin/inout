// Package board is a project's board of cards (todo, doing, done), kept in
// board.json beside the forum.
package board

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

const (
	Todo  = "todo"
	Doing = "doing"
	Done  = "done"

	// MaxTitle and MaxNotes are the characters kept of each: any more is cut.
	MaxTitle = 200
	MaxNotes = 2000
)

// Columns are the board's columns, left to right.
var Columns = []string{Todo, Doing, Done}

// UnknownColumn is what a column that isn't one of Columns gets.
func UnknownColumn(name string) error {
	return fmt.Errorf("unknown column %q: it's todo, doing or done", name)
}

// ErrNoCard is what Update and Delete give for an id that isn't on the board.
var ErrNoCard = errors.New("no such card")

// ErrChanged is what Update gives for a card whose title or notes are no
// longer what the change was made to.
var ErrChanged = errors.New("the card has just been changed by someone else")

// Unreadable is how the error starts when the board's file is there but can't
// be read. Nothing is written over such a file: the cards may still be in it.
const Unreadable = "The board's file can't be read"

// From says who added a card, in the same shape as the forum's. A's own
// cards have Key "A" and no Tab.
type From struct {
	Tab   string `json:"tab"`
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Users is whether it's the user, and not a session.
func (f From) Users() bool { return f.Key == "A" && f.Tab == "" }

// Name is who added a card as the forum says it: "A" only for A's own (key A
// and no tab), otherwise the key and title. A session whose key and title
// come out as A anyway is called "session A"; with neither it is "someone".
func (f From) Name() string {
	if f.Users() {
		return "A"
	}
	name := strings.TrimSpace(f.Key + " " + f.Title)
	switch {
	case name == "":
		return "someone"
	case strings.EqualFold(name, "A"):
		return "session " + name
	}
	return name
}

// Card is one card on the board.
type Card struct {
	ID     string `json:"id"`              // "b1", "b2", ... per project, never reused
	Title  string `json:"title"`           // one line
	Notes  string `json:"notes,omitempty"` // a few lines
	Column string `json:"column"`          // todo, doing or done
	By     From   `json:"by"`              // who added it
	On     string `json:"on,omitempty"`    // key of who's on it, "" nobody
	Added  int64  `json:"added"`           // unix s
	Moved  int64  `json:"moved"`           // last column change, unix s (= Added at first)
	Edited int64  `json:"edited,omitempty"`
	// Was is what the card was called on the board it was moved from, such as
	// "inout/b5", "" for one that has always been here.
	Was string `json:"was,omitempty"`
	// Waiting is set only in the server's answers: the card goes to the main
	// agent when it next stops. It is never written to the file.
	Waiting bool `json:"waiting,omitempty"`
}

// Sent is the answer to sending a card to the main agent: the card as it then
// is. Cleared is set when it waits only because A has just cleared the main
// agent, so it goes in a moment.
type Sent struct {
	Card
	Cleared bool `json:"cleared,omitempty"`
}

// Change is an update to a card; a nil field is left as it is.
// Mover, when a change moves a card to doing and nobody is on it, is who
// goes on it (unless On says otherwise); the store settles it under its lock
// so two movers can't both be put on one card. Leaver, when On is "", is who
// comes off: somebody else on the card stays. "" takes anyone off.
type Change struct {
	Column, Title, Notes, On *string
	Mover                    string
	Leaver                   string
	// Was is the title and notes the change was made to. A card that has
	// others by now keeps them (ErrChanged). Only what the change is to
	// counts, and nil is any.
	Was *Text
}

// Text is what a card says.
type Text struct {
	Title string `json:"title"`
	Notes string `json:"notes"`
}

// Board is a project's cards. It is safe for concurrent use, but only one
// process should write the file.
type Board struct {
	path   string
	mu     sync.Mutex
	logged string // the failed read last logged, until a read works

	// got is the board as the file had it when it was last read, and gotAt
	// the file then. The board tab asks every second, so it's only read again
	// once the file is another.
	got   file
	gotAt stamp
}

// stamp tells one state of a file from another. A chmod can change whether
// it can be read, and changes only the mode.
type stamp struct {
	mod  int64
	size int64
	mode os.FileMode
}

// stampOf is the stamp of the file at path, zero for none.
func stampOf(path string) stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{fi.ModTime().UnixNano(), fi.Size(), fi.Mode()}
}

// file is board.json: the next id to give out, so a deleted card's id is
// never used again, the cards in the order they were added, and the deleted
// ones in the order they were deleted.
type file struct {
	Next    int    `json:"next"`
	Cards   []Card `json:"cards"`
	Deleted []Gone `json:"deleted,omitempty"`
}

// Open opens the board in projectDir, which need not have a file yet.
func Open(projectDir string) (*Board, error) {
	return &Board{path: filepath.Join(projectDir, "board.json")}, nil
}

// Add puts c on the board with the next id, now as when it was added and
// moved, and todo as its column if it has none. An empty title or an unknown
// column is refused and nothing is written.
func (b *Board) Add(c Card, now time.Time) (Card, error) {
	if c.Column == "" {
		c.Column = Todo
	}
	if !validColumn(c.Column) {
		return Card{}, UnknownColumn(c.Column)
	}
	c.Title = oneLine(c.Title)
	if c.Title == "" {
		return Card{}, errors.New("a card needs a title")
	}
	c.Notes = cut(c.Notes, MaxNotes)
	c.Waiting = false // the server's to say, never kept
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := b.readToChange()
	if err != nil {
		return Card{}, err
	}
	c.ID = "b" + strconv.Itoa(f.Next)
	c.Added, c.Moved, c.Edited = now.Unix(), now.Unix(), 0
	f.Next++
	f.Cards = append(f.Cards, c)
	if err := b.write(f); err != nil {
		return Card{}, err
	}
	return c, nil
}

// Update applies ch to the card with id. Changing the column sets Moved, and
// moving to todo from another column clears On whatever ch says (a card
// already in todo can be taken and keeps its On); moving to doing with
// nobody on it puts ch.Mover on it, unless ch.On says who; a new title or
// notes sets Edited. Nothing is written if any part of ch is refused.
func (b *Board) Update(id string, ch Change, now time.Time) (Card, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := b.readToChange()
	if err != nil {
		return Card{}, err
	}
	i := indexOf(f.Cards, id)
	if i < 0 {
		return Card{}, ErrNoCard
	}
	c := f.Cards[i]
	if was := ch.Was; was != nil && (ch.Title != nil && was.Title != c.Title || ch.Notes != nil && was.Notes != c.Notes) {
		return Card{}, ErrChanged
	}
	toTodo := false
	if ch.Column != nil {
		if !validColumn(*ch.Column) {
			return Card{}, UnknownColumn(*ch.Column)
		}
		if *ch.Column != c.Column {
			toTodo = *ch.Column == Todo
			c.Column, c.Moved = *ch.Column, now.Unix()
		}
	}
	if ch.Title != nil {
		t := oneLine(*ch.Title)
		if t == "" {
			return Card{}, errors.New("a card needs a title")
		}
		c.Title, c.Edited = t, now.Unix()
	}
	if ch.Notes != nil {
		c.Notes, c.Edited = cut(*ch.Notes, MaxNotes), now.Unix()
	}
	switch {
	case ch.On != nil && *ch.On == "" && ch.Leaver != "" && c.On != "" && c.On != ch.Leaver:
		return Card{}, fmt.Errorf("%s is on that card, and you're not", c.On)
	case ch.On != nil:
		c.On = strings.TrimSpace(*ch.On)
	case ch.Column != nil && *ch.Column == Doing && c.On == "":
		c.On = strings.TrimSpace(ch.Mover)
	}
	if toTodo {
		c.On = ""
	}
	f.Cards[i] = c
	if err := b.write(f); err != nil {
		return Card{}, err
	}
	return c, nil
}

// List gives the cards that match search (see Matches) and are in column
// ("" for every column). They come in column order, and within a column todo
// and doing are oldest added first, done newest moved first.
func (b *Board) List(search, column string) ([]Card, error) {
	b.mu.Lock()
	f, err := b.read()
	b.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("%s: %s", Unreadable, b.path)
	}
	var out []Card
	for _, col := range Columns {
		if column != "" && column != col {
			continue
		}
		var in []Card
		for _, c := range f.Cards {
			if c.Column == col && Matches(c, search) {
				in = append(in, c)
			}
		}
		sort.SliceStable(in, func(i, j int) bool {
			if col == Done {
				return in[i].Moved > in[j].Moved
			}
			return in[i].Added < in[j].Added
		})
		out = append(out, in...)
	}
	return out, nil
}

// Counts is how many cards are in each column: none while the file can't be
// read.
func (b *Board) Counts() (todo, doing, done int) {
	b.mu.Lock()
	f, _ := b.read()
	b.mu.Unlock()
	for _, c := range f.Cards {
		switch c.Column {
		case Todo:
			todo++
		case Doing:
			doing++
		case Done:
			done++
		}
	}
	return todo, doing, done
}

// Matches is true when every word of search, case ignored, is in the card's
// id, title, notes, adder's key, On or Was. An empty search matches every card.
func Matches(c Card, search string) bool {
	words := strings.Fields(strings.ToLower(search))
	if len(words) == 0 {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{c.ID, c.Title, c.Notes, c.By.Key, c.On, c.Was}, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// readToChange is read for a change to the board, with the error a change is
// refused with. The caller holds the lock.
func (b *Board) readToChange() (file, error) {
	f, err := b.read()
	if err != nil {
		return f, fmt.Errorf("%s, so nothing was changed: %s", Unreadable, b.path)
	}
	return f, nil
}

// read gives the board as the file has it. A missing or empty file is an
// empty board. Any other that can't be read is an error, with the cause
// logged once for each change of the file, as the board is read every
// second. The caller holds the lock.
func (b *Board) read() (file, error) {
	at := stampOf(b.path)
	if at != (stamp{}) && at == b.gotAt {
		return file{Next: b.got.Next, Cards: slices.Clone(b.got.Cards), Deleted: slices.Clone(b.got.Deleted)}, nil
	}
	b.gotAt = stamp{}
	f := file{Next: 1}
	data, err := os.ReadFile(b.path)
	if os.IsNotExist(err) {
		b.logged = ""
		return f, nil
	}
	if err == nil && len(data) > 0 {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		b.logOnce(err)
		return file{}, err
	}
	b.logged = ""
	// Ids stay ahead of every card, even if the file's counter is behind.
	ahead := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "b")); err == nil && n >= f.Next {
			f.Next = n + 1
		}
	}
	for i, c := range f.Cards {
		f.Cards[i].Waiting = false // never the file's to say
		ahead(c.ID)
	}
	for _, g := range f.Deleted {
		ahead(g.ID)
	}
	if f.Next < 1 {
		f.Next = 1
	}
	b.got, b.gotAt = file{Next: f.Next, Cards: slices.Clone(f.Cards), Deleted: slices.Clone(f.Deleted)}, at
	return f, nil
}

// logOnce logs why the file can't be read, unless it has for the file as it
// is now. The caller holds the lock.
func (b *Board) logOnce(cause error) {
	now := cause.Error()
	if fi, err := os.Stat(b.path); err == nil {
		now += fmt.Sprint(fi.ModTime().UnixNano(), fi.Size())
	}
	if now != b.logged {
		b.logged = now
		log.Printf("board: can't read %s: %v", b.path, cause)
	}
}

func (b *Board) write(f file) error {
	if f.Cards == nil {
		f.Cards = []Card{}
	}
	b.gotAt = stamp{}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(b.path, data)
}

func indexOf(cards []Card, id string) int {
	for i, c := range cards {
		if c.ID == id {
			return i
		}
	}
	return -1
}

func validColumn(c string) bool {
	for _, x := range Columns {
		if c == x {
			return true
		}
	}
	return false
}

// oneLine turns every run of white space, new lines included, into one
// space, and cuts the result to the title limit, with no space left at the
// end if the cut fell on one.
func oneLine(s string) string {
	return strings.TrimSpace(cut(strings.Join(strings.Fields(s), " "), MaxTitle))
}

// cut keeps at most n runes of s.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
