package app

// This file is "Carry on stopped sessions later": the bottom bar asks when the stopped sessions
// of the project A is in, or every one from the top level, carry on. The server
// keeps the time and starts them (its carryat.go).

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// carryAsk is the question in the bar: for project, "" for every session, with
// what the server offers, empty until it answers.
type carryAsk struct {
	project string
	offer   protocol.CarryOffer
}

func (m *Model) askCarry() {
	p := m.viewed()
	m.mode, m.budgeting, m.carrying = modeRename, "", &carryAsk{project: p}
	m.input, m.refused = NewInput("", m.set.Vim), refusal{}
	m.send(protocol.Message{Type: protocol.TypeCarryAt, Project: p})
}

// carryArrived is the server's news of what is set, and of what it offers.
func (m *Model) carryArrived(c *protocol.Carry) {
	if c == nil {
		return
	}
	m.carrySet = c.Set
	if c.Offer != nil && m.carrying != nil && m.carrying.project == c.Offer.Project {
		m.carrying.offer, m.refused = *c.Offer, refusal{}
	}
}

// setCarry sends what A typed, or gives why it can't be. With nothing typed
// it's what the bar offers, which is nothing while a time is set.
func (m *Model) setCarry(typed string) (refused string) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		if m.carryFor(m.carrying.project) != 0 {
			return ""
		}
		typed = protocol.CarryUsage
	}
	if protocol.CarryWord(typed) == protocol.CarryUsage && m.carrying.offer.At == 0 {
		return "reset time unknown, so type 18:00"
	}
	if _, ok := timetext.Next(typed, m.now()); !ok && protocol.CarryWord(typed) == "" {
		return "not a time: type 18:00 or 6pm, or off"
	}
	m.send(protocol.Message{Type: protocol.TypeCarryAt, Project: m.carrying.project, Text: typed})
	return ""
}

// carryNarrow is the bar's width under which "⏎ set" gives way to what the
// sessions cost.
const carryNarrow = 110

// carryHelp is what the bar says after the field, "" when it asks for something
// else: what to type while it's empty, and what the sessions it starts cost, in
// the longest words that fit. before is how wide the bar is up to there.
func (m *Model) carryHelp(before int) string {
	if m.carrying == nil {
		return ""
	}
	now, o, costs := m.now(), m.carrying.offer, m.carryCosts()
	helps := []string{""}
	if m.input.Value() == "" {
		if at := m.carrySet[m.carrying.project]; at != 0 {
			return " now " + timetext.Soon(time.Unix(at, 0), now) + " · new time, usage or off"
		}
		if at := m.carryFor(m.carrying.project); at != 0 {
			return " all at " + timetext.Soon(time.Unix(at, 0), now) + " · here: time, usage or off"
		}
		what := map[string]string{protocol.CarryFive: "when your five hours reset", protocol.CarryWeek: "when the week resets",
			protocol.CarryLimit: "when your limit lifts"}[o.What]
		if helps = []string{" 18:00 or 6pm"}; o.At != 0 && what != "" {
			at := timetext.Soon(time.Unix(o.At, 0), now)
			helps = []string{" ⏎ " + what + ", " + at + " · or type 18:00 or 6pm"}
			helps = append(helps, " ⏎ "+at)
		}
	}
	hints, _ := m.modeHints()
	room := m.shellLayout().Bar.W - before - 2 - hintsWidth(m.escTwice(hints))
	if len(costs) == 0 {
		if ansi.StringWidth(helps[0]) <= room {
			return helps[0]
		}
		return helps[len(helps)-1]
	}
	if all := helps[0] + costs[0]; ansi.StringWidth(all) <= room {
		return all
	}
	help := helps[len(helps)-1]
	for _, c := range costs {
		if ansi.StringWidth(help+c) <= room {
			return help + c
		}
	}
	return help + costs[len(costs)-1]
}

// carryCosts is how many sessions would start and what each costs, the longest
// way of saying it first, nil with none to start or when Enter starts none.
func (m *Model) carryCosts() []string {
	n := m.carrying.offer.Start
	typed := strings.ToLower(strings.TrimSpace(m.input.Value()))
	switch {
	case n == 0:
		return nil
	case typed == "":
		if m.carryFor(m.carrying.project) != 0 {
			return nil
		}
	case typed != "usage" && typed != "reset" && (typed == "0" || !strings.ContainsAny(typed, "0123456789")):
		return nil // off, or no time yet
	}
	count := " · "
	if what := m.carrying.offer.What; typed != "" && (what == protocol.CarryLimit || what == protocol.CarryWeek) {
		count += "up to " // a time before that may leave some stopped
	}
	count += plural(n, "session")
	return []string{count + ", read again in full if quiet over an hour", count + ", reread in full if quiet 1h+", count + ", reread in full"}
}

// carryFor is when the stopped sessions of project carry on: its own time, or
// the one for every session, 0 for neither.
func (m *Model) carryFor(project string) int64 {
	if at, own := m.carrySet[project]; own {
		return at // 0 is left out of the one for every session
	}
	return m.carrySet[""]
}
