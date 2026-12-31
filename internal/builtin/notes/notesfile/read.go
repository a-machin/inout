package notesfile

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Record is Claude's record of a note as read from its .claude.json: a
// tab's record, or an Ask's answer card when Ask is set.
type Record struct {
	Dossier record.Dossier
	Card    record.AskCard
	Ask     bool
}

// ReadRecord is Claude's record of the note at notePath, tidied as the
// small Claude's reply is (Normalise), and whether there is one to show.
// The floatterm wrote some records in older shapes, so it's read
// forgivingly: a field of another type, or an item of a list that isn't
// what the list holds, is left out rather than losing the rest, and fields
// it doesn't know are ignored. A record is an Ask's card when it has a
// question, an answer or follow-ups. A file that isn't there, can't be
// read as an object or has nothing in it gives false.
func ReadRecord(notePath string) (Record, bool) {
	raw := recordFields(ClaudeJSON(notePath))
	if raw == nil {
		return Record{}, false
	}
	_, question := raw["question"]
	_, answer := raw["answer"]
	_, followUps := raw["follow_ups"]
	if question || answer || followUps {
		c := record.AskCard{
			Title: str(raw["title"]), Question: str(raw["question"]), Answer: str(raw["answer"]),
			FollowUps: strs(raw["follow_ups"]), Now: str(raw["now"]), ForYou: str(raw["for_you"]), Mark: str(raw["mark"]),
		}
		c.Normalise()
		return Record{Card: c, Ask: true}, c.Question != "" || c.Answer != "" || c.Now != "" || len(c.FollowUps) > 0
	}
	d := record.Dossier{
		Title: str(raw["title"]), Summary: str(raw["summary"]), Now: str(raw["now"]),
		Hashtags: strs(raw["hashtags"]), Decisions: strs(raw["decisions"]), Details: strs(raw["details"]),
		ForYou: str(raw["for_you"]), Mark: str(raw["mark"]),
	}
	for _, o := range objects(raw["tasks"]) {
		d.Tasks = append(d.Tasks, record.Task{Name: str(o["name"]), State: str(o["state"]), Detail: str(o["detail"])})
	}
	for _, o := range objects(raw["links"]) {
		d.Links = append(d.Links, record.Link{Title: str(o["title"]), URL: str(o["url"]), Note: str(o["note"])})
	}
	d.Normalise()
	some := d.Title != "" || d.Summary != "" || d.Now != "" || len(d.Hashtags) > 0 || len(d.Tasks) > 0 ||
		len(d.Links) > 0 || len(d.Decisions) > 0 || len(d.Details) > 0
	return Record{Dossier: d}, some
}

// str is raw as a string, cleaned, or "" when it's something else.
func str(raw json.RawMessage) string {
	var s string
	json.Unmarshal(raw, &s)
	return Clean(s)
}

// Clean is s with escape sequences and control characters taken out, so
// text from a record (written from a transcript, which can hold anything)
// can be drawn on a terminal: tabs become spaces, and line breaks stay.
func Clean(s string) string {
	s = strings.ReplaceAll(unseen.Said(ansi.Strip(s)), "\t", " ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// strs is raw's strings when it's a list, leaving out items of other types.
func strs(raw json.RawMessage) []string {
	var list []json.RawMessage
	json.Unmarshal(raw, &list)
	var out []string
	for _, item := range list {
		var s string
		if json.Unmarshal(item, &s) == nil {
			out = append(out, Clean(s))
		}
	}
	return out
}

// objects is raw's objects when it's a list, leaving out items of other
// types.
func objects(raw json.RawMessage) []map[string]json.RawMessage {
	var list []json.RawMessage
	json.Unmarshal(raw, &list)
	var out []map[string]json.RawMessage
	for _, item := range list {
		var o map[string]json.RawMessage
		if json.Unmarshal(item, &o) == nil && o != nil {
			out = append(out, o)
		}
	}
	return out
}
