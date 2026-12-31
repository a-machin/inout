package perflog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/machine"
)

// The kinds of line.
const (
	KindSlow   = "slow"   // one slow moment
	KindMinute = "minute" // all the figures of a minute that had one
	KindHour   = "hour"   // those of all the hour's minutes, added up
)

// Entry is a line of the log. Times are in milliseconds.
type Entry struct {
	At   time.Time `json:"at"` // when it ended
	From string    `json:"from"`
	PID  int       `json:"pid"`
	Kind string    `json:"kind"`

	// slow
	What string  `json:"what,omitempty"`
	Name string  `json:"name,omitempty"` // which, of its sort: InOut's own name for it
	Ms   float64 `json:"ms,omitempty"`
	// CPU is what this process used of the processor meanwhile, all of its
	// threads together, and PageIns what it had to read back from the disk.
	// Measured says they were asked for.
	CPU      float64 `json:"cpu,omitempty"`
	PageIns  int64   `json:"pageIns,omitempty"`
	Measured bool    `json:"measured,omitempty"`
	// The parts of what the user felt: handling it, waiting for the server or the
	// program to answer, waiting to draw, drawing, and the terminal taking it.
	Handle float64 `json:"handle,omitempty"`
	Answer float64 `json:"answer,omitempty"`
	Hold   float64 `json:"hold,omitempty"`
	Draw   float64 `json:"draw,omitempty"`
	Write  float64 `json:"write,omitempty"`
	// More is how many more keys and the like came before the first of
	// several was answered.
	More int `json:"more,omitempty"`
	// Keys, Wheels, Clicks and Pastes are how many of each several were.
	Keys   int `json:"keys,omitempty"`
	Wheels int `json:"wheels,omitempty"`
	Clicks int `json:"clicks,omitempty"`
	Pastes int `json:"pastes,omitempty"`
	// Tab is what sort of tab something the user did went to, when a program there
	// had to answer it: claude, codex, shell or other. Never which tab.
	Tab string `json:"tab,omitempty"`
	// Blank is how much of InOut opening had nothing on screen, and Steps where
	// all of it went.
	Blank float64 `json:"blank,omitempty"`
	Steps []Step  `json:"steps,omitempty"`
	// CutShort is that the next input came before it was on screen, so it may
	// have taken longer still.
	CutShort bool `json:"cutShort,omitempty"`
	// Unanswered is that InOut ended before it had opened. Logs from before
	// CutShort have it for that too.
	Unanswered bool `json:"unanswered,omitempty"`

	// slow and minute
	Mac *Mac `json:"mac,omitempty"`

	// minute and hour
	Secs     float64          `json:"secs,omitempty"`
	Start    time.Time        `json:"start,omitzero"` // of the hour, some of whose minutes may be in its other line
	Swapping bool             `json:"swapping,omitempty"`
	Times    map[string]Times `json:"times,omitempty"`
	Sent     map[string]Count `json:"sent,omitempty"`
}

// began is when it started.
func (e Entry) began() time.Time {
	switch e.Kind {
	case KindHour:
		return e.Start
	case KindMinute:
		return e.At.Add(-time.Duration(e.Secs * float64(time.Second)))
	}
	return e.At.Add(-time.Duration(e.Ms * float64(time.Millisecond)))
}

// Mac is the computer at the time. Sizes are in MB, In and Out a second.
type Mac struct {
	Load     float64 `json:"load"`
	Cores    int     `json:"cores"`
	Free     int     `json:"free"` // percent
	Pressure string  `json:"pressure"`
	SwapUsed float64 `json:"swapUsed"`
	In       float64 `json:"swapIn"`
	Out      float64 `json:"swapOut"`
}

func macOf(r, before machine.Reading) *Mac {
	in, out := r.Swapping(before)
	return &Mac{Load: round(r.Load), Cores: r.Cores, Free: r.Free, Pressure: r.Pressure, SwapUsed: round(float64(r.SwapUsed) / 1e6), In: round(in / 1e6), Out: round(out / 1e6)}
}

// Count is how many messages of a type went, and their size together.
type Count struct {
	N     int   `json:"n"`
	Bytes int64 `json:"bytes"`
}

// ranges are the ends of the ranges times are counted in; the last has none.
var ranges = [...]float64{1, 2, 4, 8, 16, 25, 33, 50, 75, 100, 150, 200, 300, 500, 1000, 2000, 5000}

// Times is how long one sort of thing took: how many, all together, the
// longest, and how many in each range, so that two can be added.
type Times struct {
	N   int                  `json:"n"`
	Sum float64              `json:"sum"`
	Max float64              `json:"max"`
	In  [len(ranges) + 1]int `json:"in"`
}

func (t *Times) add(d time.Duration) {
	v := float64(d) / float64(time.Millisecond)
	i := 0
	for i < len(ranges) && v > ranges[i] {
		i++
	}
	t.N++
	t.Sum += v
	t.Max = max(t.Max, v)
	t.In[i]++
}

// moveTo has one that took ms counted in o and no longer in t, and reports
// whether t had it. Max stays, as what the others took isn't known.
func (t *Times) moveTo(o *Times, ms float64) bool {
	var one Times
	one.add(time.Duration(ms * float64(time.Millisecond)))
	i := slices.Index(one.In[:], 1)
	if t.In[i] == 0 {
		return false
	}
	t.N, t.Sum = t.N-1, t.Sum-ms
	t.In[i]--
	o.Add(one)
	return true
}

// Add adds what o counted.
func (t *Times) Add(o Times) {
	t.N += o.N
	t.Sum += o.Sum
	t.Max = max(t.Max, o.Max)
	for i := range t.In {
		t.In[i] += o.In[i]
	}
}

// Under is the end of the range that share of them were done by, or the
// longest if that is less.
func (t Times) Under(share float64) float64 {
	left := int(math.Ceil(share * float64(t.N)))
	for i, n := range t.In {
		if left -= n; left <= 0 && t.N > 0 && i < len(ranges) {
			return min(ranges[i], t.Max)
		}
	}
	return t.Max
}

// Half is what half of them took at most.
func (t Times) Half() float64 { return t.Under(0.5) }

// MarshalJSON rounds, and leaves out the ranges after the last with any.
func (t Times) MarshalJSON() ([]byte, error) {
	in := t.In[:]
	for len(in) > 0 && in[len(in)-1] == 0 {
		in = in[:len(in)-1]
	}
	return json.Marshal(struct {
		N   int     `json:"n"`
		Sum float64 `json:"sum"`
		Max float64 `json:"max"`
		In  []int   `json:"in"`
	}{t.N, round(t.Sum), round(t.Max), in})
}

func ms(d time.Duration) float64 { return round(float64(d) / float64(time.Millisecond)) }

func round(f float64) float64 { return math.Round(f*10) / 10 }

// caller is who called what called this: a function of InOut's, without the
// folder of its package.
func caller() string {
	pc, _, _, ok := runtime.Caller(2)
	if !ok {
		return ""
	}
	name := runtime.FuncForPC(pc).Name()
	return name[strings.LastIndexByte(name, '/')+1:]
}

// Files are named after the hour they're for, in UTC so that none comes
// twice, and go after keepFor, or once there are over keepBytes of them. The
// hours' own lines are in a file a day, which only its age takes away: a bad
// evening leaves the days before it to compare with.
const (
	fileName  = "2006-01-02T15.jsonl"
	dayName   = "2006-01-02-hours.jsonl"
	keepFor   = 7 * 24 * time.Hour
	keepBytes = 8 << 20
	// cleanEvery is how much is written before the size is looked at again
	// within the hour.
	cleanEvery = 1 << 20
)

func fileFor(at time.Time) string { return at.UTC().Format(fileName) }

// write adds list to the hour's file in one go, so that lines from two
// processes never mix.
func (l *Log) write(at time.Time, list []Entry) {
	if len(list) == 0 {
		return
	}
	var b, hours bytes.Buffer
	for _, e := range list {
		enc := json.NewEncoder(&b)
		if e.Kind == KindHour {
			enc = json.NewEncoder(&hours)
		}
		e.At, e.From, e.PID = e.At.UTC().Truncate(time.Millisecond), l.o.Who, os.Getpid()
		if err := enc.Encode(e); err != nil {
			log.Printf("perflog: %v", err)
			return
		}
	}
	name := fileFor(at)
	err := os.MkdirAll(l.o.Dir, 0o700)
	if err == nil && (name != l.file || l.wrote > cleanEvery) {
		clean(l.o.Dir, at)
		l.file, l.wrote = name, 0
	}
	if err == nil {
		l.wrote += b.Len()
		err = errors.Join(appendTo(filepath.Join(l.o.Dir, name), b.Bytes()), appendTo(filepath.Join(l.o.Dir, at.UTC().Format(dayName)), hours.Bytes()))
	}
	if err != nil && !l.failed {
		log.Printf("perflog: %v", err) // once: a full disk would have it say so all day
		l.failed = true
	}
}

func appendTo(path string, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

// logFile is a file of the log: an hour's, or the hours' own lines of a day.
type logFile struct {
	path     string
	from, to time.Time // what is in it ended between these
	day      bool
}

// files are the log's in dir, oldest first.
func files(dir string) (list []logFile, err error) {
	all, err := os.ReadDir(dir) // in order of name, so of time
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, f := range all {
		path := filepath.Join(dir, f.Name())
		if at, err := time.Parse(fileName, f.Name()); err == nil {
			list = append(list, logFile{path, at, at.Add(time.Hour), false})
		} else if at, err := time.Parse(dayName, f.Name()); err == nil {
			list = append(list, logFile{path, at, at.AddDate(0, 0, 1), true})
		}
	}
	return list, err
}

// clean removes the files that are too old, and the oldest of too many.
func clean(dir string, now time.Time) {
	list, _ := files(dir)
	size := int64(0)
	for _, f := range slices.Backward(list) {
		if info, err := os.Stat(f.path); err == nil && !f.day {
			size += info.Size()
		}
		if now.Sub(f.to) > keepFor || !f.day && size > keepBytes {
			os.Remove(f.path)
		}
	}
}

// Load is every line in dir with any of its time between from and to, in
// the order they ended. One
// it can't read is passed over: the last may be half written.
func Load(dir string, from, to time.Time) ([]Entry, error) {
	list, err := files(dir)
	if err != nil {
		return nil, err
	}
	// A line is in the file for when it ended, up to an hour or so after it
	// began.
	const longest = 2 * time.Hour
	var out []Entry
	for _, file := range list {
		if file.from.After(to.Add(longest)) || file.to.Before(from) {
			continue
		}
		f, err := os.Open(file.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // it has just been cleared away
		}
		if err != nil {
			return nil, err
		}
		lines := bufio.NewScanner(f)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			var e Entry
			if json.Unmarshal(lines.Bytes(), &e) == nil && !e.At.Before(from) && !e.began().After(to) {
				out = append(out, e)
			}
		}
		f.Close()
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return a.At.Compare(b.At) })
	return out, nil
}
