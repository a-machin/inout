package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

// SessionRecord is a session's record file (session-<id>.json, beside the
// decisions): what the session is about, its plan, and the pages it made. It
// is the mod's format; keys this
// package has no field for are kept under Extra and written back.
type SessionRecord struct {
	Version int           `json:"version"`
	Session string        `json:"session"`
	Title   string        `json:"title,omitempty"`
	Summary string        `json:"summary,omitempty"`
	Now     *SessionNow   `json:"now,omitempty"`
	Plan    []PlanItem    `json:"plan"`
	Links   []SessionLink `json:"links"`
	// ContinuedFrom is the session id this record was carried over from.
	ContinuedFrom string `json:"continuedFrom,omitempty"`
	UpdatedAt     string `json:"updatedAt"`
	UpdatedBy     string `json:"updatedBy"`

	Extra Extra `json:"-"`
}

// SessionNow is what the session is doing now and the decisions it waits on.
type SessionNow struct {
	Text    string   `json:"text"`
	WaitsOn []string `json:"waitsOn,omitempty"`
}

// PlanItem is one step of the plan, with sub-steps one level down.
type PlanItem struct {
	Text    string     `json:"text"`
	Status  string     `json:"status"`
	Note    string     `json:"note,omitempty"`
	WaitsOn []string   `json:"waitsOn,omitempty"`
	Steps   []PlanItem `json:"steps,omitempty"`
}

// SessionLink is a pull request, artifact or other page the session made.
type SessionLink struct {
	URL       string `json:"url"`
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	State     string `json:"state,omitempty"`
	CheckedAt string `json:"checkedAt,omitempty"`
	AddedBy   string `json:"addedBy"`
}

type plainSessionRecord SessionRecord

func (v *SessionRecord) UnmarshalJSON(b []byte) (err error) {
	var p plainSessionRecord
	if err = json.Unmarshal(b, &p); err == nil {
		*v = SessionRecord(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}

func (v SessionRecord) MarshalJSON() ([]byte, error) {
	return withExtra(plainSessionRecord(v), v.Extra)
}

var unsafeInSession = onuse.Pattern(`[^A-Za-z0-9_-]`)

// SessionFile is the path of a session's record in dir.
func SessionFile(dir, session string) string {
	return filepath.Join(dir, "session-"+unsafeInSession().ReplaceAllString(session, "-")+".json")
}

// ReadSession reads a session's record: nil, nil when it has none, an error
// when the file isn't valid JSON.
func ReadSession(dir, session string) (*SessionRecord, error) {
	b, err := ReadFile(SessionFile(dir, session))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r SessionRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}

	return &r, nil
}

// WriteSession writes a record to a temp file and renames it into place,
// indented by two spaces as the mod writes it.
func WriteSession(dir string, r *SessionRecord) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if r.Plan == nil {
		r.Plan = []PlanItem{}
	}
	if r.Links == nil {
		r.Links = []SessionLink{}
	}
	compact, err := json.Marshal(r)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, compact, "", "  "); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-session-")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(buf.Bytes())
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o644)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), SessionFile(dir, r.Session)); err != nil {
		os.Remove(tmp.Name())
		return err
	}

	return nil
}
