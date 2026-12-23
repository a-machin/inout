// Package progstatus reads what a program says it's doing: idle, working,
// blocked, done or error. A program says so by printing OSC 7501, the Program
// Status Protocol, whose revision 0.4 this follows:
// https://www.superlogical.com/rex/docs/build/program-status.md
//
// Everything in a report comes from a program that isn't trusted.
package progstatus

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// State is what a program, or a part of it, is doing.
type State string

const (
	Unknown State = "" // nothing has been reported; never to be taken for Idle or Done
	Idle    State = "idle"
	Working State = "working"
	Blocked State = "blocked" // can't go on until the user does something
	Done    State = "done"    // finished, and the user hasn't seen the result
	Error   State = "error"   // failed and stopped
)

// Kind is what a blocked program wants, "" when it didn't say.
type Kind string

const (
	Permission Kind = "permission" // approval to do something
	Question   Kind = "question"   // a typed answer
	Auth       Kind = "auth"       // a login, token or credential
)

// Record is the last report for one id.
type Record struct {
	ID          string // "" is the main record; "a/b" is a child of "a"
	State       State
	Kind        Kind // with Blocked only
	Progress    int  // 0 to 100, when HasProgress
	HasProgress bool
	App         string // its own, or its nearest parent's
	Title, Msg  string // as the program sent them: see Shown

	// Replayed means the report was in output saved from before. It's what the
	// program last said, so it still holds, but it isn't news.
	Replayed bool
}

// Status is a terminal's records taken together.
type Status struct {
	State   State  // the terminal's state: see Tracker.Status
	Main    State  // the main record's own state
	From    Record // the record State came from
	Working int    // how many child records are working
}

// maxRecords is how many records a terminal holds.
const maxRecords = 256

// Tracker keeps one terminal's records. Its zero value is ready to use. It
// isn't safe for use from several goroutines at once.
type Tracker struct {
	records map[string]*held
	updates uint64
}

type held struct {
	Record
	updated uint64 // the count of updates when it was last reported
}

// queryReply is the answer to a program asking whether the terminal reads reports.
const queryReply = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\"

// Handle takes one OSC 7501 as the emulator's parser gives it: from the 7501
// to before the terminator. It returns what to write back to the program, ""
// for nothing, and how the main record's turn ended, if this report ended it.
// One write from a program can hold several reports, so comparing Status
// before and after a write can miss an end that this gives.
//
// replay says the sequence is from output saved earlier, so a question in it
// gets no reply, as it had one then, and no turn ends in it. The first output of a program that has
// only just been started isn't replay, even when it was saved before the
// terminal was joined to it: nobody has answered it.
func (t *Tracker) Handle(data []byte, replay bool) (reply string, end End) {
	if len(data) > maxData {
		return "", NotEnded
	}
	body, ok := strings.CutPrefix(string(data), "7501;")
	if !ok {
		return "", NotEnded
	}
	if trim(body) == "?" {
		if replay {
			return "", NotEnded
		}
		return queryReply, NotEnded
	}
	r, ok := parse(body)
	if !ok {
		return "", NotEnded
	}
	before := t.main()
	if r.State == clearState {
		t.clear(r.ID)
	} else {
		r.Replayed = replay
		t.keep(r)
	}
	if replay {
		return "", NotEnded
	}
	return "", turnEnd(before, t.main())
}

// main is the main record's state.
func (t *Tracker) main() State {
	if h := t.records[""]; h != nil {
		return h.State
	}
	return Unknown
}

func (t *Tracker) keep(r Record) {
	if t.records == nil {
		t.records = map[string]*held{}
	}
	if t.records[r.ID] == nil && len(t.records) >= maxRecords {
		oldest := slices.MinFunc(slices.Collect(maps.Values(t.records)), func(a, b *held) int {
			return cmp.Compare(a.updated, b.updated)
		})
		delete(t.records, oldest.ID)
	}
	t.updates++
	t.records[r.ID] = &held{r, t.updates}
}

// clear removes the record id and those beneath it, or every record for "".
func (t *Tracker) clear(id string) {
	maps.DeleteFunc(t.records, func(k string, _ *held) bool {
		return id == "" || k == id || strings.HasPrefix(k, id+"/")
	})
}

// Exit is the terminal's program having exited. What was done or failed is
// kept, for the user to find.
func (t *Tracker) Exit() { t.ended() }

// Prompt is a shell in the terminal starting a new prompt (OSC 133 A), so
// what it ran has ended.
func (t *Tracker) Prompt() { t.ended() }

func (t *Tracker) ended() {
	maps.DeleteFunc(t.records, func(_ string, h *held) bool {
		return h.State != Done && h.State != Error
	})
}

// Reset is a full reset of the terminal (ESC c). A soft reset changes nothing
// here.
func (t *Tracker) Reset() { t.records = nil }

// Records is every record, the main one first and then by id.
func (t *Tracker) Records() []Record {
	out := make([]Record, 0, len(t.records))
	for _, h := range t.records {
		out = append(out, t.withApp(h))
	}
	slices.SortFunc(out, func(a, b Record) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// withApp is h's record, with its nearest parent's app if it has none.
func (t *Tracker) withApp(h *held) Record {
	r := h.Record
	for id := r.ID; r.App == "" && id != ""; {
		id = id[:max(strings.LastIndexByte(id, '/'), 0)]
		if p := t.records[id]; p != nil {
			r.App = p.App
		}
	}
	return r
}

// Status takes the records together. The terminal is blocked if any record
// is, the main one before a child, and otherwise in the main record's state.
// With no main record it's working if a child is, and otherwise unknown.
func (t *Tracker) Status() Status {
	var s Status
	var blocked, working *held // the children last updated
	for id, h := range t.records {
		if id == "" {
			continue
		}
		switch h.State {
		case Blocked:
			if blocked == nil || h.updated > blocked.updated {
				blocked = h
			}
		case Working:
			s.Working++
			if working == nil || h.updated > working.updated {
				working = h
			}
		}
	}
	main := t.records[""]
	from := main
	switch {
	case main != nil && main.State == Blocked:
	case blocked != nil:
		from = blocked
	case main == nil:
		from = working
	}
	s.Main = t.main()
	if from != nil {
		s.State, s.From = from.State, t.withApp(from)
	}
	return s
}

// End is how a turn ended.
type End string

const (
	NotEnded End = ""
	Finished End = "finished"
	Failed   End = "failed"
	// Stopped is a turn that was cancelled, or one finished by a program that
	// never reports Done. Nothing it reports tells those apart.
	Stopped End = "stopped"
)

// turnEnd is how a turn ended when the main record goes from one state to
// another. A program that goes, or clears its record, part way through says
// nothing about how its turn ended: NotEnded.
func turnEnd(from, to State) End {
	switch {
	case from == to:
		return NotEnded
	case to == Done:
		return Finished
	case to == Error:
		return Failed
	case to == Idle && (from == Working || from == Blocked):
		return Stopped
	}
	return NotEnded
}

// Shown is a record's title or msg made safe to show outside the terminal's
// own screen: without the characters that can't be seen but change what is,
// such as those that turn text right to left. The two joiners stay, as Persian
// spelling and emoji made of several need them, and so do signs that are drawn.
func Shown(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\u200c', r == '\u200d', unicode.Is(unicode.Prepended_Concatenation_Mark, r):
			return r
		case unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point),
			r >= 0xE0100 && r <= 0xE01EF: // variation selectors that emoji don't use
			return -1
		}
		return r
	}, text)
}
