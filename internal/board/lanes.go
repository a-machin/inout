package board

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Lane is one project's cards on its repo's board.
type Lane struct {
	Project  string `json:"project"` // its id
	Name     string `json:"name"`
	Home     bool   `json:"home,omitempty"`     // the repo's home: cards about the repo itself
	Archived bool   `json:"archived,omitempty"` // here only as the user asked to see them
	Folded   bool   `json:"folded,omitempty"`
	Err      string `json:"error,omitempty"` // why its cards can't be read
	Cards    []Card `json:"cards"`           // in List's order
	// Now is what the sessions on its cards in progress are doing, by the
	// card's On: OnWorking or OnNeedsYou, and nothing for any other.
	Now map[string]string `json:"now,omitempty"`
}

// What a session on a card is doing, as Lane.Now says it.
const (
	OnWorking  = "working"
	OnNeedsYou = "needs_you"
)

// Lanes is a repo's board: the boards of its projects, shown together. A
// project with no repo is a board of one lane.
type Lanes struct {
	From  string `json:"from"` // the project the board tab was last opened from
	Lanes []Lane `json:"lanes"`
	// Unfinished is how many cards are in todo or doing in the repo's
	// archived projects, and Archived how many projects those are in.
	Unfinished int `json:"unfinished,omitempty"`
	Archived   int `json:"archived,omitempty"`
}

// Ref is how card id of project is named outside its own lane.
func Ref(project, id string) string { return project + "/" + id }

// SplitRef is the project and the card id in ref, the project "" for an id
// alone.
func SplitRef(ref string) (project, id string) {
	ref = strings.TrimSpace(ref)
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		return ref[:i], ref[i+1:]
	}
	return "", ref
}

// LastChange is when any of cards was last added, moved or edited, 0 for
// none.
func LastChange(cards []Card) int64 {
	var last int64
	for _, c := range cards {
		last = max(last, c.Added, c.Moved, c.Edited)
	}
	return last
}

// MoveTo moves the card with id to board to, in column ("" for the one it is
// in), and gives it as it is there: with to's next id, and Was saying what it
// was called on b, project's board. Keys are a project's own, so whoever was
// on it is taken off, unless that is the user and it doesn't go back to todo, and its adder's key says which
// project it is from. It is written to to before it is taken off b, so a stop
// between the two leaves two of it and never none. A move to
// doing puts mover on it when nobody is, as Update does. may is as for Delete.
func (b *Board) MoveTo(to *Board, id, project, column, mover string, may func(Card) error, now time.Time) (Card, error) {
	if b.path == to.path {
		return Card{}, errors.New("the card is on that board already")
	}
	if column != "" && !validColumn(column) {
		return Card{}, fmt.Errorf("unknown column %q", column)
	}
	first, second := b, to // always in one order, so two moves can't wait for each other
	if second.path < first.path {
		first, second = second, first
	}
	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()
	old, err := b.readToChange()
	if err != nil {
		return Card{}, err
	}
	next, err := to.readToChange()
	if err != nil {
		return Card{}, err
	}
	i := indexOf(old.Cards, id)
	if i < 0 {
		return Card{}, ErrNoCard
	}
	c := old.Cards[i]
	if may != nil {
		if err := may(c); err != nil {
			return Card{}, err
		}
	}
	c.ID, c.Was = "b"+strconv.Itoa(next.Next), Ref(project, id)
	c.Moved = now.Unix()
	toTodo := column == Todo && c.Column != Todo
	if column != "" {
		c.Column = column
	}
	if c.On != "A" || toTodo { // as Update does
		c.On = ""
	}
	if column == Doing && c.On == "" {
		c.On = mover
	}
	if c.By.Tab != "" && c.By.Key != "" && !strings.Contains(c.By.Key, "/") {
		c.By.Key = Ref(project, c.By.Key)
	}
	next.Next++
	next.Cards = append(next.Cards, c)
	if err := to.write(next); err != nil {
		return Card{}, err
	}
	old.Cards = append(old.Cards[:i], old.Cards[i+1:]...)
	if err := b.write(old); err != nil {
		next.Cards = next.Cards[:len(next.Cards)-1]
		if undo := to.write(next); undo != nil {
			return Card{}, fmt.Errorf("the card is now on both boards, as it couldn't be taken off the first: %w", err)
		}
		return Card{}, err
	}
	return c, nil
}
