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
	errServersTab          = errors.New("runs a dev server, which only the user types in")
	errItself              = errors.New("is this session's own tab")
	errUsersPage           = errors.New("is a plugin's own page, which only the user types in")
	errNotMain             = errors.New("can only be moved by the harness or a main agent")
)

// mayTouch says whether the tab caller (the tab or float whose Claude is
// asking) may do op to target, and why not when it may not. This is the
// only place the rule lives. A main agent (see mainAgent) may do any of them
// to any tab, in any project and at the top level (the user, 23 December, in
// place of the 3 December rule, d536, which held them to tabs they opened).
// For every other session that rule stands:
//
//   - read-tab: see canRead. mainOf is the id of a project's main agent
//     tab, "" when it has none (nil when there are no projects).
//   - send-tab, close-tab, closing-questions: only a tab this session opened, which is the
//     caller tab and its current Claude session both. A tab opened before
//     a /clear was opened by another session.
//   - update-tab: that, or the caller itself. A float is its own caller:
//     its Claude never changes the tab it floats over, whose own Claude
//     names that tab.
//   - flag-tab: only itself. move-tab: none.
//
// Nobody types into a plugin's own tab, page over a tab or panel, such as
// Improvements, where a key can
// be the user's yes, nor into a dev server's. Nobody types into or closes its own tab, and no main agent but the
// harness (which moveTab keeps where it is) moves its own. What is typed or
// waiting in the target is for typingHeld and closeHeld.
func mayTouch(op string, caller, target store.TabRecord, mainOf func(project string) string) error {
	self := target.ID == caller.ID
	switch op {
	case "read-tab":
		return canRead(caller, target, mainOf)
	case "send-tab", "close-tab", "closing-questions":
		if self {
			return errItself
		}
		if op != "close-tab" && target.PluginsOwn() {
			return errUsersPage
		}
		if op != "close-tab" && target.Server != "" {
			return errServersTab // a key can end it, with nobody asked
		}
	case "update-tab", "flag-tab":
		if self {
			return nil
		}
	case "move-tab":
		switch {
		case !mainAgent(caller, mainOf):
			return errNotMain
		case self && caller.Role != roles.Harness:
			return errItself
		}
		return nil
	default:
		return fmt.Errorf("no rule for %s", op)
	}
	if mainAgent(caller, mainOf) || op != "flag-tab" && openedBy(caller, target) {
		return nil
	}
	return errNotOpenedHere
}

// mainAgent reports whether r is the main harness or its project's main
// agent: an ordinary project's, a repo's or a standing one's. Only the
// server's record says so, by the role it gave the harness or the key it gave
// the main agent; a name, title or group is nothing. A float isn't one,
// whatever it is over.
func mainAgent(r store.TabRecord, mainOf func(project string) string) bool {
	if r.InFloat() || r.PanelOf != "" {
		return false
	}
	return r.Role == roles.Harness ||
		r.ProjectID != "" && r.Key == "main" && mainOf != nil && mainOf(r.ProjectID) == r.ID
}

// openedBy reports whether target was opened by caller's current Claude
// session. Empty sessions match nothing.
func openedBy(caller, target store.TabRecord) bool {
	if o := target.OpenedBy; caller.Kind == agentKind {
		return o != nil && caller.Run != "" && *o == store.Opener{Tab: caller.ID, Run: caller.Run}
	}
	if caller.Claude == nil || caller.Claude.ID == "" {
		return false
	}
	o := target.OpenedBy
	return o != nil && o.Session != "" && *o == store.Opener{Tab: caller.ID, Session: caller.Claude.ID}
}

// canRead says whether caller may read target. Any of these is enough:
// the same git repo; the same project (an empty project is never the same
// as another); caller is a main agent, which reads anything. A repo not yet
// known (git hasn't answered, just after a restart) is no one's.
func canRead(caller, target store.TabRecord, mainOf func(project string) string) error {
	switch {
	case mainAgent(caller, mainOf):
		return nil
	case caller.ProjectID != "" && caller.ProjectID == target.ProjectID:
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
	errNotClaude    = errors.New("isn't an agent's session")
	errStateUnknown = errors.New("hasn't said what it's doing")
	errOwnPost      = errors.New("wrote the post")
	errWaitsOnA     = errors.New("is waiting on the user")
	errNotStopped   = errors.New("hasn't stopped")
	errStarting     = errors.New("was just woken and hasn't started yet")
	errHeld         = errors.New("is in use in a window")
	errDraft        = errors.New("has something the user typed and didn't send")
	errWokenAlready = errors.New("was already woken for this post")
)

// wakeFacts is what mayWake needs to know about a tab beyond its record.
type wakeFacts struct {
	Held  bool // a window holds it from being typed into (see heldByWindow)
	Draft bool // A has typed into it since its last Enter or prompt
	// Entered is A having pressed an enter that may have sent the draft or
	// only started a new line, with nothing typed since. After a server swap
	// it's false, so a draft that was kept waits for the next enter.
	Entered  bool
	Starting bool // it was woken or sent a card and its Claude hasn't started on it
	// StartedAt is the stop Starting was claimed for (finishedAt): by a later
	// one its Claude has been through a turn, whether or not a hook said so.
	StartedAt time.Time
	Woken     bool // it was already woken for (or given) this post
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
	// GoesOn is until when its Claude, which reads as done, is taken to be going
	// on: a hook gave it something as it stopped, and it has said nothing since.
	GoesOn time.Time
	// KeptAt is when a plugin's hook last kept it going. Claude's Stop hooks run
	// side by side, so InOut's own for that same stop may come just after.
	KeptAt time.Time
	// Left is when the user last ended the conversation in it (exit, /resume).
	Left time.Time
	// Looking is lookLater being about to see whether it can be typed into.
	Looking bool
	// ToldGone is the user having been told that its worktree has gone, so it
	// can't be woken.
	ToldGone bool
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
// rule lives here (d39): only an agent's tab in the post's project, only when
// its turn is over (which another agent than Claude has to have said) and it isn't already on its way to starting from an
// earlier wake, never while a window holds it (see heldByWindow) or while it holds something
// A typed and didn't send (so A's words are never typed into or sent),
// never its own post, and at most once per post. A session the rule turns
// away gets the post through the hook instead.
func mayWake(target store.TabRecord, post work.Post, project string, f wakeFacts) error {
	switch {
	case post.ID == "":
		return errNoPost
	case project == "" || target.ProjectID != project:
		return errOtherProject
	case target.Kind != agentKind && (target.Kind != "claude" || target.Claude == nil):
		return errNotClaude
	case post.From.Tab != "" && post.From.Tab == target.ID:
		return errOwnPost
	case target.Kind == agentKind && target.Said == nil:
		return errStateUnknown
	case doing(target).State == claude.NeedsYou:
		return errWaitsOnA
	case target.Kind == agentKind && (!settled(target.Said) || target.Said.Replayed):
		return errNotStopped
	case target.Kind == "claude" && !target.Claude.TurnOver():
		return errNotStopped
	case f.Starting:
		return errStarting
	case f.Held:
		return errHeld
	case f.Draft:
		return errDraft
	case f.Woken:
		return errWokenAlready
	}
	return nil
}
