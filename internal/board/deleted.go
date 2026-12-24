package board

import (
	"errors"
	"slices"
	"time"
)

// A deleted card is kept in the board's file for a while, so it can be brought
// back: the newest keptMax of them, for keptFor.
const (
	keptMax = 100
	keptFor = 30 * 24 * time.Hour
)

// ErrNotDeleted is what Restore gives for an id no kept card has.
var ErrNotDeleted = errors.New("no card deleted in the last 30 days has that id")

// Gone is a deleted card.
type Gone struct {
	Card
	Deleted int64 `json:"deleted"` // unix s
}

// Delete takes the card with id off the board and gives it as it was. Its id
// is not given out again, and Restore brings it back. may, when it isn't nil,
// says why whoever asks may not do this to the card as it is.
func (b *Board) Delete(id string, may func(Card) error, now time.Time) (Card, error) {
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
	if may != nil {
		if err := may(c); err != nil {
			return Card{}, err
		}
	}
	f.Cards = append(f.Cards[:i], f.Cards[i+1:]...)
	f.Deleted = append(kept(f.Deleted, now), Gone{Card: c, Deleted: now.Unix()})
	f.Deleted = f.Deleted[max(len(f.Deleted)-keptMax, 0):]
	return c, b.write(f)
}

// Restore puts a deleted card back as it was, if may allows it (see Delete).
func (b *Board) Restore(id string, may func(Card) error, now time.Time) (Card, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := b.readToChange()
	if err != nil {
		return Card{}, err
	}
	f.Deleted = kept(f.Deleted, now)
	i := len(f.Deleted) - 1 // the last deleted, should a file have two with one id
	for i >= 0 && f.Deleted[i].ID != id {
		i--
	}
	if i < 0 {
		return Card{}, ErrNotDeleted
	}
	c := f.Deleted[i].Card
	if may != nil {
		if err := may(c); err != nil {
			return Card{}, err
		}
	}
	if indexOf(f.Cards, id) >= 0 {
		return Card{}, errors.New("another card on the board has that id now")
	}
	f.Deleted = slices.Delete(f.Deleted, i, i+1)
	f.Cards = append(f.Cards, c)
	return c, b.write(f)
}

// Deleted gives the cards that can be brought back, the last deleted first.
func (b *Board) Deleted(now time.Time) ([]Gone, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := b.readToChange()
	if err != nil {
		return nil, err
	}
	gone := kept(f.Deleted, now)
	slices.Reverse(gone)
	return gone, nil
}

// kept is a copy of gone without those deleted longer than keptFor ago.
func kept(gone []Gone, now time.Time) []Gone {
	return slices.DeleteFunc(slices.Clone(gone), func(g Gone) bool { return now.Sub(time.Unix(g.Deleted, 0)) > keptFor })
}
