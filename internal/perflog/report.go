package perflog

import (
	"cmp"
	"fmt"
	"iter"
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
	Starting  Cause = "starting"  // the computer took that long to start InOut, or the shell that became it did
	Unknown   Cause = "not known" // kept waiting, and nothing here says by what
)

const (
	// busyLoad is how much load for each core counts as too much to do.
	busyLoad = 2
	// overrun is how much load for each core, and troubled (see Swapping) how
	// much swapping, is enough to blame for how long another program took.
	// With less it's only said.
	overrun = 4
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
	// Nothing is the clicks and scrolls, and runs of them, that the program
	// showed nothing new for, with nothing of InOut's slow at the time. A
	// program ignores many of them, so they aren't waits.
	Nothing []Moment `json:"nothing"`
	// Kept says the log was being kept at all, by a window and by a server.
	Window bool `json:"window"`
	Server bool `json:"server"`
	// Calm and Swapping are what keys and the rest took in the minutes
	// without swapping and with it, by who timed it.
	Calm     map[string]Times `json:"calm"`
	Swapping map[string]Times `json:"swapping"`
	SecsCalm float64          `json:"secsCalm"`
	SecsSwap float64          `json:"secsSwapping"`
	// FiguresFrom and FiguresTo are what those cover: whole hours, so often
	// more than was asked about.
	FiguresFrom time.Time `json:"figuresFrom,omitzero"`
	FiguresTo   time.Time `json:"figuresTo,omitzero"`
	// Sent is what the server sent the windows, by type, and what the window
	// gave the terminal.
	Sent map[string]map[string]Count `json:"sent"`
	// Worst is the computer at its worst, at WorstAt.
	Worst   *Mac      `json:"worst,omitempty"`
	WorstAt time.Time `json:"worstAt,omitzero"`
}

// feltBy is whether what is something the user feels, rather than a part of it.
func feltBy(what string) bool {
	return slices.ContainsFunc([]What{Key, Click, Wheel, Paste, Switch, Several, Opened}, func(w What) bool { return w.String() == what })
}

// Around is how much of the log to either side of a stretch explains what was
// slow in it: what held a key up may have ended just before it.
const Around = time.Minute

// NewReport is what list, from Load, says about from to to. Give it Around
// more at each end.
func NewReport(list []Entry, from, to time.Time) Report {
	r := Report{From: from, To: to, Nothing: []Moment{}, Calm: map[string]Times{}, Swapping: map[string]Times{}, Sent: map[string]map[string]Count{}}
	// The hours' lines have every minute in them, so a minute's own line only
	// counts until its hour's is written.
	type process struct {
		from string
		pid  int
	}
	summed := map[process]time.Time{}
	for _, e := range list {
		if e.Kind == KindHour {
			summed[process{e.From, e.PID}] = e.At // in order, so the last
		}
	}
	var slow, minutes []Entry
	for _, e := range list {
		if e.At.Before(from) || e.began().After(to) {
			switch e.Kind {
			case KindSlow:
				slow = append(slow, e)
			case KindMinute:
				minutes = append(minutes, e)
			}
			continue
		}
		if m := e.Mac; m != nil && (r.Worst == nil || m.trouble() > r.Worst.trouble()) {
			r.Worst, r.WorstAt = m, e.At
		}
		r.Window = r.Window || e.From == Window
		r.Server = r.Server || e.From == Server
		if e.Kind == KindSlow {
			slow = append(slow, e)
			continue
		}
		if e.Kind == KindMinute {
			minutes = append(minutes, e)
			if !e.At.After(summed[process{e.From, e.PID}]) {
				continue
			}
		}
		if b := e.began(); r.FiguresFrom.IsZero() || b.Before(r.FiguresFrom) {
			r.FiguresFrom = b
		}
		if e.At.After(r.FiguresTo) {
			r.FiguresTo = e.At
		}
		for kind, c := range e.Sent {
			if r.Sent[e.From] == nil {
				r.Sent[e.From] = map[string]Count{}
			}
			sum := r.Sent[e.From][kind]
			r.Sent[e.From][kind] = Count{sum.N + c.N, sum.Bytes + c.Bytes}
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
	all := newAround(slow, minutes)
	for _, e := range slow {
		if e.At.Before(from) || e.began().After(to) {
			continue // only to explain the rest
		}
		m := Moment{Entry: e}
		if e.What == Nothing.String() {
			if all.ignored(e) {
				m.Cause, m.Why = Program, "the program showed nothing new for "+length(e.Answer)
				r.Nothing = append(r.Nothing, m)
				continue
			}
			// Something of InOut's was slow, so it's a wait like any other.
			m.What, m.Name = e.Name, ""
			// Its minute may not have been swapping, though the computer was
			// just then, or the other way about.
			figures := []map[string]Times{r.Calm, r.Swapping}
			if e.Mac != nil && (e.Mac.In+e.Mac.Out)*1e6 >= Swapping {
				slices.Reverse(figures)
			}
			for _, f := range figures {
				apart, waits := f[e.What], f[m.What]
				if apart.moveTo(&waits, e.Ms) {
					f[e.What], f[m.What] = apart, waits
					break
				}
			}
			e = m.Entry
		}
		m.Cause, m.Why = all.causeOf(e)
		if e.cutShort() {
			m.Why += ". It was cut short by the next input, so it may have taken longer"
		}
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

// trouble is how badly off the computer was, to compare two of them by.
func (m *Mac) trouble() float64 {
	return (m.In+m.Out)*1e6/troubled + m.Load/float64(max(m.Cores, 1))/overrun
}

// around is what else there is to go by when a slow moment is explained.
type around struct {
	slow, minutes []Entry
	// server is what was slow in InOut's server but for what a terminal held
	// up, which held up nothing else.
	server []Entry
}

func newAround(slow, minutes []Entry) around {
	l := around{slow: slow, minutes: minutes}
	for _, s := range slow {
		if s.From != Server {
			continue
		}
		if _, _, ok := l.stuck(s); !ok {
			l.server = append(l.server, s)
		}
	}
	return l
}

// causeOf is what e is put down to, and why.
func (l around) causeOf(e Entry) (Cause, string) {
	if e.What == Opened.String() {
		return e.opening()
	}
	part, longest := "", e.Ms
	if feltBy(e.What) {
		part, longest = e.longest()
	}
	if part != "write" && !e.working() {
		if cause, why, ok := l.stuck(e); ok {
			return cause, why
		}
	}
	switch {
	case e.What == Write.String():
		return e.other(Terminal, "the terminal wasn't reading what InOut drew for "+length(e.Ms))
	case part == "answer":
		return l.unanswered(e, longest)
	case part == "write" && !e.working():
		return e.other(Terminal, fmt.Sprintf("the terminal took %s to take the drawing", length(longest)))
	case e.What == Waited.String():
		if by, ok := overlapping(e.began(), e.At, l.window(e.PID), Update, Draw, Busy); ok {
			return waitedFor(by)
		}
	}
	cause, why := waitedFor(e)
	if cause == Unknown && part != "" {
		return InOut, otherWait(e)
	}
	return cause, why
}

// lateLoading is how long nothing on screen is too long for a window that only
// waits for its server: the loading screen comes after 0.3 s.
const lateLoading = 1000

// opening is what e, a slow start, is put down to.
func (e Entry) opening() (Cause, string) {
	s := e.longestStep()
	most := length(s.Ms) + " went on " + s.Name
	switch s.Name {
	case StepProgram:
		return e.other(Starting, "it took "+length(s.Ms)+" before any of InOut's own code ran: the computer starting the program, or the shell that became it")
	case StepTerminal:
		return e.other(Terminal, most)
	case StepFolder, StepSettings, StepWindow:
		if s.CPU >= s.Ms*0.6 {
			return InOut, most + ", most of it working it out"
		}
		return e.other(InOut, most+", most of it waiting, such as for a file")
	}
	if e.Blank >= lateLoading && e.Blank >= e.Ms/2 {
		return e.other(Unknown, "the loading screen was due and didn't come, so the window itself was held up, and nothing in the log says by what")
	}
	return e.other(TheServer, fmt.Sprintf("it was waiting for InOut's server, and the loading screen said %q for %s", s.Name, length(s.Ms)))
}

// cutShort reports whether the next input came before e was on screen.
func (e Entry) cutShort() bool { return e.CutShort || e.Unanswered && e.What != Opened.String() }

// stuck is what e is put down to if a terminal wasn't reading for at least
// half of it. A window can't draw or take anything more until its terminal
// has read what it was given, and what the server has for it can't be sent.
func (l around) stuck(e Entry) (Cause, string, bool) {
	server := e.From == Server && (e.What == Send.String() || e.What == Screen.String())
	if !server && !feltBy(e.What) && e.What != Waited.String() {
		return "", "", false
	}
	from, to := e.began(), e.At
	by := map[int]time.Duration{} // by window, as each has a terminal of its own
	var most time.Duration
	for _, s := range l.slow {
		if s.What == Write.String() && (server || s.PID == e.PID) {
			by[s.PID] += both(from, to, s)
			most = max(most, by[s.PID])
		}
	}
	if most == 0 || most < to.Sub(from)/2 {
		return "", "", false
	}
	if server {
		cause, why := e.other(Terminal, "a window's terminal wasn't reading for "+length(millis(most))+" of it, so the window took nothing from InOut's server")
		return cause, why, true
	}
	if w, ok := overlapping(from, to, l.window(e.PID), Update, Draw, Busy); ok && both(from, to, w) > most {
		return "", "", false
	}
	cause, why := e.other(Terminal, "the terminal wasn't reading what InOut drew for "+length(millis(most))+" of it")
	return cause, why, true
}

// ignored reports whether e, that a program showed nothing new for, has
// nothing else to be put down to: the program most likely ignored it.
func (l around) ignored(e Entry) bool {
	part, ms := e.longest()
	if part != "answer" {
		return false
	}
	e.What = e.Name
	if _, _, ok := l.stuck(e); ok {
		return false
	}
	_, _, held := l.held(e, ms)
	return !held
}

// unanswered is what e, which waited ms for the tab to show anything new, is
// put down to. The program is only what's left when nothing of InOut's that
// the log knows of was slow, and the program that holds the tab isn't in it.
func (l around) unanswered(e Entry, ms float64) (Cause, string) {
	if cause, why, ok := l.held(e, ms); ok {
		return cause, why
	}
	if e.What == Switch.String() {
		return Unknown, fmt.Sprintf("the tab's screen was %s coming, though the log has nothing slow from InOut's server", length(ms))
	}
	program := cmp.Or(map[string]string{"claude": "Claude", "codex": "Codex", "shell": "the shell in the tab, or what it runs,"}[e.Tab], "the program in the tab")
	says := fmt.Sprintf("there was no answer from %s for %s", program, length(ms))
	if e.More > 0 {
		says = fmt.Sprintf("there was nothing new from %s for %s while %d more came, which some do on purpose", program, length(ms), e.More)
	}
	cause, why := e.other(Program, says+", and nothing slow in InOut's server or window")
	if cause == Program {
		why += ", so perhaps the program or the program that holds the tab"
	}
	return cause, why
}

// held is what of InOut's was slow while e waited ms for the tab to show
// anything new, if anything was: the server, or the window being too busy to
// take the answer.
func (l around) held(e Entry, ms float64) (Cause, string, bool) {
	from := e.began().Add(time.Duration(e.Handle * float64(time.Millisecond)))
	to := from.Add(time.Duration(ms * float64(time.Millisecond)))
	s, server := overlapping(from, to, slices.Values(l.server), Message, Event, Typed, Screen, List, Send, Lock)
	w, window := overlapping(from, to, l.window(e.PID), Update, Draw, Busy)
	switch {
	case server && (!window || s.Ms >= w.Ms):
		cause, why := waitedFor(s)
		if cause == Memory || cause == MacBusy {
			return cause, "InOut's server was slow (" + s.describe() + "), as " + why, true
		}
		return TheServer, "InOut's server was slow: " + s.describe(), true
	case window:
		cause, why := waitedFor(w)
		return cause, why, true
	}
	// One that was kept from running does nothing slowly, but its log's timer
	// goes off late. That only runs every 2 s, so it misses many a short stop,
	// and how late it was is the least the stop can have been.
	for _, s := range l.server {
		if d := both(from, to, s); s.What == Late.String() && d > 0 && d >= to.Sub(from)/4 {
			cause, why := s.other(TheServer, "InOut's server was kept from running for at least "+length(millis(d))+" of it")
			return cause, why, true
		}
	}
	// A quiet server writes nothing until its hour is over, so nothing from it
	// is a good sign. Only the first few of a sort are written in a minute, so its figures
	// may have what the lines don't.
	for _, m := range l.minutes {
		if m.From != Server || m.began().After(to) || m.At.Before(from) {
			continue
		}
		for _, k := range []What{Message, Event, Typed, Screen, List, Send, Lock} {
			if t := m.Times[k.String()]; t.Max >= ms/2 && t.Max >= millis(k.Slow()) && !l.heldUp(k, m, t.Max) {
				return TheServer, fmt.Sprintf("InOut's server was slow in that minute: %s took up to %s", inServer[k], length(t.Max)), true
			}
		}
	}
	return "", "", false
}

// heldUp reports whether the longest k in the server's minute m, of ms, was
// one that a terminal that wasn't reading held up.
func (l around) heldUp(k What, m Entry, ms float64) bool {
	return slices.ContainsFunc(l.slow, func(s Entry) bool {
		if s.From != Server || s.PID != m.PID || s.What != k.String() || s.Ms < ms-1 || s.At.Before(m.began()) || s.At.After(m.At) {
			return false
		}
		_, _, ok := l.stuck(s)
		return ok
	})
}

// window is what was slow in the window that is process pid.
func (l around) window(pid int) iter.Seq[Entry] {
	return func(yield func(Entry) bool) {
		for _, s := range l.slow {
			if s.From == Window && s.PID == pid && !yield(s) {
				return
			}
		}
	}
}

// inServer is what the server does, in words.
var inServer = map[What]string{
	Message: "a window's message", Event: "a tab's event", Typed: "something typed on its way to the tab", Screen: "a tab's screen",
	List: "the tab list", Send: "sending a message", Lock: "something holding a lock",
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// overlapping is the one of slow, of one of these sorts, that went on for
// most of the time between from and to: at least half.
func overlapping(from, to time.Time, slow iter.Seq[Entry], sorts ...What) (best Entry, ok bool) {
	most := to.Sub(from) / 2
	for s := range slow {
		if !slices.ContainsFunc(sorts, func(w What) bool { return w.String() == s.What }) {
			continue
		}
		if d := both(from, to, s); d > 0 && d >= most {
			best, ok, most = s, true, d
		}
	}
	return best, ok
}

// both is how much of the time between from and to s went on for.
func both(from, to time.Time, s Entry) time.Duration {
	a, b := s.began(), s.At
	if a.Before(from) {
		a = from
	}
	if b.After(to) {
		b = to
	}
	return max(b.Sub(a), 0)
}

// other is cause and why, for a wait on something outside this process,
// unless the computer was in so much trouble that it's to blame.
func (e Entry) other(cause Cause, why string) (Cause, string) {
	mac, says := e.computer()
	switch {
	case mac == Unknown:
		return cause, why
	case e.Mac.trouble() >= 1:
		return mac, why + ", as " + says
	}
	return cause, why + ", while " + says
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
	if e.What == Lock.String() || e.What == Command.String() {
		return e.other(own, e.describe())
	}
	if cause, why := e.computer(); cause != Unknown {
		return cause, "InOut was kept waiting while " + why
	}
	switch e.What {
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
	if rest := e.Ms - e.Handle - e.Answer - e.Hold - e.Draw - e.Write; (e.CutShort || e.Unanswered) && rest > most.ms {
		return "answer", rest
	}
	return most.name, most.ms
}

// describe is what e was, for someone who knows InOut's parts.
func (e Entry) describe() string {
	says := map[string]string{
		"update": "handling " + e.Name, "draw": "drawing", "write": "the terminal taking a drawing", "busy": "one thing after another", "waited": "a " + e.Name + " message waiting for the window",
		"message": "a window's " + e.Name + " message", "call": "the call " + e.Name, "event": "a tab's " + e.Name + " event",
		"typed": "a " + e.Name + " on its way to the tab", "screen": "a tab's screen", "list": "the tab list", "send": "sending a " + e.Name + " message",
		"open": "opening, most of it " + e.Name, "lock": e.Name + " held a lock", "command": "running " + e.Name, "late": "its own timer",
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

// feltAs is each thing the user feels in words, one and many.
var feltAs = map[string][2]string{
	"key": {"a key", "keys"}, "click": {"a click", "clicks"}, "wheel": {"a scroll", "scrolls"},
	"paste": {"a paste", "pastes"}, "several": {"typing or scrolling", "typing or scrolling"}, "switch": {"a tab switch", "tab switches"},
}

// stallLeast is how long the terminal has to take nothing for it to be felt by
// itself.
const stallLeast = 250

// stalled reports whether m is everything standing still: the terminal
// reading nothing, or InOut's server not running. A key pressed meanwhile may
// leave no slow key, so these are told by themselves.
func (m Moment) stalled() bool {
	return m.What == Write.String() && m.Ms >= stallLeast || m.What == Late.String() && m.From == Server
}

// names reports whether m's Why tells of stall, as m went on for most of it.
func (m Moment) names(stall Moment) bool {
	says := "the terminal "
	if stall.What == Late.String() {
		says = "server was kept from running for "
	}
	return strings.Contains(m.Why, says) && both(stall.began(), stall.At, m.Entry) >= stall.At.Sub(stall.began())/2
}

// tell works out what e is put down to and says it. What the user felt counts
// before anything that went on behind it, and a stall is never left out.
func (e *Episode) tell() {
	var felt, stalls []Moment
	longest := map[string]Moment{} // stall, by its sort
	for _, m := range e.Moments {
		switch {
		case feltBy(m.What):
			felt = append(felt, m)
		case m.stalled():
			stalls = append(stalls, m)
			if m.Ms > longest[m.What].Ms {
				longest[m.What] = m
			}
		}
	}
	told := felt
	if len(felt) == 0 {
		told = e.Moments
	}
	shown := e.say(told, len(felt) > 0, false)
	for _, stall := range longest {
		if !slices.ContainsFunc(shown, func(m Moment) bool { return m.names(stall) }) {
			if len(felt) > 0 {
				told = append(felt, stalls...)
			}
			e.say(told, len(felt) > 0, true)
			return
		}
	}
}

// say puts e in words from told, and gives back those whose why is in them.
// felt is that told has something the user felt, and stalls that its stalls are to
// be told by themselves.
func (e *Episode) say(told []Moment, felt, stalls bool) (shown []Moment) {
	by := map[Cause]float64{}
	worst := map[string]Moment{}
	count := map[string]int{}
	for _, m := range told {
		by[m.Cause] += m.Ms
		if !feltBy(m.What) && !(stalls && m.stalled()) {
			continue
		}
		count[m.What]++
		if m.Ms > worst[m.What].Ms {
			worst[m.What] = m
		}
	}
	causes := slices.SortedFunc(maps.Keys(by), func(a, b Cause) int { return cmp.Or(cmp.Compare(by[b], by[a]), cmp.Compare(a, b)) })
	e.Cause = causes[0]
	var what []string
	for _, k := range slices.SortedFunc(maps.Keys(worst), func(a, b string) int { return cmp.Compare(worst[b].Ms, worst[a].Ms) }) {
		what = append(what, worst[k].took(count[k]))
	}
	says := strings.Join(what, ", ")
	switch {
	case felt:
	case says != "":
		says = "no slow key or click was noted, but " + says
	case e.Cause == Terminal:
		says = "no slow key or click was noted, but InOut was kept from drawing"
	default:
		says = "no slow key or click was noted, but InOut was slow behind the scenes"
	}
	worstOf := longestOf(told, e.Cause)
	shown = append(shown, worstOf)
	says += ". " + upper(worstOf.Why) + "."
	for _, c := range causes[1:] {
		if by[c] >= by[e.Cause]/3 {
			also := longestOf(told, c)
			shown = append(shown, also)
			says += " Also " + also.Why + "."
			break
		}
	}
	e.Says = upper(says)
	return shown
}

// took is how long m, the longest of n of its sort, took, in words.
func (m Moment) took(n int) string {
	upTo := ""
	if n > 1 {
		upTo = "up to "
	}
	switch m.What {
	case Opened.String():
		return m.openingTook(n)
	case Write.String():
		return "InOut couldn't draw for " + upTo + length(m.Ms)
	case Late.String():
		return "InOut's server stood still for at least " + length(m.Ms)
	}
	as := feltAs[m.What][min(n, 2)-1]
	if of := m.run(); of != "" {
		as = of
	}
	return as + " took " + upTo + length(m.Ms)
}

// run is what m, several of something, was a run of, "" when it's not known
// or was more than one sort.
func (m Moment) run() string {
	all := m.More + 1
	switch {
	case m.What != Several.String():
	case m.Keys == all:
		return fmt.Sprintf("a run of %d keys", all)
	case m.Wheels == all:
		return fmt.Sprintf("a run of %d scrolls", all)
	case m.Clicks == all:
		return fmt.Sprintf("a run of %d clicks", all)
	}
	return ""
}

// longestOf is the longest of list that is put down to c.
func longestOf(list []Moment, c Cause) (worst Moment) {
	for _, m := range list {
		if m.Cause == c && m.Ms > worst.Ms {
			worst = m
		}
	}
	return worst
}

// openingTook is how long e, the slowest of n slow starts, took, and how much
// of it showed nothing.
func (e Entry) openingTook(n int) string {
	says := "opening InOut took " + length(e.Ms)
	switch {
	case n > 1:
		says = fmt.Sprintf("InOut was slow to open %d times, the slowest %s", n, length(e.Ms))
	case e.Unanswered:
		says = "InOut was still opening after " + length(e.Ms) + " when it ended"
	}
	if e.Blank >= lateLoading {
		says += ", with nothing on screen for " + length(e.Blank)
	}
	return says
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
