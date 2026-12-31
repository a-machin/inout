package pane

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"
)

// The dashboard's data: every decision in the store, gathered into pieces of
// work (one repo and group each), with the counts drawn beside each.

// DashDecision is a decision as the dashboard reads it from the store. Repo
// is the repo the store folder belongs to, which the file itself doesn't say.
type DashDecision struct {
	Decision
	Repo            string `json:"-"`
	Off             string `json:"-"` // why its session's waiting decisions don't count
	Going           string `json:"-"` // what the user just did with it, until the files say so
	WithdrawnBy     string `json:"withdrawnBy,omitempty"`
	WithdrawnReason string `json:"withdrawnReason,omitempty"`
	// Supersedes is the decision this one replaced; SupersededBy the one
	// that replaced this.
	Supersedes   string `json:"supersedes,omitempty"`
	SupersededBy string `json:"supersededBy,omitempty"`
}

// StoreFolder is the name of the store folder the decision lives in, such as
// "inout-1a2b3c4d". Two clones of one repo share a Repo but not this.
func (d DashDecision) StoreFolder() string { return filepath.Base(d.Folder) }

// Key is unique across store folders, where an id alone is not.
func (d DashDecision) Key() string { return d.StoreFolder() + "/" + d.ID }

// ClaudesCall is true when Claude took it as its own call, including one the user
// has since overruled.
func (d Decision) ClaudesCall() bool {
	return d.DecidedBy == "claude" || d.Section == "claudes-call" || d.Overruled
}

// Yours is true when the user answered it: either it was never Claude's call, or the user
// overruled the call.
func (d DashDecision) Yours() bool {
	return d.Answer != nil && (!d.ClaudesCall() || d.Overruled)
}

// Waits is whether it is waiting for the user, and counts.
func (d DashDecision) Waits() bool { return waitsForUser(d.Decision) && d.Off == "" && d.Going == "" }

func dashTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Work is one piece of work: the decisions of one group in one store folder.
// Repo is for display; Folder is what tells two clones of one repo apart.
type Work struct {
	Repo, Folder, Group string
	Decisions           []DashDecision // oldest first by CreatedAt, then Number
	Newest              time.Time
}

func (w Work) Key() string { return w.Folder + "/" + w.Group }

// Off is why w's waiting decisions don't count, "" when one does or none waits.
func (w Work) Off() string {
	off := ""
	for _, d := range w.Decisions {
		if !waitsForUser(d.Decision) {
			continue
		}
		if off = d.Off; off == "" {
			return ""
		}
	}
	return off
}

// Waiting is how many of w's decisions wait for the user.
func (w Work) Waiting() int {
	n := 0
	for _, d := range w.Decisions {
		if d.Waits() {
			n++
		}
	}
	return n
}

// ByRepo is ws a repo at a time. Repos with something waiting come first, and
// so does such work in each; otherwise they keep the order they came in.
func ByRepo(ws []Work) [][]Work {
	var repos []string
	by := map[string][]Work{}
	waits := map[string]bool{}
	for _, w := range ws {
		if by[w.Repo] == nil {
			repos = append(repos, w.Repo)
		}
		by[w.Repo] = append(by[w.Repo], w)
		waits[w.Repo] = waits[w.Repo] || w.Waiting() > 0
	}
	sort.SliceStable(repos, func(i, j int) bool { return waits[repos[i]] && !waits[repos[j]] })
	out := make([][]Work, 0, len(repos))
	for _, r := range repos {
		in := by[r]
		sort.SliceStable(in, func(i, j int) bool { return in[i].Waiting() > 0 && in[j].Waiting() == 0 })
		out = append(out, in)
	}
	return out
}

// Works gathers decisions into pieces of work, newest first, ties by repo
// then group.
func Works(ds []DashDecision) []Work {
	byKey := map[string]*Work{}
	var order []string
	for _, d := range ds {
		k := d.StoreFolder() + "/" + d.Group
		w := byKey[k]
		if w == nil {
			w = &Work{Repo: d.Repo, Folder: d.StoreFolder(), Group: d.Group}
			byKey[k] = w
			order = append(order, k)
		}
		w.Decisions = append(w.Decisions, d)
	}
	out := make([]Work, 0, len(order))
	for _, k := range order {
		w := byKey[k]
		sort.SliceStable(w.Decisions, func(i, j int) bool {
			a, b := w.Decisions[i], w.Decisions[j]
			ta, tb := dashTime(a.CreatedAt), dashTime(b.CreatedAt)
			if !ta.Equal(tb) {
				return ta.Before(tb)
			}
			return a.Number < b.Number
		})
		for _, d := range w.Decisions {
			if t := dashTime(d.CreatedAt); t.After(w.Newest) {
				w.Newest = t
			}
		}
		out = append(out, *w)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.Newest.Equal(b.Newest) {
			return a.Newest.After(b.Newest)
		}
		if a.Repo != b.Repo {
			return a.Repo < b.Repo
		}
		if a.Folder != b.Folder {
			return a.Folder < b.Folder
		}
		return a.Group < b.Group
	})
	return out
}

// Week is the works whose newest decision falls in the week starting Monday.
type Week struct {
	Monday time.Time
	Works  []Work
}

func mondayOf(t time.Time) time.Time {
	t = t.Local()
	back := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-back, 0, 0, 0, 0, time.Local)
}

// ByWeek splits works (newest first) into this week's and one Week per
// earlier Monday, newest first.
func ByWeek(ws []Work, now time.Time) (thisWeek []Work, earlier []Week) {
	start := mondayOf(now)
	for _, w := range ws {
		if !w.Newest.Before(start) {
			thisWeek = append(thisWeek, w)
			continue
		}
		m := mondayOf(w.Newest)
		if n := len(earlier); n > 0 && earlier[n-1].Monday.Equal(m) {
			earlier[n-1].Works = append(earlier[n-1].Works, w)
			continue
		}
		earlier = append(earlier, Week{Monday: m, Works: []Work{w}})
	}
	return thisWeek, earlier
}

// Counts are the numbers drawn beside a piece of work.
type Counts struct {
	Decisions, Yours, Calls, Overruled int
	Wait                               time.Duration
	HasWait                            bool
}

// CountsOf counts a work's decisions. Wait is the median time the user took to
// answer the ones that were the user's; for an even count, the lower middle.
func CountsOf(w Work) Counts {
	c := Counts{Decisions: len(w.Decisions)}
	var waits []time.Duration
	for _, d := range w.Decisions {
		if d.ClaudesCall() {
			c.Calls++
		}
		if d.Overruled {
			c.Overruled++
		}
		if !d.Yours() {
			continue
		}
		c.Yours++
		at, made := dashTime(d.Answer.AnsweredAt), dashTime(d.CreatedAt)
		if at.IsZero() || made.IsZero() {
			continue
		}
		if at.Before(made) {
			continue // answered before it was asked: a bad timestamp
		}
		waits = append(waits, at.Sub(made))
	}
	if len(waits) > 0 {
		sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
		c.Wait, c.HasWait = waits[(len(waits)-1)/2], true
	}
	return c
}

// ShortDuration is "45s" under a minute, "7m" under an hour, "2h" under a
// day, otherwise "3d".
func ShortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}
