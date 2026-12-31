package server

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/charmbracelet/x/ansi"
)

// decisionsDir is where the decisions plugin keeps its session records:
// INOUT_DECISIONS_DIR when set (tests), else ~/.claude/decisions. "" when
// the home folder can't be found.
func decisionsDir() string {
	if d := os.Getenv("INOUT_DECISIONS_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "decisions")
}

// findRecord is the path of Claude session sessionID's record under dir
// (dir/<repo folder>/session-<id>.json), or "" when it has none. An id with
// a glob or path character in it finds nothing.
func findRecord(dir, sessionID string) string {
	files := recordFiles(dir, sessionID)
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// recordFiles is every record file of Claude session sessionID under dir,
// one per repo folder that has one, as findRecord finds them.
func recordFiles(dir, sessionID string) []string {
	if dir == "" || sessionID == "" || strings.ContainsAny(sessionID, `/\*?[`) {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "session-"+sessionID+".json"))
	return files
}

// recordFile is the shape of the decisions plugin's record file; only what
// InOut shows is read.
type recordFile struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Now     struct {
		Text string `json:"text"`
	} `json:"now"`
	Plan []struct {
		Text   string `json:"text"`
		Status string `json:"status"`
	} `json:"plan"`
	Links []struct {
		URL   string `json:"url"`
		Label string `json:"label"`
		Kind  string `json:"kind"`
		State string `json:"state"`
	} `json:"links"`
	UpdatedAt string `json:"updatedAt"`
}

// readRecord reads the record file at path. The summary and now line are
// cut to one line; the plan counts its top-level items, not their steps, and
// lists the first planSteps of them, each cut to one line.
// planSteps is the most plan items a record gives, and planStepLength the
// most characters of each.
const (
	planSteps      = 12
	planStepLength = 80
)

func readRecord(path string) (*protocol.SessionRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f recordFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	strip := func(s string) string { return ansi.Strip(s) }
	rec := &protocol.SessionRecord{Title: claude.OneLine(strip(f.Title)), Summary: claude.OneLine(strip(f.Summary)),
		Now: claude.OneLine(strip(f.Now.Text)), PlanTotal: len(f.Plan)}
	for i, p := range f.Plan {
		if p.Status == "done" {
			rec.PlanDone++
		}
		if i < planSteps {
			rec.Plan = append(rec.Plan, protocol.PlanStep{Text: claude.Shorten(claude.OneLineWhole(strip(p.Text)), planStepLength), Status: p.Status})
		}
	}
	for _, l := range f.Links {
		rec.Links = append(rec.Links, protocol.SessionLink{URL: strip(l.URL), Label: claude.OneLineWhole(strip(l.Label)), Kind: strip(l.Kind), State: claude.OneLineWhole(strip(l.State))})
	}
	if t, err := time.Parse(time.RFC3339, f.UpdatedAt); err == nil {
		rec.UpdatedAt = t.Unix()
	}
	return rec, nil
}

// decodeLoose is json.Unmarshal that leaves out a field of another type
// instead of failing: Unmarshal fills in the rest and reports the type error
// last, so only a file that isn't JSON at all is an error. Older writers
// wrote some fields in other shapes.
func decodeLoose(data []byte, v any) error {
	err := json.Unmarshal(data, v)
	var odd *json.UnmarshalTypeError
	if errors.As(err, &odd) {
		return nil
	}
	return err
}

// autoFile is the shape of the file InOut writes after each turn of a Claude
// session (<note>.claude.json): a dossier, or an Ask's card, which has an
// answer where the dossier has a summary. Only what is shown is read.
type autoFile struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Answer  string `json:"answer"`
	Now     string `json:"now"`
	Tasks   []struct {
		State string `json:"state"`
	} `json:"tasks"`
	Session string `json:"session"`
	At      int64  `json:"at"`
}

// readAuto reads the file at path: the account, and the session it is from
// ("" when the file doesn't say). Its text is made safe to show but not cut,
// for a box that wraps it. UpdatedAt is when the file says it was made, or its
// mod time when it doesn't.
func readAuto(path string) (rec *protocol.SessionRecord, session string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var f autoFile
	if err := decodeLoose(data, &f); err != nil {
		return nil, "", err
	}
	clean := func(s string) string { return claude.OneLineWhole(ansi.Strip(s)) }
	rec = &protocol.SessionRecord{Title: clean(f.Title), Summary: clean(f.Summary), Now: clean(f.Now), PlanTotal: len(f.Tasks), UpdatedAt: f.At}
	if rec.Summary == "" {
		rec.Summary = clean(f.Answer)
	}
	for _, t := range f.Tasks {
		if t.State == "done" {
			rec.PlanDone++
		}
	}
	if rec.UpdatedAt == 0 {
		rec.UpdatedAt = info.ModTime().Unix()
	}
	return rec, f.Session, nil
}

// autoPath is where InOut writes the account for the tab r's note:
// <note id>.claude.json in its repo's notes folder, "" when the tab has no note
// or no repo yet. It never asks git.
func (ts *Tabs) autoPath(r store.TabRecord) string {
	if r.NoteID == "" || r.Repo == "" {
		return ""
	}
	return filepath.Join(paths.Notes(r.Repo), r.NoteID+".claude.json")
}

// autoState is a tab's account as last read: the file it came from, that file's
// mod time then, and the account and the session it says it is from.
type autoState struct {
	path    string
	mod     time.Time
	rec     *protocol.SessionRecord
	session string
}

// refresh is the state for the file at path: the same when the path and mod
// time are, read again when either changed, and empty with no path or file. A
// file that can't be read leaves the last account when the path is the same.
// It does file work, so never with ts.mu held.
func (a autoState) refresh(path string) autoState {
	if path == "" {
		return autoState{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return autoState{}
	}
	if path != a.path {
		a = autoState{path: path}
	}
	if info.ModTime().Equal(a.mod) {
		return a
	}
	if rec, session, err := readAuto(path); err == nil {
		a.rec, a.session = rec, session
	}
	a.mod = info.ModTime()
	return a
}

// shownFor is the account to show for a tab in Claude session session: none
// with no session, or when the file says it is from another one.
func (a autoState) shownFor(session string) *protocol.SessionRecord {
	if session == "" || (a.session != "" && a.session != session) {
		return nil
	}
	return a.rec
}

// How much of the summary's long parts a window is sent: at most
// detailItems of each list and detailLength characters of each text.
const (
	detailItems  = 30
	detailLength = 400
)

// detailFile is the parts of the summary's file that readAuto leaves out. It
// reads the same file, as a dossier or an Ask's card.
type detailFile struct {
	Tasks []struct {
		Name   string `json:"name"`
		State  string `json:"state"`
		Detail string `json:"detail"`
	} `json:"tasks"`
	Links []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Note  string `json:"note"`
	} `json:"links"`
	Decisions []string `json:"decisions"`
	Details   []string `json:"details"`
	Question  string   `json:"question"`
	FollowUps []string `json:"follow_ups"`
	Session   string   `json:"session"`
}

// planStates is how the summary's plan states are named in the protocol.
var planStates = map[string]string{
	"done":        "done",
	"in_progress": "active",
	"pending":     "todo",
	"blocked":     "blocked",
}

// readDetail reads the long parts of the summary at path for Claude session
// session: nil when the file says it is from another one. Text is made safe
// on one line and cut to detailLength, each list to detailItems. A link that
// isn't http or https is left out.
func readDetail(path, session string) (*protocol.RecordDetail, error) {
	return readDetailWith(path, session, func(s string) string { return s })
}

// readDetailWith is readDetail with each text put through safe before it's
// cut, as a key that has been cut can't be told from any other word.
func readDetailWith(path, session string, safe func(string) string) (*protocol.RecordDetail, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f detailFile
	if err := decodeLoose(data, &f); err != nil {
		return nil, err
	}
	if f.Session != "" && session != "" && f.Session != session {
		return nil, nil
	}
	clean := func(s string) string {
		return claude.Shorten(safe(claude.OneLineWhole(ansi.Strip(s))), detailLength)
	}
	// strs is list cleaned, without what's empty, and cut to detailItems.
	strs := func(list []string) []string {
		var out []string
		for _, s := range list {
			if s = clean(s); s != "" && len(out) < detailItems {
				out = append(out, s)
			}
		}
		return out
	}
	d := &protocol.RecordDetail{Decided: strs(f.Decisions), Details: strs(f.Details), Question: clean(f.Question), FollowUps: strs(f.FollowUps)}
	for _, t := range f.Tasks {
		if len(d.Plan) < detailItems {
			d.Plan = append(d.Plan, protocol.PlanStep{Text: clean(t.Name), Status: planStates[t.State], Note: clean(t.Detail)})
		}
	}
	for _, l := range f.Links {
		u, err := url.Parse(strings.TrimSpace(l.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		if len(d.Links) < detailItems {
			d.Links = append(d.Links, protocol.SessionLink{Label: clean(l.Title), URL: u.String(), State: clean(l.Note)})
		}
	}
	return d, nil
}

// autoSource is where tab id's summary file is and the Claude session the
// tab is in: "" for either when it has none. It holds ts.mu only to read
// the tab's record.
func (ts *Tabs) autoSource(id string) (path, session string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return "", ""
	}
	r := e.tab.Record
	ts.mu.Unlock() // autoPath reads the disk
	session = r.ClaudeSession
	if r.Claude != nil && r.Claude.ID != "" {
		session = r.Claude.ID
	}
	return ts.autoPath(r), session
}

// record answers a window's ask for what tab m.Tab's summary says in full,
// to that window only. The file is read off the reader goroutine, with no
// lock held and git not asked. A tab with no summary, one with no session,
// and a file that is missing, broken or another session's get an answer with
// no detail. A window has one read at a time: an ask that comes while one
// runs waits, and a newer ask replaces it, so asking over and over starts no
// more reads.
func (c *client) record(m protocol.Message) {
	c.recMu.Lock()
	c.recNext = &m
	if c.recBusy {
		c.recMu.Unlock()
		return
	}
	c.recBusy = true
	c.recMu.Unlock()
	go func() {
		for {
			c.recMu.Lock()
			ask := c.recNext
			c.recNext = nil
			if ask == nil {
				c.recBusy = false
				c.recMu.Unlock()
				return
			}
			c.recMu.Unlock()
			reply := protocol.Message{Type: protocol.TypeRecord, ID: ask.ID, Tab: ask.Tab}
			if path, session := c.srv.tabs.autoSource(ask.Tab); path != "" && session != "" {
				if d, err := readDetail(path, session); err == nil {
					reply.Detail = d
				}
			}
			c.send(reply)
		}
	}()
}
