package app

// This file is "Carry on at...": the bottom bar asks when the stopped sessions
// of the project A is in, or every one from the top level, carry on. The server
// keeps the time and starts them (its carryat.go).

import (
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// carryAsk is the question in the bar: for project, "" for every session, with
// when usage comes back as the server last said, 0 until it does.
type carryAsk struct {
	project string
	offer   protocol.CarryOffer
}

func (m *Model) askCarry() {
	p := m.viewed()
	m.mode, m.budgeting, m.carrying = modeRename, "", &carryAsk{project: p}
	m.input = NewInput("", m.set.Vim)
	m.send(protocol.Message{Type: protocol.TypeCarryAt, Project: p})
}

// carryArrived is the server's news of what is set, and of what it offers.
func (m *Model) carryArrived(c *protocol.Carry) {
	if c == nil {
		return
	}
	m.carrySet = c.Set
	if c.Offer != nil && m.carrying != nil && m.carrying.project == c.Offer.Project {
		m.carrying.offer = *c.Offer
	}
}

// setCarry sends what A typed. With nothing typed it's what the bar offers,
// which is nothing while a time is set.
func (m *Model) setCarry(typed string) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		if m.carryFor(m.carrying.project) != 0 {
			return
		}
		if m.carrying.offer.At == 0 {
			m.notice = "InOut can't see when your usage resets, so type a time"
			return
		}
		typed = "usage"
	}
	m.send(protocol.Message{Type: protocol.TypeCarryAt, Project: m.carrying.project, Text: typed})
}

// carryHelp is what the bar says after the empty field, "" when it asks for
// something else.
func (m *Model) carryHelp() string {
	if m.carrying == nil {
		return ""
	}
	now := m.now()
	if at := m.carrySet[m.carrying.project]; at != 0 {
		return " set for " + timetext.Soon(time.Unix(at, 0), now) + " · type a new time, usage or off"
	}
	if at := m.carryFor(m.carrying.project); at != 0 {
		return " every project's is " + timetext.Soon(time.Unix(at, 0), now) + " · type a time for this one, usage or off"
	}
	o := m.carrying.offer
	what := map[string]string{protocol.CarryFive: "when your five hours reset", protocol.CarryWeek: "when the week resets",
		protocol.CarryLimit: "when your limit lifts"}[o.What]
	if o.At == 0 || what == "" {
		return " 18:00 or 6pm"
	}
	return " ⏎ " + what + ", " + timetext.Soon(time.Unix(o.At, 0), now) + " · or type 18:00 or 6pm"
}

// carryFor is when the stopped sessions of project carry on: its own time, or
// the one for every session, 0 for neither.
func (m *Model) carryFor(project string) int64 {
	if at, own := m.carrySet[project]; own {
		return at // 0 is left out of the one for every session
	}
	return m.carrySet[""]
}
