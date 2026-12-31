package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// place is a store folder: where it is and the name people know the
// repository by.
type place struct {
	dir, name string
	isHere    bool
}

// nameOf is a repository's name from its store folder.
func nameOf(folder string) string { return store.RepoName(folder) }

// places is the store folders repo names: this repository's for "this" or
// nothing, every one for "all", or those whose folder or name is repo. The
// text is what to say instead when none is.
func (c *call) places(repo any) ([]place, string) {
	here := c.st.Dir()
	hereFolder := filepath.Base(here)
	root := filepath.Dir(here)
	if repo == nil || repo == "this" || repo == "" {
		return []place{{dir: here, name: nameOf(hereFolder), isHere: true}}, ""
	}
	folders := []string{hereFolder}
	if entries, err := os.ReadDir(root); err == nil {
		folders = nil
		for _, e := range entries {
			// Folders test runs leave behind are skipped, as the mod skips them,
			// but not this repository's when it's named like one.
			if e.IsDir() && (e.Name() == hereFolder || !strings.HasPrefix(e.Name(), "tmp-") && !strings.HasPrefix(e.Name(), "replay-")) {
				folders = append(folders, e.Name())
			}
		}
	}
	var all []place
	for _, f := range folders {
		all = append(all, place{dir: filepath.Join(root, f), name: nameOf(f), isHere: f == hereFolder})
	}
	if repo == "all" {
		return all, ""
	}
	wanted := jsString(repo, true)
	var found []place
	for _, p := range all {
		if filepath.Base(p.dir) == wanted || p.name == wanted {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		var names []string
		for _, p := range all {
			if !contains(names, p.name) {
				names = append(names, p.name)
			}
		}
		sort.Strings(names)
		return nil, fmt.Sprintf("No repository called %s. Known: %s.", wanted, strings.Join(names, ", "))
	}
	return found, ""
}

// SessionTitle is a session's title, from its session record in the
// same folder, or "" without one.
func SessionTitle(dir, session string) string {
	r, err := store.ReadSession(dir, session)
	if r == nil || err != nil {
		return ""
	}
	return strings.TrimSpace(r.Title)
}

var decisionID = onuse.Pattern(`^d\d+$`)

// get reads one decision in full, from any session: the answer as the
// answers prompt words it, then the decision as JSON.
func (c *call) get() (string, bool) {
	id, ok := c.in["id"].(string)
	id = strings.TrimSpace(id)
	if !ok || !decisionID().MatchString(id) {
		return `Give id as a decision id, such as "d12".`, false
	}
	where, instead := c.places(c.in["repo"])
	if instead != "" {
		return instead, false
	}
	// The session's own comes first, wherever it is: another session can have the
	// same number in the repository this one is in.
	var d *store.Decision
	var at place
	everywhere, _ := c.everywhere()
	if hits := c.own(id, everywhere); len(hits) > 1 {
		return whichRepo(id, hits), false
	} else if len(hits) == 1 {
		d, at, where = hits[0].d, hits[0].at, nil
	}
	for _, p := range where {
		// A folder that can't be read is passed over, as the mod passes it.
		all, _, _ := store.Open(p.dir).All()
		for _, x := range all {
			if x.ID == id {
				d, at = x, p
				break
			}
		}
		if d != nil {
			break
		}
	}
	if d == nil {
		var names []string
		for _, p := range where {
			if !contains(names, p.name) {
				names = append(names, p.name)
			}
		}
		return fmt.Sprintf("No decision %s in %s.", id, strings.Join(names, ", ")), false
	}
	head := d.ID + ", this session:"
	if d.Session == "" || d.Session != c.req.Session {
		title := ""
		if d.Session != "" {
			title = SessionTitle(at.dir, d.Session)
		}
		if title != "" {
			head = d.ID + `, another session ("` + title + `"), read-only:`
		} else {
			head = d.ID + ", another session, read-only:"
		}
	}
	if !at.isHere {
		head = at.name + " " + head
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	shown, left := d, ""
	if history, _ := c.in["history"].(bool); !history && len(d.Revisions) > 0 {
		shown, left = withoutEarlier(d)
	}
	if shown.TakenBack != nil {
		own := *shown
		own.TakenBack = nil
		shown = &own
	}
	if err := enc.Encode(withoutText(shown)); err != nil {
		return c.failed(err)
	}
	text := head + "\n"
	if d.Answer != nil {
		text += strings.Join(block(d), "\n") + "\n\n"
	}
	text += strings.TrimRight(buf.String(), "\n") + left
	if c.env.Read != nil {
		c.env.Read(at.dir, d.ID, c.req.Session)
	}
	return text, false
}

// withoutEarlier is d with what each revision changed but not the decision as
// it was before it, and a line saying so. The earlier versions are most of a
// revised decision (28 KB of 38 in the largest) and are rarely what Claude
// came for. d itself is left alone.
func withoutEarlier(d *store.Decision) (*store.Decision, string) {
	short := *d
	short.Revisions = make([]store.Revision, len(d.Revisions))
	for i, r := range d.Revisions {
		r.Before = nil
		short.Revisions[i] = r
	}
	return &short, "\n\nThis is the decision as it is now. Each \"before\" in revisions is left out; pass history true to see them."
}

// settledText is the answer the mod stores when a decision was settled in
// its discussion.
const settledText = "settled in the discussion, see below"

// block is a decision's answer as the answers prompt carries it.
func block(d *store.Decision) []string {
	chosen := "nothing"
	var option *store.Option
	if d.Answer != nil && d.Answer.Option != nil {
		for i := range d.Options {
			if d.Options[i].ID == *d.Answer.Option {
				option = &d.Options[i]
			}
		}
	}
	switch {
	case option != nil:
		chosen = fmt.Sprintf("%d. %s", option.ID, option.Label)
	case d.Answer == nil || d.Answer.Text == "":
	case d.Answer.Text == settledText || noOptions(d.Kind):
		// A question has no Something else row, so its answer is the text alone.
		chosen = d.Answer.Text
	default:
		chosen = "Something else: " + d.Answer.Text
	}
	condition := "none"
	if d.Answer != nil && d.Answer.Condition != "" {
		condition = d.Answer.Condition
	}
	out := []string{fmt.Sprintf("Decision %s · %s (%s)", d.ID, d.Title, groupOf(d))}
	for _, f := range []struct{ label, text string }{
		{"Checked", d.Checked}, {"If nothing is done", d.IfNothing}, {"For", d.ForWhom}, {"Follows up", d.FollowsUp},
	} {
		if f.text != "" {
			out = append(out, f.label+": "+f.text)
		}
	}
	if own := answerLines(d); own != nil {
		out = append(out, own...)
	} else {
		out = append(out, "Chosen: "+chosen)
	}
	if d.Answer != nil && d.Answer.OverruleReason != "" {
		out = append(out, "Went against your pick: "+d.Answer.OverruleReason)
	}
	out = append(out, "Condition: "+condition)
	return append(out, discussionLines(d.Thread)...)
}

// discussionLines is the discussion as the answers prompt carries it. The
// main session already saw what is marked seenByMain, so those entries are
// counted in one line; whatever it never saw is written out in full, in order.
func discussionLines(thread []store.ThreadEntry) []string {
	if len(thread) == 0 {
		return []string{"Discussion: none"}
	}
	seen := 0
	var unseen []string
	for _, e := range thread {
		if e.SeenByMain {
			seen++
		} else {
			unseen = append(unseen, "  "+e.Who+": "+e.Text)
		}
	}
	if seen == 0 {
		return append([]string{"Discussion:"}, unseen...)
	}
	messages := "messages"
	if seen == 1 {
		messages = "message"
	}
	note := fmt.Sprintf("Discussion: you discussed this with the person earlier (%d %s), not repeated here.", seen, messages)
	if len(unseen) == 0 {
		return []string{note}
	}
	return append([]string{note, "Not seen by you:"}, unseen...)
}
