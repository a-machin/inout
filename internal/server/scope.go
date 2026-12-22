package server

import (
	"errors"
	"fmt"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// Why mayTouch refuses. The op puts "tab <n> " in front.
var (
	errOtherRepo   = errors.New("is in another repo")
	errRepoUnknown = errors.New("isn't known to be in this repo yet")
	// errOtherProjectAndRepo is for a tab where either side is in a project:
	// it shares neither the project nor the repo.
	errOtherProjectAndRepo = errors.New("is in another project and repo")
	errNotOpenedHere       = errors.New("wasn't opened by this session")
)

// mayTouch says whether the tab caller (the tab or float whose Claude is
// asking) may do op to target, and why not when it may not. This is the
// only place the rule lives (decided by A, 3 December, d536):
//
//   - read-tab: see canRead. mainOf is the id of a project's main agent
//     tab, "" when it has none; the other ops don't use it (nil is fine).
//   - send-tab, close-tab: only a tab this session opened, which is the
//     caller tab and its current Claude session both. A tab opened before
//     a /clear was opened by another session.
//   - update-tab: that, or the caller itself. A float is its own caller:
//     its Claude never changes the tab it floats over, whose own Claude
//     names that tab.
func mayTouch(op string, caller, target store.TabRecord, mainOf func(project string) string) error {
	switch op {
	case "read-tab":
		return canRead(caller, target, mainOf)
	case "update-tab":
		if target.ID == caller.ID {
			return nil
		}
		fallthrough
	case "send-tab", "close-tab":
		if !openedBy(caller, target) {
			return errNotOpenedHere
		}
		return nil
	}
	return fmt.Errorf("no rule for %s", op)
}

// openedBy reports whether target was opened by caller's current Claude
// session. Empty sessions match nothing.
func openedBy(caller, target store.TabRecord) bool {
	if caller.Claude == nil || caller.Claude.ID == "" {
		return false
	}
	o := target.OpenedBy
	return o != nil && o.Session != "" && *o == store.Opener{Tab: caller.ID, Session: caller.Claude.ID}
}

// canRead says whether caller may read target. Any of these is enough:
// the same git repo; the same project (an empty project is never the same
// as another); caller is the harness, which reads anything; caller is the
// main agent of its project, which reads anything in that project. A repo
// not yet known (git hasn't answered, just after a restart) is no one's.
func canRead(caller, target store.TabRecord, mainOf func(project string) string) error {
	switch {
	case caller.Role == roles.Harness:
		return nil
	case caller.ProjectID != "" && caller.ProjectID == target.ProjectID:
		return nil
	case caller.ProjectID != "" && mainOf != nil && mainOf(caller.ProjectID) == caller.ID && target.ProjectID == caller.ProjectID:
		return nil
	case caller.Repo != "" && caller.Repo == target.Repo:
		return nil
	case caller.ProjectID != "" || target.ProjectID != "":
		return errOtherProjectAndRepo
	case caller.Repo == "" || target.Repo == "":
		return errRepoUnknown
	}
	return errOtherRepo
}

// Why mayWake refuses.
var (
	errNoPost       = errors.New("has no post to deliver")
	errOtherProject = errors.New("is in another project")
	errNotClaude    = errors.New("isn't a Claude session")
	errOwnPost      = errors.New("wrote the post")
	errWaitsOnA     = errors.New("is waiting on A")
	errNotStopped   = errors.New("hasn't stopped")
	errStarting     = errors.New("was just woken and hasn't started yet")
	errShown        = errors.New("is showing in a window")
	errDraft        = errors.New("has something A typed and didn't send")
	errWokenAlready = errors.New("was already woken for this post")
)

// wakeFacts is what mayWake needs to know about a tab beyond its record.
type wakeFacts struct {
	Shown    bool // a window shows the tab, or a float over it
	Draft    bool // A has typed into it since its last Enter or prompt
	Starting bool // it was woken or sent a card and its Claude hasn't started on it
	Woken    bool // it was already woken for (or given) this post
	// Cleared is A having just cleared its Claude, with nothing heard from it
	// since that says it is doing anything. Only a board card asks (see finished); a wake doesn't.
	Cleared clearedAt
	// Quiet is the process of its Claude while this server has seen that
	// finish with nothing running in the background, and nothing since that
	// could have started any; 0 otherwise. A /clear leaves it, and counts only
	// while it holds: what runs in the background goes on after one.
	Quiet int
	// Sleeping is its Claude being ended so the tab sleeps, Rousing the tab
	// being given its Claude back, and Settling that one, up again, being
	// given a moment before anything is typed (see sleep.go).
	Sleeping, Rousing, Settling bool
}

// clearedAt is which Claude A cleared with /clear, by its process, when, and
// when a card that waited may be typed into it.
type clearedAt struct {
	pid         int
	at, settled time.Time
}

// settling reports whether it is too soon after the clear to type anything.
func (c clearedAt) settling() bool { return time.Now().Before(c.settled) }

// mayWake says whether the server may type a prompt into target to deliver
// post, a post in project, and why not when it may not. Whether the post
// names target is the caller's to work out (work.Names); the rest of the
// rule lives here (d39): only a Claude tab in the post's project, only when
// its Claude is done and not already on its way to starting from an
// earlier wake, never while a window shows it or while it holds something
// A typed and didn't send (so A's words are never typed into or sent),
// never its own post, and at most once per post. A session the rule turns
// away gets the post through the hook instead.
func mayWake(target store.TabRecord, post work.Post, project string, f wakeFacts) error {
	switch {
	case post.ID == "":
		return errNoPost
	case project == "" || target.ProjectID != project:
		return errOtherProject
	case target.Kind != "claude" || target.Claude == nil:
		return errNotClaude
	case post.From.Tab != "" && post.From.Tab == target.ID:
		return errOwnPost
	case target.Claude.State == claude.NeedsYou:
		return errWaitsOnA
	case target.Claude.State != claude.Done:
		return errNotStopped
	case f.Starting:
		return errStarting
	case f.Shown:
		return errShown
	case f.Draft:
		return errDraft
	case f.Woken:
		return errWokenAlready
	}
	return nil
}
