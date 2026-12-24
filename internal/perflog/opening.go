package perflog

import (
	"sync"
	"sync/atomic"
	"time"
)

// The steps of InOut opening that aren't a wait for its server. Those that are
// go by what the loading screen says.
const (
	StepProgram  = "the computer starting the program" // from the process being made until InOut's own code runs, so a shell that became InOut too
	StepFolder   = "the state folder"
	StepSettings = "the settings file"
	StepWindow   = "app.json and the themes"
	StepTerminal = "setting up the terminal"
)

// Step is one step of InOut opening, in milliseconds. CPU and PageIns are as
// in Entry.
type Step struct {
	Name    string  `json:"name"`
	Ms      float64 `json:"ms"`
	CPU     float64 `json:"cpu,omitempty"`
	PageIns int64   `json:"pageIns,omitempty"`
}

// Opening times InOut opening, from its process being made to its window being
// on screen. It can begin before there's a log. A nil one times nothing.
type Opening struct {
	now   func() time.Time
	usage func() (time.Duration, int64)

	mu    sync.Mutex // the terminal is written to in another goroutine
	began time.Time
	name  string // the step it's on, since from
	from  Mark
	steps []Step
	blank time.Duration // with nothing on screen, once something is
	over  bool
}

// begun is the one Open gave last, which the end of the log is the end of too.
var begun atomic.Pointer[Opening]

// Open times InOut opening from created, when its process was made, or from
// now if that isn't known or was too long ago to be part of it. If the log ends first, that's noted.
func Open(created time.Time) *Opening {
	o := open(created, time.Now, usage)
	begun.Store(o)
	return o
}

// longAgo is how old a process is when it was something else before it was
// InOut: a shell keeps the time it was made when it becomes a program.
const longAgo = time.Minute

func open(created time.Time, now func() time.Time, usage func() (time.Duration, int64)) *Opening {
	o := &Opening{now: now, usage: usage, began: created, name: StepProgram}
	if at := now(); created.IsZero() || created.After(at) || at.Sub(created) > longAgo {
		o.began = at
	}
	o.from.At = o.began // a new process has used nothing
	return o
}

// Step ends the step before and begins name.
func (o *Opening) Step(name string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.over && name != o.name {
		o.step(name)
	}
}

func (o *Opening) step(name string) {
	cpu, ins := o.usage()
	at := o.now()
	o.steps = append(o.steps, Step{o.name, ms(at.Sub(o.from.At)), ms(cpu - o.from.cpu), ins - o.from.ins})
	o.name, o.from = name, Mark{at, cpu, ins}
}

// Shown notes that there's something on screen, the loading screen or the
// window.
func (o *Opening) Shown() {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.blank == 0 {
		o.blank = o.now().Sub(o.began)
	}
}

// Done notes that the window is on screen, or with opened false that InOut
// ended before it was. Only the first counts.
func (o *Opening) Done(opened bool) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.over {
		return
	}
	o.step("")
	o.over = true
	l := current.Load()
	if l == nil {
		return
	}
	d := o.from.At.Sub(o.began)
	if o.blank == 0 {
		o.blank = d
	}
	if l.count(Opened, d) {
		e := Entry{At: o.from.At, Blank: ms(o.blank), Steps: o.steps, Unanswered: !opened, CPU: ms(o.from.cpu), PageIns: o.from.ins, Measured: true}
		e.Name = e.longestStep().Name
		l.slow(Opened, d, e)
	}
}

// longestStep is the step of e that took most of it.
func (e Entry) longestStep() (most Step) {
	for _, s := range e.Steps {
		if s.Ms >= most.Ms {
			most = s
		}
	}
	return most
}
