package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/oneshot"
	"github.com/AaronMachin/inout/internal/spend"
)

// Kind is which record a run writes: a tab's dossier or an Ask's answer card.
type Kind int

const (
	KindDossier Kind = iota
	KindAsk
)

// Job is one update of a tab's record: the tab, the note the record sits beside,
// the session's transcript, the folder claude runs in, the model (haiku or
// sonnet) and the claude program.
type Job struct {
	Kind       Kind
	Tab        string
	NotePath   string
	Reader     conversation.Reader // of the agent whose transcript it is
	Transcript string
	Cwd        string
	Model      string
	Claude     string
	// Turn is which of the turns the user began it's of. Only the notes use it.
	Turn int
	// Asked is that the user asked for it, so it goes ahead on low token use.
	Asked bool
	// Permit is leave to spend the tokens, which Run needs.
	Permit *spend.Permit
}

// Use is what the job is on the list of what spends tokens.
func (j Job) Use() spend.Use {
	if j.Kind == KindAsk {
		return spend.AskCards
	}
	return spend.Records
}

// Timeout is how long claude has before it's killed, as the floatterm's limit.
var Timeout = 2 * time.Minute

// ErrNoTurn is Run's error for a transcript with no prompt of A's in it: there's
// nothing to update the record from, which isn't a failure.
var ErrNoTurn = errors.New("no turn in the transcript")

// Run asks claude for the job's record updated from the latest turn, as the
// floatterm did: the current record and the turn on stdin, redacted, and the
// reply in the dossier's or the Ask's schema. It returns a *Dossier or an
// *AskCard, normalised, and writes nothing. claude is killed at Timeout, or when
// the job's Permit ends.
func Run(j Job) (any, error) {
	began := time.Now()
	turn, ok, err := ReadTurn(j.Reader, j.Transcript)
	if errors.Is(err, fs.ErrNotExist) { // Claude makes it at the first prompt
		return nil, ErrNoTurn
	}
	if err != nil {
		return nil, fmt.Errorf("reading the transcript: %w", err)
	}
	if !ok {
		return nil, ErrNoTurn
	}

	prompt, instructions, schema, head := "Update the dossier from the turn below.", DossierInstructions, DossierSchema, "Current dossier:\n"
	if j.Kind == KindAsk {
		prompt, instructions, schema, head = "Update the answer card from the turn below.", AskInstructions, AskSchema, "Current card:\n"
	}
	// Anything unreadable is no record yet, as the floatterm's read_notes.
	current, _ := os.ReadFile(claudeMD(j.NotePath))
	record := trim(string(current))
	if record == "" {
		record = "(empty)"
	}
	input := Redact(head + record + "\n\nLatest turn:\n" + turn)

	data, err := oneshot.Run(oneshot.Ask{Permit: j.Permit, Claude: j.Claude, From: oneshot.NotesSetting, Model: j.Model, Prompt: prompt, System: instructions,
		Schema: schema, Input: input, Cwd: j.Cwd, Timeout: Timeout})
	var failed *oneshot.Failed
	if errors.As(err, &failed) && failed.Reason != "" {
		return nil, fmt.Errorf("claude failed: %s", cut(failed.Reason, 200)) // redacted
	}
	if err != nil {
		return nil, err
	}
	v, err := parse(j.Kind, data)
	if err != nil {
		return nil, err
	}
	// Set here, not by claude: whatever its reply says for these is replaced.
	session := strings.TrimSuffix(filepath.Base(j.Transcript), ".jsonl")
	switch r := v.(type) {
	case *Dossier:
		r.Session, r.At = session, began.Unix()
	case *AskCard:
		r.Session, r.At = session, began.Unix()
	}
	return v, nil
}

// parse is the record in claude's answer.
func parse(kind Kind, data []byte) (any, error) {
	var v interface {
		Normalise()
		Text() string
	}
	if kind == KindAsk {
		v = &AskCard{}
	} else {
		v = &Dossier{}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return nil, fmt.Errorf("claude's reply isn't a record: %w", err)
	}
	v.Normalise()
	// Written, an empty reply would wipe the record: the floatterm skipped it too.
	if v.Text() == "" {
		return nil, errors.New("claude's reply is an empty record")
	}
	return v, nil
}

// claudeJSON and claudeMD are the record's files beside the note at notePath
// (notesfile's ClaudeJSON and ClaudeMD; notesfile imports this package).
func claudeJSON(notePath string) string { return strings.TrimSuffix(notePath, ".md") + ".claude.json" }
func claudeMD(notePath string) string   { return strings.TrimSuffix(notePath, ".md") + ".claude.md" }

// Write puts v, a *Dossier or *AskCard from Run, beside the note at notePath:
// the data in .claude.json and its text in .claude.md, which Claude in the tab
// can read. Each goes through a temporary file and a rename, so nothing ever
// reads half a record.
func Write(notePath string, v any) error {
	var text string
	switch r := v.(type) {
	case *Dossier:
		text = r.Text()
	case *AskCard:
		text = r.Text()
	default:
		return fmt.Errorf("can't write a %T as a record", v)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := writeAtomically(claudeJSON(notePath), append(data, '\n')); err != nil {
		return err
	}
	return writeAtomically(claudeMD(notePath), []byte(text+"\n"))
}

// writeAtomically writes data to path through .<name>.<pid>.tmp beside it. A
// failed write leaves the old file and no temporary one.
func writeAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", filepath.Base(path), os.Getpid()))
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
		return err
	}
	return nil
}
