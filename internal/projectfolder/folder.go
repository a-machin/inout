// Package projectfolder writes a project out as a plain folder that people can
// read without InOut. inout project export uses it. It never sends anything
// anywhere, starts anything or asks a model.
//
// The pages (brief.md, forum.md, board.md, decisions.md, sessions/) are for
// people, and data/ is the same again as JSON, for programs.
package projectfolder

import (
	"encoding/json"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/work"
)

// Version is the shape of data/. It goes up when a program written for the last
// one would get a folder wrong.
const Version = 1

// A file somebody put in a project's folder can be any size.
const (
	maxFile  = 1 << 20
	maxData  = 64 << 20
	maxFiles = 2000
	maxInAll = 50 << 20 // of the project's files together
)

// Folder is a project as its folder has it. Everything in it has been through
// the check for passwords.
type Folder struct {
	About     About
	Posts     []work.Post
	Cards     []board.Card
	Decisions []Decision
	Sessions  []Session
	Notes     string // notes.md
	Mine      string // the user's own notes, "" when they weren't asked for
	Files     []File // the project's other markdown
}

// About is data/project.json.
type About struct {
	InoutProject int                        `json:"inoutProject"`
	From         From                       `json:"from"`
	Name         string                     `json:"name"`
	Ticket       string                     `json:"ticket,omitempty"`
	Created      int64                      `json:"created,omitempty"`
	Archived     bool                       `json:"archived,omitempty"`
	Repo         *Repo                      `json:"repo,omitempty"`
	Settings     map[string]json.RawMessage `json:"settings,omitempty"`
	LeftOut      []Left                     `json:"leftOut,omitempty"`
}

// From is where and when the folder was written.
type From struct {
	OS    string `json:"os,omitempty"`
	InOut string `json:"inout,omitempty"`
	Saved string `json:"saved,omitempty"`
}

// Repo is the project's repo, by what another computer can know it by.
type Repo struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty"`
}

// Left is something that isn't in the folder, and why. Secret is that it
// looked like a password. It never says what that was.
type Left struct {
	Where  string `json:"where"`
	Why    string `json:"why,omitempty"`
	Secret bool   `json:"secret,omitempty"`
}

// secrets is how many places something that looked like a password was taken
// out of.
func (a About) secrets() (n int) {
	for _, l := range a.LeftOut {
		if l.Secret {
			n++
		}
	}
	return n
}

// File is one of the project's own files, by its path under files/.
type File struct{ Path, Text string }

// Decision is one from the decisions pane.
type Decision struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Kind        string   `json:"kind,omitempty"`
	Group       string   `json:"group,omitempty"`
	State       string   `json:"state,omitempty"`
	Problem     string   `json:"problem,omitempty"`
	Scenario    string   `json:"scenario,omitempty"`
	Options     []Option `json:"options,omitempty"`
	Recommended string   `json:"recommended,omitempty"`
	Why         string   `json:"why,omitempty"` // of what was recommended
	Chose       string   `json:"chose,omitempty"`
	Said        string   `json:"said,omitempty"`      // in the user's own words
	Condition   string   `json:"condition,omitempty"` // of the answer
	Reason      string   `json:"reason,omitempty"`    // for going against a call
	By          string   `json:"by,omitempty"`        // user or claude, "" when it's open
	Asked       string   `json:"asked,omitempty"`     // as the plugin writes it, RFC 3339
	Answered    string   `json:"answered,omitempty"`
	Outcomes    []string `json:"outcomes,omitempty"`
	Session     string   `json:"session,omitempty"` // a Session's ID
}

// Option is one of a decision's.
type Option struct {
	Label   string   `json:"label"`
	Changes string   `json:"changes,omitempty"`
	Pros    []string `json:"pros,omitempty"`
	Cons    []string `json:"cons,omitempty"`
}

// Session is what InOut knows of a session, without its conversation.
type Session struct {
	ID      string   `json:"id"` // "s1", "s2", ... in this folder
	Key     string   `json:"key,omitempty"`
	Title   string   `json:"title,omitempty"`
	Role    string   `json:"role,omitempty"`
	Agent   string   `json:"agent,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Started int64    `json:"started,omitempty"`
	Closed  int64    `json:"closed,omitempty"`    // 0 when it was open
	Moved   bool     `json:"carriedOn,omitempty"` // its conversation is another session's since
	Unread  bool     `json:"-"`                   // what it was for is there, and can't be read
	Summary string   `json:"summary,omitempty"`
	Now     string   `json:"now,omitempty"`
	Plan    []Step   `json:"plan,omitempty"`
	Links   []Link   `json:"links,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	Closing []string `json:"closingAnswers,omitempty"`
}

// Step is a step of a session's plan.
type Step struct {
	Text   string `json:"text"`
	Status string `json:"status,omitempty"`
	Note   string `json:"note,omitempty"`
	Steps  []Step `json:"steps,omitempty"`
}

// Link is a page a session made.
type Link struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
	State string `json:"state,omitempty"`
}

// Name is what a session is called: its key and title.
func (s Session) Name() string {
	switch {
	case s.Key != "" && s.Title != "":
		return s.Key + " " + s.Title
	case s.Key+s.Title == "":
		return "A session with no name"
	}
	return s.Key + s.Title
}
