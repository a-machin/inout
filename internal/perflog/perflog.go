// Package perflog is InOut's log of its slow moments: what took too long,
// and what else was going on. The window and the server each keep one, all
// day, and inout perf reads them. It holds kinds, counts, sizes and times,
// the sort of tab a slow key went to among them, and never what was typed,
// shown or named: a name given to it is one from InOut's own code.
package perflog

import (
	"log"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/AaronMachin/inout/internal/machine"
)

// Who keeps a log.
const (
	Window = "window"
	Server = "server"
)

// What is a sort of thing that is timed.
type What uint8

const (
	// In the window. The first six are felt: from the window taking what
	// the user did to the terminal taking the drawing that answers it.
	Key     What = iota
	Click        // of the pointer
	Wheel        // one notch
	Paste        //
	Switch       // any of those that went to another tab
	Several      // keys and the like in a row, from the first until the program showed anything new
	Nothing      // a click, a notch or several of them that the program showed nothing new for within a second, by which
	Update       // handling one message, by its Go type
	Waited       // a message from the server, until the window took it
	Draw         // working out one drawing
	Write        // the terminal taking one thing it was given
	Busy         // a stretch with no break, in which a key would wait
	Opened       // InOut opening, from its process being made to its window being on screen
	// In the server.
	Message // handling one from a window, by type
	Call    // a call, by name; hook is Claude Code's
	Event   // something that happened to a tab, by kind
	Typed   // input to a tab, from being queued to being written to it
	Screen  // a tab's screen, from changing to being sent
	List    // working out what changed in the tab list
	Send    // one message going to a window, by type
	Lock    // one held, by who held it
	// In both.
	Command // a program InOut ran, by the program
	Late    // the log's own timer, by how much it was late
	whats
)

// sorts is each What's name in the log, and how long is slow.
var sorts = [whats]struct {
	name string
	slow time.Duration
}{
	Key:     {"key", 100 * time.Millisecond},
	Click:   {"click", 100 * time.Millisecond},
	Wheel:   {"wheel", 100 * time.Millisecond},
	Paste:   {"paste", 200 * time.Millisecond},
	Switch:  {"switch", 150 * time.Millisecond},
	Several: {"several", 250 * time.Millisecond},
	Nothing: {"nothing", time.Second},
	Update:  {"update", 50 * time.Millisecond},
	Waited:  {"waited", 100 * time.Millisecond},
	Draw:    {"draw", 50 * time.Millisecond},
	Write:   {"write", 50 * time.Millisecond},
	Busy:    {"busy", 250 * time.Millisecond},
	Opened:  {"open", time.Second},
	Message: {"message", 50 * time.Millisecond},
	Call:    {"call", 250 * time.Millisecond},
	Event:   {"event", 50 * time.Millisecond},
	Typed:   {"typed", 50 * time.Millisecond},
	Screen:  {"screen", 100 * time.Millisecond},
	List:    {"list", 50 * time.Millisecond},
	Send:    {"send", 50 * time.Millisecond},
	Lock:    {"lock", 50 * time.Millisecond},
	Command: {"command", time.Second},
	Late:    {"late", 500 * time.Millisecond},
}

func (w What) String() string { return sorts[w].name }

// Slow is how long w takes when it is slow.
func (w What) Slow() time.Duration { return sorts[w].slow }

const (
	every = 2 * time.Second // the timer: when what is slow is written, and the computer read
	// aMinute is how many slow moments of one sort are written in a minute, with
	// a key slow to draw and one slow to be answered being two.
	// After that only one over twice the worst so far is.
	aMinute = 3
	// aMinuteStalls is aMinute for the terminal's writes and a late timer: what
	// waited is only put down to those with a line.
	aMinuteStalls = 12
	// Swapping is how many bytes a second in or out of swap count as the
	// computer swapping, and troubled how many are worth a line by themselves.
	Swapping = 4e6
	troubled = 50e6
)

// Options are where a Log goes and what it goes by. Those left out are the
// real ones.
type Options struct {
	Dir, Who string
	Now      func() time.Time
	Usage    func() (cpu time.Duration, pageIns int64) // this process's so far
	Read     func() (machine.Reading, error)
	// All has everything written as slow, for the tests of what's in it.
	All bool
}

// Log is one process's. Its methods are the package's functions, on the one
// in use.
type Log struct {
	o Options

	mu      sync.Mutex
	pending []Entry               // slow, and still to be written
	now     figures               // this minute's
	written map[string]*writtenOf // this minute's, by sort and by which part took longest

	// Only the timer uses these.
	hour       [2]figures // since the last hour lines; [1] while swapping
	hourFrom   time.Time
	minuteAt   time.Time
	minuteFrom machine.Reading // the computer as the minute began
	last       machine.Reading // the last that could be read
	due        time.Time
	cpuFrom    time.Duration
	said       bool // this minute has a line
	file       string
	wrote      int // bytes, since the old files were last cleared away
	failed     bool
}

// writtenOf is how many slow moments of a sort were written, and the worst.
type writtenOf struct {
	n     int
	worst time.Duration
}

// figures are the counts of a stretch of time.
type figures struct {
	took [whats]Times
	sent map[string]*Count
	secs float64
	cpu  time.Duration
}

var (
	current atomic.Pointer[Log]
	stop    atomic.Pointer[func()]
)

// Stop ends the log Start began, for a process that is about to end where it
// is.
func Stop() {
	if f := stop.Load(); f != nil {
		(*f)()
	}
}

// Use makes l the log in use, or none with nil, until the func it gives back
// is called.
func Use(l *Log) (restore func()) {
	was := current.Swap(l)
	return func() { current.Store(was) }
}

// New is a Log that isn't in use, and whose timer isn't going.
func New(o Options) *Log {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Usage == nil {
		o.Usage = usage
	}
	if o.Read == nil {
		o.Read = machine.Read
	}
	l := &Log{o: o}
	l.now.sent = map[string]*Count{}
	l.written = map[string]*writtenOf{}
	for i := range l.hour {
		l.hour[i].sent = map[string]*Count{}
	}
	return l
}

// Start keeps a log for who in dir from now on, until the func it gives back or
// Stop is called.
// INOUT_PERF_LOG=off has it keep none, to measure what it costs.
func Start(dir, who string) func() {
	if os.Getenv("INOUT_PERF_LOG") == "off" {
		return func() {}
	}
	l := New(Options{Dir: dir, Who: who})
	restore := Use(l)
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		l.tick()
		t := time.NewTimer(every)
		defer t.Stop()
		for {
			select {
			case <-quit:
				l.finish()
				return
			case <-t.C:
				l.tick()
				t.Reset(every)
			}
		}
	}()
	end := sync.OnceFunc(func() {
		begun.Load().Done(false)
		restore()
		close(quit)
		<-done
	})
	stop.Store(&end)
	return end
}

func usage() (time.Duration, int64) {
	var r unix.Rusage
	if unix.Getrusage(unix.RUSAGE_SELF, &r) != nil {
		return 0, 0
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano()), int64(r.Majflt)
}

// Mark is the start of something timed.
type Mark struct {
	At  time.Time
	cpu time.Duration
	ins int64
}

// Now is the log's clock.
func Now() time.Time {
	if l := current.Load(); l != nil {
		return l.o.Now()
	}
	return time.Time{}
}

// Begin is now, for End.
func Begin() Mark {
	l := current.Load()
	if l == nil {
		return Mark{}
	}
	cpu, ins := l.o.Usage()
	return Mark{l.o.Now(), cpu, ins}
}

// End counts a w that began at m. name, which one of its sort it was, is
// written only if it was slow.
func End(w What, name string, m Mark) {
	if l := current.Load(); l != nil && !m.At.IsZero() {
		if d := l.o.Now().Sub(m.At); l.count(w, d) {
			l.slow(w, d, l.used(m, Entry{Name: name}))
		}
	}
}

// Updated is End for the window's handling of msg.
func Updated(msg any, m Mark) {
	if l := current.Load(); l != nil && !m.At.IsZero() {
		if d := l.o.Now().Sub(m.At); l.count(Update, d) {
			l.slow(Update, d, l.used(m, Entry{Name: reflect.TypeOf(msg).String()}))
		}
	}
}

// Since is End for what is too common to ask for the processor's time at
// every start.
func Since(w What, name string, from time.Time) {
	if l := current.Load(); l != nil && !from.IsZero() {
		if d := l.o.Now().Sub(from); l.count(w, d) {
			l.slow(w, d, Entry{Name: name})
		}
	}
}

// Stretch is End for a w that ended at to.
func Stretch(w What, name string, from, to Mark) {
	if l := current.Load(); l != nil && !from.At.IsZero() {
		if d := to.At.Sub(from.At); l.count(w, d) {
			l.slow(w, d, Entry{At: to.At, Name: name, CPU: ms(to.cpu - from.cpu), PageIns: to.ins - from.ins, Measured: true})
		}
	}
}

// Felt is End for what the user did, with the parts of it in e.
func Felt(w What, m Mark, e Entry) {
	if l := current.Load(); l != nil && !m.At.IsZero() {
		if d := l.o.Now().Sub(m.At); l.count(w, d) {
			l.slow(w, d, l.used(m, e))
		}
	}
}

// Ran times a program InOut runs: defer perflog.Ran("git")().
func Ran(program string) func() {
	m := Begin()
	return func() { End(Command, program, m) }
}

// Sent counts a message of kind, or what the terminal was given.
func Sent(kind string, bytes int) {
	l := current.Load()
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.now.sent[kind]
	if c == nil {
		c = &Count{}
		l.now.sent[kind] = c
	}
	c.N++
	c.Bytes += int64(bytes)
}

// used fills in what this process used since m.
func (l *Log) used(m Mark, e Entry) Entry {
	cpu, ins := l.o.Usage()
	e.CPU, e.PageIns, e.Measured = ms(cpu-m.cpu), ins-m.ins, true
	return e
}

// count adds one w that took d, and reports whether it was slow.
func (l *Log) count(w What, d time.Duration) bool {
	l.mu.Lock()
	l.now.took[w].add(d)
	l.mu.Unlock()
	return d >= sorts[w].slow || l.o.All
}

// slow keeps e for the timer to write.
func (l *Log) slow(w What, d time.Duration, e Entry) {
	for _, p := range []*float64{&e.Handle, &e.Answer, &e.Hold, &e.Draw, &e.Write} {
		*p = round(*p)
	}
	if e.What, e.Ms = w.String(), ms(d); e.At.IsZero() {
		e.At = l.o.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	part, _ := e.longest()
	key := e.What + part
	if w == Nothing {
		key += e.Name // as each would have been written, had it been answered
	}
	limit := aMinute
	if w == Write || w == Late {
		limit = aMinuteStalls
	}
	seen := l.written[key]
	if seen == nil {
		seen = &writtenOf{}
		l.written[key] = seen
	}
	if seen.n >= limit && d < 2*seen.worst && !l.o.All {
		return
	}
	seen.n++
	seen.worst = max(seen.worst, d)
	l.pending = append(l.pending, e)
}

// tick is the timer: it reads the computer, writes what was slow with it,
// and closes the minute and the hour when they're over.
func (l *Log) tick() {
	at := l.o.Now()
	if !l.due.IsZero() {
		if late := at.Sub(l.due); l.count(Late, max(late, 0)) {
			l.slow(Late, late, Entry{})
		}
	}
	l.due = at.Add(every)
	r, err := l.o.Read()
	if err != nil {
		if !l.failed {
			log.Printf("perflog: %v", err)
			l.failed = true
		}
		// The rest still counts, and the next is compared with the last that
		// could be read, not with nothing.
		r = l.last
	}
	if l.minuteAt.IsZero() {
		l.minuteAt, l.hourFrom = at, at
		l.cpuFrom, _ = l.o.Usage()
	}
	if l.minuteFrom.At.IsZero() {
		l.minuteFrom, l.last = r, r
	}
	l.mu.Lock()
	out := l.pending
	l.pending = nil
	l.mu.Unlock()
	var mac *Mac
	if err == nil {
		mac = macOf(r, l.last)
	}
	for i := range out {
		out[i].Kind, out[i].Mac = KindSlow, mac
	}
	l.said = l.said || len(out) > 0
	l.last = r
	if at.Sub(l.minuteAt) >= time.Minute {
		out = append(out, l.minute(at)...)
	}
	if at.Sub(l.hourFrom) >= time.Hour {
		out = append(out, l.hours(at)...)
	}
	l.write(at, out)
}

// minute closes the minute that ends at at: as a line, or into the hour's.
func (l *Log) minute(at time.Time) []Entry {
	r := l.last
	l.mu.Lock()
	f := l.now
	l.now = figures{sent: map[string]*Count{}}
	clear(l.written)
	l.mu.Unlock()
	cpu, _ := l.o.Usage()
	f.cpu, l.cpuFrom = cpu-l.cpuFrom, cpu
	f.secs = at.Sub(l.minuteAt).Seconds()
	in, out := r.Swapping(l.minuteFrom)
	var mac *Mac
	if !r.At.IsZero() {
		mac = macOf(r, l.minuteFrom)
	}
	said := l.said || l.o.Who == Server && (in+out >= troubled || r.Pressure == machine.Critical || r.Load > 4*float64(max(r.Cores, 1)))
	l.said, l.minuteAt, l.minuteFrom = false, at, r
	swapping := in+out >= Swapping
	i := 0
	if swapping {
		i = 1
	}
	l.hour[i].add(f)
	if !said {
		return nil
	}
	e := f.entry(KindMinute, at)
	e.Swapping, e.Mac = swapping, mac
	return []Entry{e}
}

// hours is the lines for the hour that has just gone.
func (l *Log) hours(at time.Time) []Entry {
	var out []Entry
	for i := range l.hour {
		if l.hour[i].secs > 0 {
			e := l.hour[i].entry(KindHour, at)
			e.Swapping, e.Start = i == 1, l.hourFrom.UTC()
			out = append(out, e)
		}
		l.hour[i] = figures{sent: map[string]*Count{}}
	}
	l.hourFrom = at
	return out
}

// finish writes what there is, as the process goes.
func (l *Log) finish() {
	l.Flush()
	at := l.o.Now()
	l.write(at, append(l.minute(at), l.hours(at)...))
}

func (f *figures) add(g figures) {
	for w := range f.took {
		f.took[w].Add(g.took[w])
	}
	for k, c := range g.sent {
		if f.sent[k] == nil {
			f.sent[k] = &Count{}
		}
		f.sent[k].N += c.N
		f.sent[k].Bytes += c.Bytes
	}
	f.secs += g.secs
	f.cpu += g.cpu
}

func (f *figures) entry(kind string, at time.Time) Entry {
	e := Entry{Kind: kind, At: at, Secs: round(f.secs), CPU: ms(f.cpu), Measured: true, Times: map[string]Times{}, Sent: map[string]Count{}}
	for w, t := range f.took {
		if t.N > 0 {
			e.Times[What(w).String()] = t
		}
	}
	for k, c := range f.sent {
		e.Sent[k] = *c
	}
	return e
}

// Mutex is a sync.Mutex that notes being held for long, once it is let go.
type Mutex struct {
	mu    sync.Mutex
	since time.Time // under mu
}

func (m *Mutex) Lock() {
	m.mu.Lock()
	m.since = Now()
}

func (m *Mutex) TryLock() bool {
	if !m.mu.TryLock() {
		return false
	}
	m.since = Now()
	return true
}

func (m *Mutex) Unlock() {
	since := m.since
	m.mu.Unlock()
	if l := current.Load(); l != nil && !since.IsZero() {
		if d := l.o.Now().Sub(since); l.count(Lock, d) {
			l.slow(Lock, d, Entry{Name: caller()})
		}
	}
}

// Flush writes what is waiting now, as the timer would.
func (l *Log) Flush() {
	l.due = time.Time{}
	l.tick()
}
