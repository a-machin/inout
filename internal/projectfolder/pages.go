package projectfolder

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/work"
)

// The pages people read. Each is made from the data, and says so.

func made(from string) string {
	return "_InOut made this page from " + from + "._\n\n"
}

func day(at int64) string {
	if at <= 1 {
		return "not known"
	}
	return time.Unix(at, 0).Format("2 Jan 2006 15:04")
}

func dayOf(at string) string {
	t := when(at)
	if t.IsZero() {
		return "not known"
	}
	return t.Local().Format("2 Jan 2006 15:04")
}

// line is s on one line.
func line(s string) string { return strings.Join(strings.Fields(s), " ") }

// author is who wrote a post or a card. The user is kept under the key A.
func author(key, title, home string) string {
	if key == "A" && title == "" {
		return "you"
	}
	name := cmp.Or(line(key+" "+title), "someone")
	if home != "" {
		name += " (from " + line(home) + ")"
	}
	return name
}

func (f Folder) briefPage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s", line(f.About.Name), made("data/project.json"))
	about := ""
	for _, name := range slices.Sorted(maps.Keys(f.About.Settings)) {
		if name == "about" {
			about = setting(f.About.Settings[name])
		}
	}
	b.WriteString(cmp.Or(about, "Nobody wrote down what it's about.") + "\n\n")
	if f.About.Ticket != "" {
		fmt.Fprintf(&b, "- Ticket: %s\n", line(f.About.Ticket))
	}
	fmt.Fprintf(&b, "- Made: %s\n", day(f.About.Created))
	if f.About.Archived {
		b.WriteString("- It was archived\n")
	}
	if r := f.About.Repo; r != nil {
		fmt.Fprintf(&b, "- Repo: %s, %s\n", line(r.Name), cmp.Or(line(r.Remote), "which has no address another computer could use"))
	}
	fmt.Fprintf(&b, "- Written out: %s\n", f.About.From.Saved)
	if len(f.About.Settings) > 0 {
		b.WriteString("\n## Its own settings\n\n")
		for _, name := range slices.Sorted(maps.Keys(f.About.Settings)) {
			if name != "about" {
				fmt.Fprintf(&b, "- %s: %s\n", name, line(setting(f.About.Settings[name])))
			}
		}
	}
	return b.String()
}

// setting is a setting's value in words.
func setting(raw []byte) string {
	var v any
	if loose(raw, &v) != nil {
		return ""
	}
	return plain(v)
}

func (f Folder) forumPage() string {
	var b strings.Builder
	b.WriteString("# Forum\n\n" + made("data/forum.jsonl"))
	for _, p := range f.Posts {
		fmt.Fprintf(&b, "## %s: %s by %s, %s\n\n", p.ID, line(p.Kind), author(p.From.Key, p.From.Title, p.From.Home), day(p.At))
		var facts []string
		switch {
		case p.Corrects != "" && p.Wrong != "":
			facts = append(facts, fmt.Sprintf("Corrects \"%s\" in %s", line(p.Wrong), line(p.Corrects)))
		case p.Corrects != "":
			facts = append(facts, "Takes back "+line(p.Corrects)+", and says this instead")
		case p.ReplyTo != "":
			facts = append(facts, "Replies to "+line(p.ReplyTo))
		}
		if len(p.Affects) > 0 {
			facts = append(facts, "For "+line(strings.Join(p.Affects, ", ")))
		}
		if p.NeedsUser {
			facts = append(facts, "Needed you")
		}
		if len(facts) > 0 {
			b.WriteString(strings.Join(facts, ". ") + ".\n\n")
		}
		if p.Summary != "" {
			b.WriteString("**" + line(p.Summary) + "**\n\n")
		}
		b.WriteString(strings.TrimSpace(p.Text) + "\n\n")
	}
	return b.String()
}

var columns = []struct{ id, name string }{{"todo", "To do"}, {"doing", "Doing"}, {"done", "Done"}}

func inColumn(cards []board.Card, column string) (out []board.Card) {
	for _, c := range cards {
		if c.Column == column {
			out = append(out, c)
		}
	}
	return out
}

func (f Folder) boardPage() string {
	var b strings.Builder
	b.WriteString("# Board\n\n" + made("data/board.json"))
	for _, col := range columns {
		cards := inColumn(f.Cards, col.id)
		fmt.Fprintf(&b, "## %s (%d)\n\n", col.name, len(cards))
		for _, c := range cards {
			fmt.Fprintf(&b, "### %s %s\n\n", c.ID, line(c.Title))
			fmt.Fprintf(&b, "Added by %s, %s.", author(c.By.Key, c.By.Title, ""), day(c.Added))
			if c.On != "" {
				b.WriteString(" On it: " + author(c.On, "", "") + ".")
			}
			b.WriteString("\n\n")
			if c.Notes != "" {
				b.WriteString(strings.TrimSpace(c.Notes) + "\n\n")
			}
		}
	}
	return b.String()
}

func (f Folder) decisionsPage() string {
	var b strings.Builder
	b.WriteString("# Decisions\n\n" + made("data/decisions.json"))
	names := map[string]string{}
	for _, s := range f.Sessions {
		names[s.ID] = s.Name()
	}
	for _, d := range f.Decisions {
		fmt.Fprintf(&b, "## %s\n\n", line(d.Title))
		asked := "Asked " + dayOf(d.Asked)
		if n := names[d.Session]; n != "" {
			asked += " by " + line(n)
		}
		b.WriteString(asked + " (" + line(d.ID) + ").\n\n")
		for _, text := range []string{d.Problem, d.Scenario} {
			if text != "" {
				b.WriteString(strings.TrimSpace(text) + "\n\n")
			}
		}
		b.WriteString(d.outcome() + "\n\n")
		if len(d.Options) > 0 {
			b.WriteString("The choices:\n\n")
			for i, o := range d.Options {
				fmt.Fprintf(&b, "%d. **%s**", i+1, line(o.Label))
				if o.Changes != "" {
					b.WriteString(": " + line(o.Changes))
				}
				b.WriteString("\n")
				for _, p := range o.Pros {
					b.WriteString("   - For: " + line(p) + "\n")
				}
				for _, p := range o.Cons {
					b.WriteString("   - Against: " + line(p) + "\n")
				}
			}
			b.WriteString("\n")
		}
		for _, o := range d.Outcomes {
			b.WriteString("Since then: " + line(o) + "\n\n")
		}
	}
	return b.String()
}

// outcome is what was chosen, by whom and why.
func (d Decision) outcome() string {
	var out []string
	add := func(label, text string) {
		if text != "" {
			out = append(out, label+line(text))
		}
	}
	switch {
	case d.By == "user":
		add("**You chose:** ", cmp.Or(d.Chose, d.Said))
		if d.Chose != "" {
			add("You said: ", d.Said)
		}
		add("As long as: ", d.Condition)
		add("Your reason: ", d.Reason)
	case d.By == "claude":
		add("**Claude's call:** ", cmp.Or(d.Chose, "it says only what was decided, above"))
	case d.State == "withdrawn":
		out = append(out, "**Withdrawn:** it was never answered.")
	case d.State == "superseded":
		out = append(out, "**Replaced** by a later one.")
	default:
		out = append(out, "**Not decided yet.**")
	}
	if d.Recommended != "" {
		add("Claude's pick: ", d.Recommended)
		add("Why: ", d.Why)
	}
	return strings.Join(out, "\n\n")
}

func (s Session) page() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s", line(s.Name()), made("data/sessions.json"))
	none := "Nobody wrote down what it was for."
	switch {
	case s.Moved:
		none = "Its conversation was carried on in another session since, and what it was for is with that one."
	case s.Unread:
		none = "What it was for couldn't be read."
	}
	b.WriteString(cmp.Or(strings.TrimSpace(s.Summary), none) + "\n\n")
	b.WriteString("- Started: " + day(s.Started) + "\n")
	if s.Closed == 0 {
		b.WriteString("- It was open when this was written\n")
	} else {
		b.WriteString("- Closed: " + day(s.Closed) + "\n")
	}
	for _, l := range [][2]string{{"Branch", s.Branch}, {"Role", s.Role}, {"Agent", s.Agent}} {
		if l[1] != "" {
			fmt.Fprintf(&b, "- %s: %s\n", l[0], line(l[1]))
		}
	}
	if s.Now != "" {
		b.WriteString("\n## Where it got to\n\n" + strings.TrimSpace(s.Now) + "\n")
	}
	if len(s.Plan) > 0 {
		b.WriteString("\n## Its plan\n\n")
		planLines(&b, "", s.Plan)
	}
	list := func(name string, all []string) {
		if len(all) > 0 {
			b.WriteString("\n## " + name + "\n\n")
			for _, text := range all {
				b.WriteString("- " + line(text) + "\n")
			}
		}
	}
	list("Notes", s.Notes)
	list("Its closing answers", s.Closing)
	var links []string
	for _, l := range s.Links {
		text := l.URL
		if l.Label != "" {
			text = l.Label + ": " + text
		}
		if l.State != "" {
			text += " (" + l.State + ")"
		}
		links = append(links, text)
	}
	list("Links", links)
	return b.String()
}

func planLines(b *strings.Builder, in string, all []Step) {
	for _, s := range all {
		mark := map[string]string{"done": "[x]", "active": "[ ] (doing)"}[s.Status]
		b.WriteString(in + "- " + cmp.Or(mark, "[ ]") + " " + line(s.Text))
		if s.Note != "" {
			b.WriteString(". " + line(s.Note))
		}
		b.WriteString("\n")
		planLines(b, in+"  ", s.Steps)
	}
}

// pageNames is a file name for each session: its key and title, with a number
// when two come out the same.
func pageNames(all []Session) []string {
	used := map[string]bool{}
	var out []string
	for _, s := range all {
		base := work.Slug(s.Key + " " + s.Title)
		base = strings.Trim(base[:min(len(base), 60)], "-")
		base = cmp.Or(base, "session")
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		out = append(out, name+".md")
	}
	return out
}

// readme is the folder's own README.
func (g Gathered) readme() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s, from InOut\n\n", line(g.About.Name))
	b.WriteString("This folder is one InOut project, written out on " + g.About.From.Saved + ". Everything in it can be read without InOut.\n\n")
	for _, r := range g.contents() {
		b.WriteString("- `" + r[0] + "`: " + r[1] + "\n")
	}
	b.WriteString("\nInOut can't make a project from it.\n\n")
	b.WriteString("## What isn't here\n\n")
	for _, text := range g.missing() {
		b.WriteString("- " + text + "\n")
	}
	if len(g.About.LeftOut) > 0 {
		b.WriteString("\n### Left out of this one\n\n")
		if n := g.About.secrets(); n > 0 {
			b.WriteString("What looked like a password was taken out in " + count(n, "place") + ".\n\n")
		}
		for _, l := range g.About.LeftOut {
			b.WriteString("- " + line(l.String()) + "\n")
		}
	}
	b.WriteString("\n" + MayMiss + "\n")
	return b.String()
}

func (l Left) String() string {
	if l.Why == "" {
		return l.Where
	}
	return l.Where + ": " + l.Why
}

// MayMiss is said wherever a folder has been written.
const MayMiss = "InOut takes out what looks like a password, key or token. It can miss one, so read the folder through before you give it to anyone. It can also take an ordinary word for one."

// contents is each thing in the folder and what's in it.
func (g Gathered) contents() [][2]string {
	out := [][2]string{{"brief.md", "what it's for, its repo and its own settings"}}
	if g.Notes != "" {
		out = append(out, [2]string{"notes.md", "the project's notes"})
	}
	if g.Mine != "" {
		out = append(out, [2]string{"my-notes.md", "the notes that aren't shared with the project's sessions"})
	}
	out = append(out, [2]string{"forum.md", count(len(g.Posts), "post") + ", oldest first"},
		[2]string{"board.md", fmt.Sprintf("%d to do, %d doing, %d done", len(inColumn(g.Cards, "todo")), len(inColumn(g.Cards, "doing")), len(inColumn(g.Cards, "done")))},
		[2]string{"decisions.md", count(len(g.Decisions), "decision") + ", with what was chosen and why"})
	if len(g.Sessions) > 0 {
		out = append(out, [2]string{"sessions/", count(len(g.Sessions), "session") + ", a file each: what it was for, where it got to, its branch"})
	}
	if len(g.Files) > 0 {
		out = append(out, [2]string{"files/", count(len(g.Files), "markdown file") + " of the project's own"})
	}
	return append(out, [2]string{"data/", "the same again as JSON, for programs"})
}

// missing is what a folder never has, or this one hasn't, in words.
func (g Gathered) missing() []string {
	out := []string{
		"The conversations themselves, which belong to Claude Code.",
		"Where things were on this computer: the repo's folder, worktrees and each session's folder. A path somebody wrote is still there, whether in a post, a note, a decision, a session's page or a file.",
		"Cards that were deleted.",
	}
	if len(g.Files) > 0 {
		out = append(out, "A file that's a link to somewhere else. A hard link looks like any other file, so what's in one is in files/.")
	}
	out = append(out, "The tour a finished session can give of its change, as it's of files on this computer.")
	out = append(out, "What InOut keeps for itself about the project: the servers its sessions started, and who has been told of which post.")
	out = append(out, "Sessions InOut has forgotten. It keeps the record of a closed one for at least 90 days.")
	if g.NoMine {
		out = append(out, "Your own notes about the project: you have none.")
	}
	if g.HasMine {
		out = append(out, "Your own notes about the project. inout project export with --my-notes takes them too.")
	}
	if g.Unplaced > 0 {
		out = append(out, count(g.Unplaced, "decision")+" made in this repo by sessions InOut has forgotten, so it can't tell if they were this project's.")
	}
	return out
}
