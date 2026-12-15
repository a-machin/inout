package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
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
