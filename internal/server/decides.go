package server

// This file is how much sessions decide without the user, and how the user
// hears that one is stuck. The first is the Decisions plugin's: it says every
// step there is (decides/steps), and InOut asks it for a change (decides/set)
// only when the user made one or said yes to it. It alone writes them, so what
// its own key shows and what InOut's slider shows are the same.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	decisionsPlugin = "decisions"
	decidesName     = "decides" // what the settings call names it
	whenStuckName   = "whenStuck"
)

var errNoSteps = errors.New("the Decisions plugin hasn't said how much sessions decide: it's off, not installed or too old")

// decideWords is each step in the words the slider has, with what it means.
var decideWords = map[int][2]string{
	protocol.DecidesNothing: {"nothing", "It asks you everything."},
	protocol.DecidesEasy:    {"the easy ones", "It asks about what changes the outcome, and takes its own calls on what's easy to undo."},
	protocol.DecidesMost:    {"all but what's hard to undo", "It asks only about what's hard to undo, and takes its own calls on the rest."},
	protocol.DecidesAll:     {"everything it can", "It takes its own calls on everything that stays on this computer. It still asks before a push, a pull request, a deploy or a message to somebody."},
}

func step(n int) bool { return n >= protocol.DecidesNothing && n <= protocol.DecidesAll }

func (s *Server) registerDecides() {
	s.pluginMethods["decides/steps"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		if c.Plugin != decisionsPlugin {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "only the Decisions plugin says how much sessions decide"}
		}
		var p protocol.Decides
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if !step(p.Default) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("default %d: want 1 to 4", p.Default)}
		}
		not := func(_ string, n int) bool { return !step(n) }
		maps.DeleteFunc(p.Projects, not)
		maps.DeleteFunc(p.Tabs, not)
		open := map[string]string{} // each tab there is, with the one it was reopened from
		for _, t := range s.tabs.Listed() {
			open[t.Record.ID] = t.Record.Reopened
		}
		s.plugMu.Lock()
		if !s.running(c.Plugin) {
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		}
		was := s.decidesWas
		s.decides, s.decidesWas = &p, &p
		if was != nil {
			was = s.withReopened(was, &p, open)
		}
		s.plugMu.Unlock()
		s.saveSteps()
		s.sendDecides(s.windows())
		s.sayRaised(was, &p)
		return nil, nil
	}
}

// stepIn is the step d has tab r on, or with no tab its project's sessions.
func stepIn(d *protocol.Decides, tab, project string) int {
	if n, own := d.Tabs[tab]; own {
		return n
	}
	if n, own := d.Projects[project]; own {
		return n
	}
	return d.Default
}

// withReopened is was with the steps of the tabs reopened since, which had them
// under another id as they closed: one that comes back on its own hasn't gone up.
// Each counts once. open is each tab there is, with the one it was reopened from.
// s.plugMu is held.
func (s *Server) withReopened(was, now *protocol.Decides, open map[string]string) *protocol.Decides {
	if s.stepsGone == nil {
		s.stepsGone = map[string]int{}
	}
	for id, n := range was.Tabs {
		if _, there := open[id]; !there {
			s.stepsGone[id] = n
		}
	}
	out := *was
	out.Tabs = either(was.Tabs, nil)
	for id, old := range open {
		n, gone := s.stepsGone[old]
		if !gone {
			continue
		}
		delete(s.stepsGone, old)
		if _, had := was.Tabs[id]; !had {
			if _, has := now.Tabs[id]; has {
				out.Tabs[id] = n
			}
		}
	}
	return &out
}

// savedSteps is what's kept of the steps over a restart.
type savedSteps struct {
	Last *protocol.Decides `json:"last"`
	Gone map[string]int    `json:"gone,omitempty"` // as stepsGone
}

// loadSteps has the first steps the plugin says compared with the last ones the
// server before this heard. Without them there's nothing to compare with.
func (s *Server) loadSteps() {
	data, err := os.ReadFile(paths.StepsSaid())
	var was savedSteps
	if err == nil {
		err = json.Unmarshal(data, &was)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("server: how much sessions decided before can't be read, so a step that went up meanwhile isn't said: %v", err)
		}
		return
	}
	if was.Last == nil || !step(was.Last.Default) {
		return
	}
	s.plugMu.Lock()
	s.decidesWas, s.stepsGone = was.Last, was.Gone
	s.plugMu.Unlock()
}

func (s *Server) saveSteps() {
	s.stepsFile.Lock() // so the newest is written last
	defer s.stepsFile.Unlock()
	s.plugMu.Lock()
	data, err := json.Marshal(savedSteps{Last: s.decidesWas, Gone: s.stepsGone})
	s.plugMu.Unlock()
	if err == nil {
		err = store.WriteFile(paths.StepsSaid(), data)
	}
	if err != nil {
		log.Printf("server: how much sessions decide can't be kept: %v", err)
	}
}

// sayRaised tells the user of what decides more in now than in was, whoever
// raised it: a step only the user may raise shouldn't go up unseen. One that only
// follows its project isn't said apart from it.
func (s *Server) sayRaised(was, now *protocol.Decides) {
	if was == nil {
		return // the first ever, so there's nothing to compare it with
	}
	var lines []raisedLine
	if was.Default < now.Default {
		lines = append(lines, raisedLine{who: "A project with no step of its own", was: was.Default, now: now.Default})
	}
	ids := func(a, b map[string]int) []string {
		return slices.Compact(slices.Sorted(maps.Keys(either(a, b))))
	}
	for _, p := range ids(was.Projects, now.Projects) {
		if a, b := stepIn(was, "", p), stepIn(now, "", p); a < b {
			lines = append(lines, raisedLine{project: p, who: s.projectWords(p), was: a, now: b})
		}
	}
	for _, id := range ids(was.Tabs, now.Tabs) {
		r, ok := s.tabs.listedRecord(id)
		if a, b := stepIn(was, id, r.ProjectID), stepIn(now, id, r.ProjectID); ok && a < b {
			lines = append(lines, raisedLine{tab: id, project: r.ProjectID, who: tabTitle(r), was: a, now: b})
		}
	}
	s.sayLines(lines)
}

func either(a, b map[string]int) map[string]int {
	out := maps.Clone(a)
	if out == nil {
		out = map[string]int{}
	}
	maps.Copy(out, b)
	return out
}

// sayMoved is sayRaised for tabs the user has moved out of project from. One with
// a step of its own keeps it, or the plugin says it has gone.
func (s *Server) sayMoved(moved map[string]string) {
	s.plugMu.Lock()
	d := s.decidesWas // the plugin goes by the same steps when it's back
	s.plugMu.Unlock()
	if d == nil {
		return
	}
	var lines []raisedLine
	for _, id := range slices.Sorted(maps.Keys(moved)) {
		r, ok := s.tabs.listedRecord(id)
		if _, own := d.Tabs[id]; own || !ok || !holdsAgent(r) {
			continue
		}
		if a, b := stepIn(d, "", moved[id]), stepIn(d, "", r.ProjectID); a < b {
			lines = append(lines, raisedLine{tab: id, project: r.ProjectID, who: tabTitle(r), was: a, now: b})
		}
	}
	s.sayLines(lines)
}

// raisedLine is one project or session that decides more than it did.
type raisedLine struct {
	tab, project, who string
	was, now          int
}

// sayLines puts each in the notifications and says them in every window's bottom
// bar, the first by name.
func (s *Server) sayLines(lines []raisedLine) {
	bar := ""
	for _, l := range lines {
		does := fmt.Sprintf("now decides %s (it was: %s)", decideWords[l.now][0], decideWords[l.was][0])
		text := l.who + " " + does
		bar = cmp.Or(bar, text)
		if l.tab != "" {
			text = does // the list has the session's name in front
		}
		s.recordIn(l.project, protocol.NotifyInOut, l.tab, text, "InOut")
	}
	switch n := len(lines) - 1; {
	case n < 0:
		return
	case n > 0:
		bar += fmt.Sprintf(" · %d more in the notifications", n)
	}
	for _, w := range s.windows() {
		w.send(protocol.Message{Type: protocol.TypeInfo, Text: bar})
	}
}

// sendDecides sends windows what the plugin last said, with none for nothing.
func (s *Server) sendDecides(windows []*client) {
	s.decidesMu.Lock() // so the newest goes last
	defer s.decidesMu.Unlock()
	s.plugMu.Lock()
	now := s.decides // never changed once it's set
	s.plugMu.Unlock()
	for _, w := range windows {
		w.sendReplacing(protocol.Message{Type: protocol.TypeDecides, Decides: now})
	}
}

// askSteps asks the plugin for step n for tab, or for project with no tab: 0
// is the project's or the default. Only the user's own change comes here, or
// one they said yes to.
func (s *Server) askSteps(tab, project string, n int) error {
	to := map[string]any{"step": n}
	switch {
	case n != 0 && !step(n):
		return fmt.Errorf("there's no step %d", n)
	case tab != "":
		if _, _, err := s.barTab(tab); err != nil {
			return errors.New("no such session")
		}
		to["tab"] = tab
	default:
		if _, err := s.project(project); err != nil {
			return err
		}
		to["project"] = project
	}
	s.plugMu.Lock()
	known := s.decides != nil
	s.plugMu.Unlock()
	if !known {
		return errNoSteps
	}
	return s.host.Send(decisionsPlugin, "decides/set", to)
}

// setWhenStuck gives tab id's session its own way of saying it's stuck, or with
// "" its project's again.
func (s *Server) setWhenStuck(id, how string) error {
	if how != "" {
		v, err := settings.ParseProject(whenStuckName, how)
		if err != nil {
			return err
		}
		how, _ = v.(string)
	}
	if _, _, err := s.barTab(id); err != nil {
		return errors.New("no such session")
	}
	s.updateListed(id, func(r *store.TabRecord) bool {
		changed := r.WhenStuck != how
		r.WhenStuck = how
		return changed
	})
	return nil
}

// askWhenStuck asks the user about an agent changing how a project's sessions
// say they're stuck, to text, or to raw, or cleared with neither.
func (s *Server) askWhenStuck(ask asker, p work.Project, text *string, raw json.RawMessage) error {
	to := settings.Move{Name: whenStuckName, To: raw}
	if text != nil {
		v, err := settings.ParseProject(whenStuckName, *text)
		if err != nil {
			return err
		}
		if to.To, err = settings.Raw(v); err != nil {
			return err
		}
	}
	_, err := s.askForProject(p, []settings.Move{to}, ask)
	return err
}

// decidesAnswer is what a settings call about decides answers.
type decidesAnswer struct {
	Decides int    `json:"decides"`
	Means   string `json:"means"`
	Own     bool   `json:"own"` // the project's, and not the default
	Note    string `json:"note,omitempty"`
}

// projectSteps is the step project's sessions are on, the default, and whether
// the first is the project's own.
func (s *Server) projectSteps(project string) (is, usual int, own bool, _ error) {
	s.plugMu.Lock()
	now := s.decides
	s.plugMu.Unlock()
	if now == nil {
		return 0, 0, false, errNoSteps
	}
	if is, own = now.Projects[project]; !own {
		is = now.Default
	}
	return is, now.Default, own, nil
}

// askDecides is the settings call reading how much a project's sessions decide,
// or asking for it to change. The user is asked every time, whoever asks and
// whichever way it goes.
func (s *Server) askDecides(r store.TabRecord, a settingsAsked, ask asker) (any, error) {
	if a.Project == "" {
		return nil, errors.New("decides is a project's: name the project, or this")
	}
	if a.IfEmpty {
		return nil, errors.New("ifEmpty isn't for decides")
	}
	p, err := s.settingsProject(r, a.Project)
	if err != nil && !errors.As(err, new(needsYes)) { // which every change here gets
		return nil, err
	}
	was, usual, own, err := s.projectSteps(p.ID)
	if err != nil {
		return nil, err
	}
	answer := decidesAnswer{Decides: was, Means: decideWords[was][0], Own: own}
	if a.Value == nil && !a.Clear {
		return answer, nil
	}
	to, will := 0, usual
	if a.Value != nil {
		if to, err = strconv.Atoi(strings.TrimSpace(*a.Value)); err != nil || !step(to) {
			return nil, errors.New("decides is 1 (nothing), 2 (the easy ones), 3 (all but what's hard to undo) or 4 (everything it can)")
		}
		will = to
	}
	if will == was && own == (to != 0) {
		answer.Note = "it was that already"
		return answer, nil
	}
	q := questionArgs{Title: fmt.Sprintf("Change what sessions in %s decide without you?", claude.OneLine(p.Name)), Yes: "change it",
		Body: fmt.Sprintf("Now: %s\nIt would be: %s. %s", decideWords[was][0], decideWords[will][0], decideWords[will][1])}
	if err := saidYes(ask(q)); err != nil {
		return nil, err
	}
	switch is, still, theirs, err := s.projectSteps(p.ID); {
	case err != nil:
		return nil, err
	case is != was || theirs != own || to == 0 && still != usual:
		return nil, errChangedMeanwhile // so it isn't what they said yes to
	}
	if err := s.askSteps("", p.ID, to); err != nil {
		return nil, err
	}
	return decidesAnswer{Decides: will, Means: decideWords[will][0], Own: to != 0, Note: "the user said yes, and the plugin has been told"}, nil
}
