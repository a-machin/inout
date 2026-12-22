package asks

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Tab is an open tab as an Ask's system prompt lists it: its number in the
// bar, whether it's an Ask, and for a Claude tab its record's title and
// summary and its transcript.
type Tab struct {
	ID         string
	Number     int
	Ask        bool
	Name       string
	Cwd        string
	Title      string
	Summary    string
	Transcript string
}

// Prompt is the system prompt an Ask's Claude starts with (added to Claude
// Code's own), for question asked from tab from (or nil) with tabs open:
// the floatterm's, with InOut's goto_tab in place of its own commands.
// projectsDir is where Claude Code keeps every session's transcript, and
// decisionsDir where the decisions are kept, or "" without them.
func Prompt(question string, from *Tab, tabs []Tab, projectsDir, decisionsDir string) string {
	labels := labelsOf(tabs)
	out := []string{
		"You're running in a tab of InOut, A's terminal app. A opened you to help them find their way around their Claude sessions and their work: which session did what, where something is, whether something got done. Their question is your first prompt.",
	}
	if from != nil {
		label, ok := labels[from.ID]
		if !ok {
			label = "?"
		}
		if label != "" {
			label += " "
		}
		out = append(out, fmt.Sprintf("A asked from tab %s(%s), in %s, which is the folder you're running in.", label, from.Name, tilde(from.Cwd)))
	}
	lines := []string{"The tabs open now, one per line: its number (Asks like you are A1, A2...), id, name, folder, and for a Claude tab the title and summary its notes give and its transcript."}
	for _, t := range tabs {
		var parts []string
		if l := labels[t.ID]; l != "" {
			parts = append(parts, l)
		}
		parts = append(parts, "id: "+t.ID, "name: "+oneLine(t.Name), "folder: "+tilde(t.Cwd))
		if t.Title != "" {
			parts = append(parts, "title: "+t.Title)
		}
		if s := oneLine(t.Summary); s != "" {
			parts = append(parts, "summary: "+s)
		}
		if t.Transcript != "" {
			parts = append(parts, "transcript: "+t.Transcript)
		}
		lines = append(lines, strings.Join(parts, " | "))
	}
	out = append(out, strings.Join(lines, "\n"),
		"Sessions that aren't open any more are the .jsonl transcripts under "+projectsDir+"/, one folder per project folder.")
	if decisionsDir != "" {
		out = append(out, "Decisions A has made or been asked for are under "+decisionsDir+`/<repo>/d<n>.json, one JSON file each, with its title, group, scenario, options, answer (the option chosen, and any text A gave) and the session it came from (`+"`session`"+`, the id of a transcript above). When A asks something vague like "I made a decision about the size budget, what was it?", search them (rg over that folder) before anything else, and say which session it came from. Ignore folders whose name contains "replay": they're from test runs, not A's work.`)
	}
	out = append(out,
		"Read transcripts, and use gh and git to check pull requests and branches, but change nothing: no edits, commits, pushes, comments or merges.",
		"When A asks to go to a tab, use InOut's `goto_tab` tool with the tab's id from the list above. Use the id, not the number: numbers change as tabs come and go.")
	return strings.Join(out, "\n\n")
}

// labelsOf is each tab's label: its number in the bar, "" for one the window
// shows no number for, or for an Ask A1,
// A2 and on, in the order they're in.
func labelsOf(tabs []Tab) map[string]string {
	labels := map[string]string{}
	asks := 0
	for _, t := range tabs {
		if t.Ask {
			asks++
			labels[t.ID] = "A" + strconv.Itoa(asks)
		} else if t.Number > 0 {
			labels[t.ID] = strconv.Itoa(t.Number)
		} else {
			labels[t.ID] = "" // a harness, forum, board or notes: the window shows no number
		}
	}
	return labels
}

// oneLine is s with each run of white space one space, trimmed.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// tilde is path with the home folder written ~, as the floatterm wrote it.
func tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rel, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rel
	}
	return path
}
