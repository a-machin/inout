package digest

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
)

// kind is what an event is a sign of.
type kind int

const (
	typed        kind = iota // a message from the user
	correction               // one that pushes back; label is the topic
	interruption             // label is what Claude was doing
	rejection                // label is the tool
	toolError                // label is the tool and what went wrong
	hookError                // label is the hook
	command                  // a shell command Claude ran
	ownCommand               // one the user ran with !
	compaction
)

// event is one thing that happened in a session. text is set only for
// the user's own words, and is as typed: it goes through excerpt before it is
// shown. label is safe to show.
type event struct {
	kind    kind
	id      string // the same for a record copied into another transcript
	session string
	cwd     string
	label   string
	text    string
}

// source is one conversation. session is the main session's, for a subagent's
// too.
type source struct {
	path, session string
	subagent      bool
}

// found is what there is of the week.
type found struct {
	files       []source
	toolResults map[string]int // saved tool outputs, by session
	unreadable  int
}

// findFiles lists the conversations written to since then, and counts the tool
// outputs saved under outputs.
func findFiles(r conversation.Reader, outputs string, since time.Time) (found, error) {
	list, unread, err := r.List(conversation.Query{Since: since, Subagents: true})
	if err != nil {
		return found{}, err
	}
	out := found{unreadable: unread, toolResults: savedOutputs(outputs, since)}
	for _, s := range list {
		f := source{path: s.Path, session: s.ID}
		if s.Parent != "" {
			f.session, f.subagent = s.Parent, true
		}
		out.files = append(out.files, f)
	}
	return out, nil
}

// savedOutputs is how many tool outputs Claude Code saved for each session
// since then, each <project>/<session>/tool-results/<name>.txt under root.
// They aren't conversations, are never opened, and one that's a link isn't counted.
func savedOutputs(root string, since time.Time) map[string]int {
	out := map[string]int{}
	if root == "" {
		return out
	}
	all := os.DirFS(root)
	folders, _ := fs.Glob(all, "*/*/tool-results")
	seen := map[string]bool{} // as one project's folder can be a link to another's
	for _, folder := range folders {
		real, err := filepath.EvalSymlinks(filepath.Join(root, folder))
		if err != nil || seen[real] {
			continue
		}
		seen[real] = true
		session := path.Base(path.Dir(folder))
		fs.WalkDir(all, folder, func(name string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || path.Ext(name) != ".txt" {
				return nil
			}
			if info, err := d.Info(); err == nil && !info.ModTime().Before(since) {
				out[session]++
			}
			return nil
		})
	}
	return out
}

// scanned is what one transcript holds for the week.
type scanned struct {
	events   []event
	cwd      string // the first folder it ran in during the week, "" when nothing did
	badLines int
}

// scanner is where a conversation has got to.
type scanner struct {
	scanned
	source
	since    time.Time
	in       bool                // whether the record being read is from the week
	rec      *conversation.Entry // that record
	tools    map[string]string   // each call's tool, for its result
	doing    string              // what Claude last did
	replied  bool                // whether Claude has done anything yet to push back on
	rejected bool                // whether the user turned a call down since Claude last did anything
}

// scan reads the conversation f. Records from before since only say what the
// later ones are about: which tool a result is for, or that there was a
// reply to push back on.
func scan(r conversation.Reader, f source, since time.Time) (scanned, error) {
	s := &scanner{source: f, since: since, tools: map[string]string{}}
	_, err := r.Read(f.path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		switch {
		case !e.Bad:
			s.rec = e
			s.record()
		case !e.Provisional: // or it's still being written
			s.badLines++
		}
		return true
	})
	return s.scanned, err
}

func (s *scanner) record() {
	e := s.rec
	s.in = !e.Time.IsZero() && !e.Time.Before(s.since)
	if s.in && s.cwd == "" {
		s.cwd = e.Cwd
	}
	switch {
	case e.Role == conversation.RoleAgent:
		if !slices.ContainsFunc(e.Parts, func(p conversation.Part) bool { return p.Origin == conversation.Program }) {
			s.reply()
		}
	case e.Role == conversation.RoleUser:
		s.user()
	default:
		s.system()
	}
}

// emit adds an event for the record being read. id tells apart several from
// one record; a tool call's own id wins, as a call is copied with it.
func (s *scanner) emit(k kind, id, label, text string) {
	if !s.in {
		return
	}
	if !strings.HasPrefix(id, "call:") {
		rec := s.rec.ID
		if rec == "" {
			rec = fmt.Sprintf("%s:%d", s.path, s.rec.Offset)
		}
		id = rec + ":" + id
	}
	cwd := s.rec.Cwd
	if cwd == "" {
		cwd = s.cwd
	}
	s.events = append(s.events, event{kind: k, id: id, session: s.session, cwd: cwd, label: label, text: text})
}

func (s *scanner) reply() {
	s.replied, s.rejected = true, false
	for i, p := range s.rec.Parts {
		switch p.Kind {
		case conversation.Message:
			s.doing = "writing a reply"
		case conversation.ToolCall:
			s.doing = toolName(p.Call.Name)
			if p.Call.Kind == conversation.Shell {
				ran := commandLabels(p.Call.Command)
				if len(ran) > 0 {
					// The last is what the call was for: cd and set-up come first.
					s.doing += " (" + ran[len(ran)-1] + ")"
				}
				for j, c := range ran {
					id := fmt.Sprintf("%d:%d", i, j)
					if p.Call.ID != "" {
						id = fmt.Sprintf("call:%s:%d", p.Call.ID, j)
					}
					s.emit(command, id, c, "")
				}
			}
			s.tools[p.Call.ID] = s.doing
		}
	}
}

// user is a record given to Claude as the user's: a message, or what calls gave
// back.
func (s *scanner) user() {
	e := s.rec
	side := s.subagent || e.Subagent
	if e.Queued && side {
		return
	}
	for i, p := range e.Parts {
		switch p.Kind {
		case conversation.ToolResult:
			s.result(p.Result)
		case conversation.Interruption:
			// Turning a call down interrupts too: that's one act, not two.
			if side || e.Queued || s.rejected || p.Origin == conversation.Injected || p.Origin == conversation.Summary {
				continue
			}
			doing := s.doing
			if doing == "" {
				doing = "starting"
			}
			s.emit(interruption, fmt.Sprint(i), doing, "")
		}
	}
	if side || e.Has(conversation.ToolResult) {
		return
	}
	s.own()
	if e.Typed != "" {
		s.typed(e.Typed)
	}
}

// system is a record of Claude Code's own.
func (s *scanner) system() {
	for _, p := range s.rec.Parts {
		switch p.Kind {
		case conversation.Compaction:
			// A subagent's isn't the session running out of room.
			if !s.subagent && !s.rec.Subagent {
				s.emit(compaction, "", "", "")
			}
		case conversation.HookError:
			did := "failed"
			if p.Hook.Blocked {
				did = "blocked"
			}
			s.emit(hookError, "hook", hookLabel(p.Hook.Name, did, p.Hook.Command), "")
		}
	}
	s.own()
}

// result is what a call gave back.
func (s *scanner) result(r *conversation.Result) {
	tool := s.tools[r.CallID]
	if tool == "" {
		tool = "[tool]"
	}
	id := ""
	if r.CallID != "" {
		id = "call:" + r.CallID + ":result"
	}
	switch r.Status {
	case conversation.Rejected:
		s.rejected = true
		s.emit(rejection, id, tool, "")
	case conversation.Failed: // for one that was stopped, the interruption after it counts
		if label, counted := toolErrorLabel(r.Text); counted {
			s.emit(toolError, id, tool+": "+label, "")
		}
	}
}

// typed is a message the user typed.
func (s *scanner) typed(text string) {
	s.emit(typed, "typed", "", text)
	if s.replied {
		if topic := correctionTopic(text); topic != "" {
			s.emit(correction, "correction", topic, text)
		}
	}
	// What Claude did before this message isn't what the user stops next.
	s.rejected, s.doing = false, ""
}

// own is the shell commands the user ran in the record, when that's how it starts.
func (s *scanner) own() {
	n := 0
	for _, p := range s.rec.Parts {
		if p.Kind != conversation.Message {
			continue
		}
		if n == 0 && len(p.Commands) == 0 {
			return
		}
		for _, ran := range p.Commands {
			for j, c := range commandLabels(ran) {
				s.emit(ownCommand, fmt.Sprintf("own%d:%d", n, j), c, "")
			}
			n++
		}
	}
}
