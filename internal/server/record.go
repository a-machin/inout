package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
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
	rec := &protocol.SessionRecord{Title: claude.OneLine(f.Title), Summary: claude.OneLine(f.Summary),
		Now: claude.OneLine(f.Now.Text), PlanTotal: len(f.Plan)}
	for i, p := range f.Plan {
		if p.Status == "done" {
			rec.PlanDone++
		}
		if i < planSteps {
			rec.Plan = append(rec.Plan, protocol.PlanStep{Text: claude.Shorten(claude.OneLineWhole(p.Text), planStepLength), Status: p.Status})
		}
	}
	for _, l := range f.Links {
		rec.Links = append(rec.Links, protocol.SessionLink{URL: l.URL, Label: l.Label, Kind: l.Kind, State: l.State})
	}
	if t, err := time.Parse(time.RFC3339, f.UpdatedAt); err == nil {
		rec.UpdatedAt = t.Unix()
	}
	return rec, nil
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
	if err := json.Unmarshal(data, &f); err != nil {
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
// <repo>/.nvim/fterm/notes/<note id>.claude.json, "" when the tab has no note
// or no repo yet. It never asks git.
func (ts *Tabs) autoPath(r store.TabRecord) string {
	if r.NoteID == "" || r.Repo == "" {
		return ""
	}
	return filepath.Join(r.Repo, ".nvim", "fterm", "notes", r.NoteID+".claude.json")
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
