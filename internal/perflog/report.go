package perflog

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Cause is what a slow moment is put down to.
type Cause string

const (
	Memory    Cause = "memory"    // the computer was swapping
	MacBusy   Cause = "busy"      // the computer had more to do than it could
	InOut     Cause = "inout"     // the window was working it out, or waiting for a file or a program it ran
	TheServer Cause = "server"    // InOut's server was slow
	Program   Cause = "program"   // the program in the tab took that long to answer
	Terminal  Cause = "terminal"  // the terminal took that long to take the drawing
	Unknown   Cause = "not known" // kept waiting, and nothing here says by what
)

const (
	// busyLoad is how much load for each core counts as too much to do.
	busyLoad = 2
	// apart is how far apart two slow moments are told as two.
	apart = 2 * time.Minute
)

// Moment is one slow moment with what it's put down to.
type Moment struct {
	Entry
	Cause Cause  `json:"cause"`
	Why   string `json:"why"` // in words
}

// Episode is slow moments close enough together to be one.
type Episode struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Cause   Cause     `json:"cause"` // of most of the time
	Says    string    `json:"says"`
	Moments []Moment  `json:"moments"`
}

// Report is what the log says about a stretch of time.
type Report struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Episodes []Episode `json:"episodes"`
	// Kept says the log was being kept at all, by a window and by a server.
	Window bool `json:"window"`
	Server bool `json:"server"`
	// Calm and Swapping are what keys and the rest took in the minutes
	// without swapping and with it, by who timed it.
	Calm     map[string]Times `json:"calm"`
	Swapping map[string]Times `json:"swapping"`
	SecsCalm float64          `json:"secsCalm"`
	SecsSwap float64          `json:"secsSwapping"`
}

// feltBy is whether what is something Ash feels, rather than a part of it.
func feltBy(what string) bool {
	return slices.ContainsFunc([]What{Key, Click, Wheel, Paste, Switch}, func(w What) bool { return w.String() == what })
}

// NewReport is what list, from Load, says about from to to.
func NewReport(list []Entry, from, to time.Time) Report {
	r := Report{From: from, To: to, Calm: map[string]Times{}, Swapping: map[string]Times{}}
	var slow []Entry
	for _, e := range list {
		r.Window = r.Window || e.From == Window
		r.Server = r.Server || e.From == Server
		if e.Kind == KindSlow {
			slow = append(slow, e)
			continue
		}
		into := r.Calm
		if e.Swapping {
			into = r.Swapping
		}
		if e.From == Window {
			if e.Swapping {
				r.SecsSwap += e.Secs
			} else {
				r.SecsCalm += e.Secs
			}
		}
		for what, t := range e.Times {
			sum := into[what]
			sum.Add(t)
			into[what] = sum
		}
	}
	for _, e := range slow {
		m := Moment{Entry: e}
		m.Cause, m.Why = causeOf(e, slow)
		if n := len(r.Episodes); n > 0 && e.began().Sub(r.Episodes[n-1].To) < apart {
			last := &r.Episodes[n-1]
			last.Moments, last.To = append(last.Moments, m), e.At
			if b := e.began(); b.Before(last.From) {
				last.From = b
			}
			continue
		}
		r.Episodes = append(r.Episodes, Episode{From: e.began(), To: e.At, Moments: []Moment{m}})
	}
	for i := range r.Episodes {
		r.Episodes[i].tell()
	}
	return r
}

// causeOf is what e is put down to, and why, given everything else slow.
func causeOf(e Entry, all []Entry) (Cause, string) {
	part, longest := "", e.Ms
	if feltBy(e.What) {
		part, longest = e.longest()
	}
	// The server's part, when that's what was waited for.
	if part == "answer" {
		if s, ok := slowServer(e, all); ok {
			cause, why := waitedFor(s)
			if cause == Memory || cause == MacBusy {
				return cause, "InOut's server was slow (" + s.describe() + "), as " + why
			}
			return TheServer, "InOut's server was slow: " + s.describe()
		}
	}
	if part == "write" && !e.working() {
		if cause, why := e.computer(); cause != Unknown {
			return cause, why
		}
		return Terminal, fmt.Sprintf("the terminal took %s to take the drawing", length(longest))
	}
	cause, why := waitedFor(e)
	if cause == Unknown && part == "answer" {
		if e.What == Switch.String() {
			return Unknown, "the tab's screen was that long coming, though the server noted nothing slow"
		}
		return Program, fmt.Sprintf("the program in the tab took %s to answer, and InOut's server wasn't slow", length(longest))
	}
	if cause == Unknown && part != "" && part != "answer" && part != "write" {
		return InOut, otherWait(e)
	}
	return cause, why
}

// otherWait is why, for InOut's own work with little of it on the processor.
func otherWait(e Entry) string {
	return "InOut was waiting for something other than the processor, such as a file (" + e.describe() + ")"
}

// waitedFor is what e is put down to from its own figures.
func waitedFor(e Entry) (Cause, string) {
	own := InOut
	if e.From == Server {
		own = TheServer
	}
	if e.working() {
		return own, "InOut was working it out (" + e.describe() + ")"
	}
	if cause, why := e.computer(); cause != Unknown {
		return cause, why
	}
	switch e.What {
	case Lock.String(), Command.String():
		return own, e.describe()
	case Late.String():
		return Unknown, "InOut was kept from running, and the computer was neither swapping nor very busy"
	case Update.String(), Draw.String(), Message.String(), Event.String(), Call.String(), Typed.String():
		return own, otherWait(e)
	}
	return Unknown, "InOut was kept waiting, and nothing in the log says by what"
}

// working reports whether most of e was spent on the processor.
func (e Entry) working() bool { return e.Measured && e.CPU >= e.Ms*0.6 }

// computer is whether the computer kept e waiting: Unknown if not.
func (e Entry) computer() (Cause, string) {
	m := e.Mac
	switch {
	case m == nil:
	case (m.In+m.Out)*1e6 >= Swapping:
		return Memory, fmt.Sprintf("the computer was swapping, %.0f MB a second in and %.0f out", m.In, m.Out)
	case m.Cores > 0 && m.Load >= busyLoad*float64(m.Cores):
		return MacBusy, fmt.Sprintf("the computer was busy, with a load of %.0f on %d cores", m.Load, m.Cores)
	}
	return Unknown, ""
}

// longest is the part of e that took most of it.
func (e Entry) longest() (string, float64) {
	parts := []struct {
		name string
		ms   float64
	}{{"handle", e.Handle}, {"answer", e.Answer}, {"hold", e.Hold}, {"draw", e.Draw}, {"write", e.Write}}
	most := slices.MaxFunc(parts, func(a, b struct {
		name string
		ms   float64
	}) int {
		return cmp.Compare(a.ms, b.ms)
	})
	// One given up on has the time since its last part in none of them.
	if rest := e.Ms - e.Handle - e.Answer - e.Hold - e.Draw - e.Write; e.Unanswered && rest > most.ms {
		return "answer", rest
	}
	return most.name, most.ms
}

// slowServer is what the server was slowest at while e waited.
func slowServer(e Entry, all []Entry) (worst Entry, ok bool) {
	for _, s := range all {
		if s.From != Server || s.Kind != KindSlow || s.What == Late.String() || s.What == Command.String() {
			continue // the server goes on while a program it ran does
		}
		if s.began().After(e.At) || s.At.Before(e.began()) || s.Ms < e.Ms/4 {
			continue
		}
		if !ok || s.Ms > worst.Ms {
			worst, ok = s, true
		}
	}
	return worst, ok
}

// describe is what e was, for someone who knows InOut's parts.
func (e Entry) describe() string {
	says := map[string]string{
		"update": "handling " + e.Name, "draw": "drawing", "busy": "one thing after another", "waited": "a " + e.Name + " message waiting for the window",
		"message": "a window's " + e.Name + " message", "call": "the call " + e.Name, "event": "a tab's " + e.Name + " event",
		"typed": "a " + e.Name + " on its way to the tab", "screen": "a tab's screen", "list": "the tab list", "send": "sending a " + e.Name + " message",
		"lock": e.Name + " held a lock", "command": "running " + e.Name, "late": "its own timer",
	}[e.What]
	if says == "" {
		says = "handling a " + e.What
		if part, _ := e.longest(); part == "draw" {
			says = "drawing"
		}
	}
	return says + ", " + length(e.Ms)
}

// length is ms in words' units.
func length(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", ms/1000)
	}
	return fmt.Sprintf("%.0f ms", ms)
}

// feltAs is each thing Ash feels in words, one and many.
var feltAs = map[string][2]string{
	"key": {"a key", "keys"}, "click": {"a click", "clicks"}, "wheel": {"a scroll", "scrolls"},
	"paste": {"a paste", "pastes"}, "switch": {"a tab switch", "tab switches"},
}

// tell works out what e is put down to and says it. What Ash felt counts
// before anything that went on behind it.
func (e *Episode) tell() {
	told := slices.DeleteFunc(slices.Clone(e.Moments), func(m Moment) bool { return !feltBy(m.What) })
	felt := len(told) > 0
	if !felt {
		told = e.Moments
	}
	by := map[Cause]float64{}
	worst := map[string]Moment{}
	count := map[string]int{}
	for _, m := range told {
		by[m.Cause] += m.Ms
		count[m.What]++
		if m.Ms > worst[m.What].Ms {
			worst[m.What] = m
		}
	}
	causes := slices.SortedFunc(maps.Keys(by), func(a, b Cause) int { return cmp.Or(cmp.Compare(by[b], by[a]), cmp.Compare(a, b)) })
	e.Cause = causes[0]
	var what []string
	for _, k := range slices.SortedFunc(maps.Keys(worst), func(a, b string) int { return cmp.Compare(worst[b].Ms, worst[a].Ms) }) {
		switch as, ok := feltAs[k]; {
		case !ok:
		case count[k] == 1:
			what = append(what, as[0]+" took "+length(worst[k].Ms))
		default:
			what = append(what, as[1]+" took up to "+length(worst[k].Ms))
		}
	}
	says := strings.Join(what, ", ")
	if !felt {
		says = "no slow key or click was noted, but InOut was slow behind the scenes"
	}
	says += ". " + upper(whyOf(told, e.Cause)) + "."
	for _, c := range causes[1:] {
		if by[c] >= by[e.Cause]/3 {
			says += " Also " + whyOf(told, c) + "."
			break
		}
	}
	e.Says = upper(says)
}

// whyOf is why, of the longest of list that is put down to c.
func whyOf(list []Moment, c Cause) string {
	var worst Moment
	for _, m := range list {
		if m.Cause == c && m.Ms > worst.Ms {
			worst = m
		}
	}
	return worst.Why
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
