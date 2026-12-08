package view

// This file is an Ask's answer card: its latest question, the one-line
// answer, the follow-ups to ask next and when it closes, and sending a
// follow-up to the main process, which types it into the Ask.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// askSocket is the main process's socket for follow-ups, in the data
// folder.
const askSocket = "ask.sock"

// askWait is the longest a follow-up waits for the main process.
const askWait = 3 * time.Second

// askHours is how long after its last answer an Ask closes when the
// setting says nothing.
const askHours = 4

// askInfo is what the main process keeps of an Ask (asks.json): the
// question it started with, and when it closes or that it's kept.
type askInfo struct {
	question string
	closesIn string // "" when it isn't counting down
	kept     bool
}

// storedAsk is one Ask in asks.json, as the main process writes it. Field
// names are matched without regard to case, so "answeredAt" and
// "AnsweredAt" both read.
type storedAsk struct {
	Tab        string
	Question   string
	AnsweredAt int64 // unix seconds
	Kept       bool
}

// readAsk is what <data>/asks.json says of the Ask in tab: when it's done
// (state "done") and not kept, how long until it closes, hours after its
// last answer. An Ask it doesn't have, or a file it can't read, gives
// nothing.
func readAsk(data, tab, state string, hours int, now time.Time) askInfo {
	if data == "" {
		return askInfo{}
	}
	b, err := os.ReadFile(filepath.Join(data, "asks.json"))
	if err != nil {
		return askInfo{}
	}
	var list []json.RawMessage
	var store struct{ Asks []json.RawMessage }
	if json.Unmarshal(b, &store) == nil && store.Asks != nil {
		list = store.Asks
	} else {
		json.Unmarshal(b, &list)
	}
	for _, raw := range list {
		var a storedAsk
		if json.Unmarshal(raw, &a) != nil || a.Tab != tab {
			continue
		}
		info := askInfo{question: notesfile.Clean(a.Question), kept: a.Kept}
		if !a.Kept && state == "done" && a.AnsweredAt > 0 {
			left := time.Unix(a.AnsweredAt, 0).Add(time.Duration(hours) * time.Hour).Sub(now)
			info.closesIn = formatLeft(max(left, 0))
		}
		return info
	}
	return askInfo{}
}

// formatLeft is d as "1h 10m", "45m" or "under a minute", rounded up so it
// never says less than is left.
func formatLeft(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	minutes := int(math.Ceil(d.Minutes()))
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
}

// verdict is the word an answer starts with: Yes, No or Here.
var verdict = regexp.MustCompile(`^(Yes|No|Here):`)

var verdictColours = map[string]string{"Yes": "done", "No": "red", "Here": "working"}

// card draws an Ask's answer card.
func (c *canvas) card(a record.AskCard, s snapshot) {
	question := a.Question
	if question == "" {
		question = strings.Join(strings.Fields(s.ask.question), " ")
	}
	bold := c.p.fg("text").Bold(true)
	for i, line := range wrap(question, c.w-3, c.w-3) {
		r := c.row()
		if i == 0 {
			r.put(" ", lipgloss.Style{}).put("❝", c.p.fg("accent").Bold(true)).put(" ", lipgloss.Style{})
		} else {
			r.put("   ", lipgloss.Style{})
		}
		r.put(line, bold).end()
	}
	answer := a.Answer
	if answer == "" {
		answer = a.Now
	}
	for i, line := range wrap(answer, c.w-1, c.w-1) {
		r := c.row().put(" ", lipgloss.Style{})
		if m := verdict.FindString(line); i == 0 && m != "" {
			r.put(m, c.p.fg(verdictColours[strings.TrimSuffix(m, ":")]).Bold(true))
			line = line[len(m):]
		}
		r.put(line, c.p.fg("text")).end()
	}
	if len(a.FollowUps) > 0 {
		c.rule()
		c.row().put(" Ask next", c.p.fg("muted")).end()
		for _, f := range a.FollowUps {
			c.row().put(" ", lipgloss.Style{}).put("› ", c.p.fg("accent").Bold(true)).
				target(target{kind: targetFollowUp, text: f, title: f}, seg{fit(f, c.w-3), c.p.fg("text").Underline(true)}).end()
		}
	}
	switch s.self.State {
	case "needs_you":
		line := "● needs you"
		if msg := strings.Join(strings.Fields(s.self.NeedsYou), " "); msg != "" {
			line += " · " + msg
		}
		c.rule()
		c.row().put(" "+fit(line, c.w-1), c.p.fg("needs_you")).end()
	case "working":
		c.rule()
		c.row().put(" ◌ working", c.p.fg("muted")).end()
	case "done":
		line := "✓ done"
		switch {
		case s.ask.kept:
			line += " · kept"
		case s.ask.closesIn != "":
			line += " · closes in " + s.ask.closesIn
		}
		c.rule()
		c.row().put(" ", lipgloss.Style{}).put("✓", c.p.fg("done")).put(strings.TrimPrefix(line, "✓"), c.p.fg("muted")).end()
	}
}

// SendFollowUp sends text to the Ask in tab through the main process's
// socket in the data folder: one line of {"tab", "text"}. The main
// process answers with one line, {"error": "..."} when it won't type it
// (Claude hasn't finished answering, say).
func SendFollowUp(data, tab, text string) error {
	if data == "" {
		return errors.New("Couldn't reach the Ask")
	}
	conn, err := net.DialTimeout("unix", filepath.Join(data, askSocket), askWait)
	if err != nil {
		return errors.New("Couldn't reach the Ask")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(askWait))
	line, _ := json.Marshal(map[string]string{"tab": tab, "text": text})
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return errors.New("Couldn't reach the Ask")
	}
	reply, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(reply) == 0 {
		return errors.New("Couldn't reach the Ask")
	}
	var answer struct{ Error string }
	json.Unmarshal(reply, &answer)
	if answer.Error != "" {
		return errors.New(ansi.Strip(answer.Error))
	}
	return nil
}
