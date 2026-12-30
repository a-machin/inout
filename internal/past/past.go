// Package past keeps what tabs' screens showed a while ago, in memory and
// nowhere else: a screen can have a password on it. Nothing here writes a file
// or a log, and nothing that does may be given what it holds.
package past

import (
	"hash/maphash"
	"slices"
	"sync"
	"time"
)

// Limits are how much is kept.
type Limits struct {
	Tab int           // bytes for one tab
	All int           // bytes for all of them, the oldest going first
	For time.Duration // how far back
}

var Usual = Limits{Tab: 4 << 20, All: 100 << 20, For: 10 * time.Minute}

// A chunk is some screens in a row, which go together. A new one is begun once
// it has this much or covers this long, so what goes at once is little.
const (
	chunkBytes = 64 << 10
	chunkFor   = 30 * time.Second
	lookEvery  = 5 * time.Second // more than there is between two calls of Forget
)

// Store is the past screens of every tab.
type Store struct {
	mu     sync.Mutex // guards everything in the store and its tabs
	limits Limits
	tabs   map[*Tab]bool // those that hold something
	size   int
	seen   int64 // the latest look at the clock
}

func New(l Limits) *Store { return &Store{limits: l, tabs: map[*Tab]bool{}} }

// Size is how many bytes are held.
func (s *Store) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

// Tab is one tab's past screens. They are numbered from 1 as they come, and
// a number is never used again.
type Tab struct {
	s      *Store
	chunks []*chunk // oldest first; the last is the one added to
	size   int
	newest int
	until  int64 // when the newest was last known to show, in milliseconds
	closed bool

	// For the chunk being added to: where a row's text is, by its hash, and
	// which text each row has now.
	known map[uint64]uint16
	now   []uint16
}

// chunk is the rows some screens had, each kept once, and what changed from
// each screen to the next. The first is a change from a blank screen.
type chunk struct {
	first      int // its first screen's number
	rows, cols int
	text       []byte
	ends       []uint32 // where each row's text ends; the first is empty
	changes    []change
	steps      []step
	counted    int // what it's down for in the sizes
	room       int // how much it may come to
}

type change struct{ row, text uint16 }

type step struct {
	at  int64 // in milliseconds
	end uint32
}

var seed = maphash.MakeSeed()

func (s *Store) Tab() *Tab { return &Tab{s: s} }

// Keep adds the screen rows, drawn at at for cols columns and there until now,
// unless it's what the last one was. The rows are copied.
func (t *Tab) Keep(at, now time.Time, cols int, rows []string) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	if t.closed || len(rows) == 0 || len(rows) > 1<<15 {
		return
	}
	t.s.look(now)
	at = earlier(at, now)
	t.until = now.UnixMilli()
	if t.same(cols, rows) {
		return
	}
	c := t.open(now, cols, len(rows))
	t.newest++
	t.add(c, at.UnixMilli(), rows)
	t.s.trim(t, now)
}

// add puts a screen at the end of c, the chunk being added to.
func (t *Tab) add(c *chunk, at int64, rows []string) {
	for y, row := range rows {
		if id := t.textOf(c, row); id != t.now[y] {
			c.changes = append(c.changes, change{uint16(y), id})
			t.now[y] = id
		}
	}
	c.steps = append(c.steps, step{at, uint32(len(c.changes))})
	size := c.size() + len(t.known)*knownBytes
	if len(c.steps) == 1 {
		// Room for a few of what may be a screen of colours.
		c.room = max(chunkBytes, min(8*size, t.s.limits.Tab/4))
	}
	t.count(c, size)
}

// same reports whether the last screen kept was rows, cols wide.
func (t *Tab) same(cols int, rows []string) bool {
	if len(t.chunks) == 0 {
		return false
	}
	c := t.chunks[len(t.chunks)-1]
	if c.cols != cols || c.rows != len(rows) {
		return false
	}
	for y, row := range rows {
		if string(c.row(t.now[y])) != row {
			return false
		}
	}
	return true
}

// Showed notes that the newest screen still showed at now. It reports false
// if none is held.
func (t *Tab) Showed(now time.Time) bool {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.until = now.UnixMilli()
	return len(t.chunks) > 0 || t.closed
}

// open is the chunk to add a screen to at now.
func (t *Tab) open(now time.Time, cols, rows int) *chunk {
	if n := len(t.chunks); n > 0 {
		c := t.chunks[n-1]
		took := now.UnixMilli() - c.steps[0].at
		if c.rows == rows && c.cols == cols && c.size() < c.room && len(c.ends)+rows < 1<<16 &&
			took >= 0 && took < chunkFor.Milliseconds() {
			return c
		}
	}
	return t.begin(t.newest+1, cols, rows)
}

// begin starts a chunk whose first screen is number first.
func (t *Tab) begin(first, cols, rows int) *chunk {
	if n := len(t.chunks); n > 0 {
		c := t.chunks[n-1]
		// Without the room they had to grow. What a clone has over is counted.
		c.text, c.ends = slices.Clone(c.text), slices.Clone(c.ends)
		c.changes, c.steps = slices.Clone(c.changes), slices.Clone(c.steps)
		t.count(c, c.size())
	}
	c := &chunk{first: first, rows: rows, cols: cols, ends: []uint32{0}}
	t.chunks = append(t.chunks, c)
	t.s.tabs[t] = true
	t.known, t.now = map[uint64]uint16{}, make([]uint16, rows)
	return c
}

// setApart moves the newest screen to a chunk of its own once the one it's in
// is chunkFor old, so that those before it go when they should however long it
// stays.
func (t *Tab) setApart(now time.Time) {
	if len(t.chunks) == 0 {
		return
	}
	c := t.chunks[len(t.chunks)-1]
	last := len(c.steps) - 1
	took := now.UnixMilli() - c.steps[0].at
	if last == 0 || took >= 0 && took < chunkFor.Milliseconds() {
		return
	}
	at, rows := c.steps[last].at, make([]string, c.rows)
	for y, id := range t.now {
		rows[y] = string(c.row(id))
	}
	c.steps = c.steps[:last]
	c.changes = c.changes[:c.steps[last-1].end]
	t.add(t.begin(t.newest, c.cols, c.rows), at, rows)
}

// textOf is row's number in c, which it's added to if it isn't there.
func (t *Tab) textOf(c *chunk, row string) uint16 {
	if row == "" {
		return 0
	}
	h := maphash.String(seed, row)
	id, ok := t.known[h]
	if ok && string(c.row(id)) == row {
		return id
	}
	c.text = append(c.text, row...)
	c.ends = append(c.ends, uint32(len(c.text)))
	id = uint16(len(c.ends) - 1)
	t.known[h] = id
	return id
}

func (c *chunk) row(id uint16) []byte {
	if id == 0 {
		return nil
	}
	return c.text[c.ends[id-1]:c.ends[id]]
}

const (
	knownBytes = 40  // a row in a Tab's known, with the map's room to spare
	chunkSelf  = 256 // a chunk with nothing in it
)

func (c *chunk) size() int {
	return chunkSelf + cap(c.text) + 4*cap(c.ends) + 4*cap(c.changes) + 16*cap(c.steps)
}

func (t *Tab) count(c *chunk, size int) {
	t.size += size - c.counted
	t.s.size += size - c.counted
	c.counted = size
}

// look notes the time, and lets go of everything when the clock was put back:
// all of it would stay for that much longer. Forget is called often enough that
// no more than lookEvery is missed.
func (s *Store) look(now time.Time) {
	ms := now.UnixMilli()
	if ms < s.seen-lookEvery.Milliseconds() {
		for t := range s.tabs {
			t.empty()
		}
	}
	s.seen = ms
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// empty lets go of all of t's chunks.
func (t *Tab) empty() {
	for len(t.chunks) > 0 {
		t.drop()
	}
}

// trim lets go of what is over the limits at now, when t may have more.
func (s *Store) trim(t *Tab, now time.Time) {
	t.forget(now)
	for t.size > s.limits.Tab {
		t.drop()
	}
	for s.size > s.limits.All {
		var oldest *Tab
		for o := range s.tabs {
			if oldest == nil || o.ended() < oldest.ended() {
				oldest = o
			}
		}
		oldest.drop()
	}
}

// drop lets go of t's oldest chunk.
func (t *Tab) drop() {
	t.count(t.chunks[0], 0)
	t.chunks[0] = nil
	t.chunks = t.chunks[1:]
	if len(t.chunks) == 0 {
		t.chunks, t.known, t.now = nil, nil, nil
		delete(t.s.tabs, t)
	}
}

// ended is when the last screen of t's oldest chunk stopped showing.
func (t *Tab) ended() int64 {
	if len(t.chunks) > 1 {
		return t.chunks[1].steps[0].at
	}
	return t.until
}

// forget lets go of the chunks that hold a screen last shown too long ago. The
// first in a chunk went up to chunkFor before its last.
func (t *Tab) forget(now time.Time) {
	t.setApart(now)
	most := (t.s.limits.For - chunkFor - lookEvery).Milliseconds()
	for len(t.chunks) > 0 {
		if now.UnixMilli()-t.ended() <= most {
			return
		}
		t.drop()
	}
}

// Forget lets go of what is too old by now, for a tab that writes nothing.
func (t *Tab) Forget(now time.Time) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.s.look(now)
	t.s.trim(t, now)
}

// Clear lets go of everything held.
func (t *Tab) Clear() {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.empty()
}

// Close lets go of everything, and keeps nothing from then on.
func (t *Tab) Close() {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.closed = true
	t.empty()
}

// Held is the numbers of the oldest and newest screens held, 0 for none.
func (t *Tab) Held() (oldest, newest int) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	return t.held()
}

func (t *Tab) held() (oldest, newest int) {
	if len(t.chunks) == 0 {
		return 0, 0
	}
	return t.chunks[0].first, t.newest
}

// Screen is one past screen, and the numbers of the oldest and newest held.
type Screen struct {
	Step           int
	At             time.Time // when it was drawn
	Cols           int
	Rows           []string
	Oldest, Newest int
}

// Get is screen number step.
func (t *Tab) Get(step int) (Screen, bool) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	return t.get(step)
}

func (t *Tab) get(step int) (Screen, bool) {
	oldest, newest := t.held()
	if step < oldest || step > newest || newest == 0 {
		return Screen{}, false
	}
	c, i := t.find(step)
	now := make([]uint16, c.rows)
	for _, ch := range c.changes[:c.steps[i].end] {
		now[ch.row] = ch.text
	}
	s := Screen{Step: step, At: time.UnixMilli(c.steps[i].at), Cols: c.cols, Rows: make([]string, c.rows), Oldest: oldest, Newest: newest}
	for y, id := range now {
		s.Rows[y] = string(c.row(id))
	}
	return s, true
}

func (t *Tab) find(step int) (*chunk, int) {
	i, exact := slices.BinarySearchFunc(t.chunks, step, func(c *chunk, step int) int { return c.first - step })
	if !exact {
		i--
	}
	return t.chunks[i], step - t.chunks[i].first
}

// Move is the screen by steps on from number from, then what showed ago on
// from that. Either can be less than 0, for back. A from of 0 is the newest, and
// one no longer held is the nearest that is. An ago goes at least one screen,
// and nothing goes past the ends.
func (t *Tab) Move(from, by int, ago time.Duration) (Screen, bool) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	oldest, newest := t.held()
	if newest == 0 {
		return Screen{}, false
	}
	if from == 0 {
		from = newest
	}
	to := max(min(max(min(from, newest), oldest)+by, newest), oldest)
	if ago != 0 {
		c, i := t.find(to)
		showed := t.showedAt(c.steps[i].at + ago.Milliseconds())
		if ago < 0 {
			to = max(min(showed, to-1), oldest)
		} else {
			to = min(max(showed, to+1), newest)
		}
	}
	return t.get(to)
}

// showedAt is the last screen drawn by at, or the oldest.
func (t *Tab) showedAt(at int64) int {
	step := t.chunks[0].first
	for _, c := range t.chunks {
		for i, s := range c.steps {
			if s.at > at {
				return step
			}
			step = c.first + i
		}
	}
	return step
}
