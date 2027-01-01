package pane

import (
	"fmt"
	"time"
)

// What passes between the pane and `decisions serve` over
// $INOUT_PLUGIN_DATA/pane.sock, one JSON object a line. The pane says which
// window it is in (Hello), serve sends a Snapshot whenever something that
// window shows changes, and the pane sends an Action for each thing the user does.
// Serve applies every action: the pane never writes a decision file.
//
// Decision is the part of a decision file the pane draws, with the same
// field names as the store, so serve can fill it from a store file as it
// stands. This package doesn't import the store, so nothing here can write
// one.

// Socket is the file name of serve's socket for panes, in its data folder.
const Socket = "pane.sock"

// Hello is the pane's first line: the window it is docked in
// (INOUT_PANEL_WINDOW), and the tab it last showed, if it has been
// connected before. Serve goes by that tab only until InOut says where the
// window is, as a serve started again hasn't heard.
type Hello struct {
	Window string `json:"window"`
	Tab    string `json:"tab,omitempty"`
	// Mode is "" for the pane, "tab" for what waits in the decisions tab and
	// "tab-board" for its big picture. Neither is in a window.
	Mode string `json:"mode,omitempty"`
	// Socket is InOut's own socket, which serve isn't given.
	Socket string `json:"socket,omitempty"`
	// Settings is InOut's settings file, which serve isn't given either. The
	// strip sends it, for the key that steps in, and so does the decisions tab,
	// for the countdown InOut's line has.
	Settings string `json:"settings,omitempty"`
}

// Tab is the tab the pane's window is on, as InOut gives it.
type Tab struct {
	Key    string `json:"key,omitempty"` // the session key inside its project
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	// ProjectName is the tab's InOut project, "" at the top level.
	ProjectName string `json:"projectName,omitempty"`
	// Claude is a tab Claude runs in, whether or not its session is known yet.
	Claude bool `json:"claude,omitempty"`
}

// Snapshot is everything one window's pane shows.
type Snapshot struct {
	// StripHolds are this session's running holds, newest first.
	StripHolds []Hold `json:"stripHolds,omitempty"`
	// Tab is the tab the window is on, Session its Claude session and
	// Project its repository. Step is the session's step, 0 with none.
	Tab     Tab    `json:"tab"`
	Session string `json:"session"`
	Project string `json:"project"`
	Step    int    `json:"step"`
	Decides string `json:"decides,omitempty"` // Step in words: "decides the easy ones"
	// Decisions are the tab's session's decisions, every state.
	Decisions []Decision `json:"decisions"`
	// Others are the decisions that wait for the user from the project's other
	// sessions with a tab open, for the strip, and Main that this session is the
	// project's main agent, which always shows them (withOthers).
	Others []Decision `json:"others,omitempty"`
	Main   bool       `json:"main,omitempty"`
	// Every is what waits for the user in every session, by project then tab.
	Every []Project `json:"every"`
	// EveryOlder is how many of those the top bar doesn't count: from a
	// session with no tab open, added over a week ago.
	EveryOlder int `json:"everyOlder,omitempty"`
	// Went is what has just stopped waiting for the user, as it is now, for a
	// docked pane that has one of them open from Every.
	Went []Decision `json:"went,omitempty"`
	// Calls are Claude's calls since the user last looked, as of when this window
	// last opened Claude's calls, and CallsSince that time (RFC 3339), ""
	// when the user had never looked.
	Calls      []Call `json:"calls"`
	CallsSince string `json:"callsSince,omitempty"`
	// Notice is what serve has to tell this window, or "".
	Notice string `json:"notice"`
	// Did is what the user has just answered or otherwise done away with, from the
	// strip, the pane or the decisions tab, by "<folder>/<id>", and when.
	// Each of those is a program of its own, and no other can say it was the user.
	Did map[string]Done `json:"did,omitempty"`
	// Total is how many decisions there are anywhere, for the strip.
	Total int `json:"total,omitempty"`
	// StripKey is the key that steps into the strip (pane.StripKey), nil from
	// a serve that doesn't say.
	StripKey *string `json:"stripKey,omitempty"`
	// Unreadable is how many decision files couldn't be read.
	Unreadable int `json:"unreadable,omitempty"`
	// View, when "every", asks the pane to show every session (the user clicked
	// the top bar). Serve sends it in one snapshot only.
	View string `json:"view,omitempty"`
	// Open is the decision a "decision:<folder>/<id>" View names, sent
	// with it, so the pane can open one its own lists don't carry (another
	// session's answer, or one of Claude's calls from before its look).
	Open *Decision `json:"open,omitempty"`
	// Overlay is what a list of the decisions tab shows, set only for those.
	Overlay *Overlay `json:"overlay,omitempty"`
}

// Done is something the user did with a decision, and when. Saved is that it's an answer
// still to be sent, so the decision going from there isn't the user's doing yet.
type Done struct {
	At    time.Time `json:"at"`
	Saved bool      `json:"saved,omitempty"`
}

// Overlay is what the decisions tab draws: decisions by tab, Claude's
// calls and the holds running.
type Overlay struct {
	Groups []OverlayGroup `json:"groups"`
	Calls  []Call         `json:"calls,omitempty"`
	Holds  []Hold         `json:"holds,omitempty"`
	// Gone is what became of each decision that has just left the groups: no more
	// of it than the tab needs to say why.
	Gone []Decision `json:"gone,omitempty"`
	// Here is the tab the user is on, "" when serve doesn't know it.
	Here string `json:"here,omitempty"`
	// Shown is a mark for the last time the tab came into view, new each
	// time, "" before the first. The tab goes to the user's session once a mark.
	Shown string `json:"shown,omitempty"`
	// Find is a decision's id to open this time in view, as a forum post
	// asks.
	Find string `json:"find,omitempty"`
	// FindFolder is the one store folder Find is looked for in, and
	// FindWhere what to call it when it isn't there.
	FindFolder string `json:"findFolder,omitempty"`
	FindWhere  string `json:"findWhere,omitempty"`
	// Waiting is the number on the top bar's ◆.
	Waiting int `json:"waiting,omitempty"`
	// Off is why some sessions' waiting decisions don't count, by session.
	Off map[string]string `json:"off,omitempty"`
	// Open is the tab each session is open in, by session, for a decision the
	// Dashboard opens that no group has.
	Open map[string]Tab `json:"open,omitempty"`
}

// Why a session's waiting decisions don't count: its InOut project is
// archived, or its tab has been closed for a day.
const (
	OffArchived = "archived"
	OffEnded    = "ended"
)

// ProjectSummary is the project block above an open decision. Harness
// is the project harness's current work, or its summary when idle.
type ProjectSummary struct {
	Name     string `json:"name"`
	Harness  string `json:"harness,omitempty"`
	Sessions int    `json:"sessions,omitempty"`
	Waiting  int    `json:"waiting,omitempty"`
	// Working and NeedsYou are how many of its tabs are in each state.
	Working  int `json:"working,omitempty"`
	NeedsYou int `json:"needsYou,omitempty"`
}

// OverlayGroup is one session's decisions, with the tab it is open in.
type OverlayGroup struct {
	Project *ProjectSummary `json:"project,omitempty"`
	Tab     Tab             `json:"tab"`
	Session string          `json:"session"`
	Closed  bool            `json:"closed,omitempty"`
	// Off is why these don't count (OffArchived, OffEnded), "" when they do.
	Off     string `json:"off,omitempty"`
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
	// Now is what the session is doing now: its record's now, or its
	// active plan step when that's empty.
	Now string `json:"now,omitempty"`
	// Role, State and StateSince are the open tab's: what its Claude
	// started as, what it is doing and since when (unix seconds). PlanDone
	// of PlanTotal is its record's plan.
	Role       string `json:"role,omitempty"`
	State      string `json:"state,omitempty"`
	StateSince int64  `json:"stateSince,omitempty"`
	PlanDone   int    `json:"planDone,omitempty"`
	PlanTotal  int    `json:"planTotal,omitempty"`
	// Since is what moved in the session since the user last looked at it
	// ("since 2h: 1 new · 1 outcome"), "" when nothing did or the user never has.
	Since     string     `json:"since,omitempty"`
	Decisions []Decision `json:"decisions"`
	// Place is where the session is, set for the big picture only.
	Place *Place `json:"place,omitempty"`
}

// Place is where the big picture says a session is: its project (the
// tab's InOut project, else the one stored on the decision, else its
// repository's name) and the tab's key in that project ("5K1"), "" when
// the tab has none or no tab is open.
type Place struct {
	Project string `json:"project"`
	Key     string `json:"key,omitempty"`
}

// Hold is a running hold on some decisions' delivery, as the snapshot
// shows it.
type Hold struct {
	ID        string   `json:"id"`
	Owner     string   `json:"owner"`
	Tab       Tab      `json:"tab"`
	Session   string   `json:"session"`
	Decisions []string `json:"decisions"`
	// Keys is Decisions as "<folder>/<id>": an id alone is only one
	// repository's.
	Keys  []string  `json:"keys,omitempty"`
	Until time.Time `json:"until"`
	Kind  string    `json:"kind,omitempty"`
}

// Asker is the session a decision in Snapshot.Others is from: its tab, and the
// tab's name and place in the bar.
type Asker struct {
	Tab   string `json:"tab"`
	Name  string `json:"name"`
	Order int    `json:"order,omitempty"`
}

// Project is one project in the every-session view. Step is 0 when it is a
// repository's name rather than an InOut project, so has no step.
type Project struct {
	// Name is the repository, and Label what the heading says
	// when Name is a folder.
	Name    string     `json:"name"`
	Label   string     `json:"label,omitempty"`
	Step    int        `json:"step,omitempty"`
	Decides string     `json:"decides,omitempty"` // Step in words
	Tabs    []EveryTab `json:"tabs"`
}

// EveryTab is one tab's waiting decisions, or a closed session's (Closed,
// with no ID or number). Calls is how many of its decisions Claude took
// since the user last looked. Ready is how many answers a closed session has
// ready to send, which s sends by reopening it.
type EveryTab struct {
	ID     string `json:"id,omitempty"`
	Number int    `json:"number,omitempty"`
	// ProjectName is the tab's InOut project, "" at the top level.
	ProjectName string `json:"projectName,omitempty"`
	// ProjectID is the InOut project's id, "" at the top level.
	ProjectID string `json:"projectId,omitempty"`
	// Step is its step when that isn't the one its heading shows.
	Step      int        `json:"step,omitempty"`
	Decides   string     `json:"decides,omitempty"`
	Name      string     `json:"name"`
	Session   string     `json:"session,omitempty"`
	Closed    bool       `json:"closed,omitempty"`
	Calls     int        `json:"calls,omitempty"`
	Ready     int        `json:"ready,omitempty"`
	Decisions []Decision `json:"decisions"`
}

// Action is one thing the user did in the pane, for serve to apply: choose,
// condition, text, ask, send, looked (Claude's calls opened), leftCalls,
// agree, overrule, park (p: park, or unpark a parked one), step or hide.
// The decisions tab also has open and every (show one decision, or every
// session, in the pane), undo, answer-send (save one answer and hold it, then send
// it) and withdraw (hold, then mark it not needed). The strip has strip-answer,
// which is answer-send, and strip-undo (take back the hold ID). A decision is
// named by its store folder and id, so serve needn't look through every
// store to find it.
type Action struct {
	Do     string `json:"do"`
	Folder string `json:"folder,omitempty"`
	ID     string `json:"id,omitempty"`
	Option int    `json:"option,omitempty"`
	Text   string `json:"text,omitempty"`
	// Order is an order's items as the user left them.
	Order []int `json:"order,omitempty"`
	// Kept is what the user had typed or moved instead of what this sends.
	Kept    string `json:"kept,omitempty"`
	Project string `json:"project,omitempty"`
	Tab     string `json:"tab,omitempty"`
	Session string `json:"session,omitempty"`
	// Condition is answer-send's "if ..." on Option.
	Condition string `json:"condition,omitempty"`
	// Decisions are the answers send sends.
	Decisions []Ref `json:"decisions,omitempty"`
	// Reason is why the user went against Claude's pick, on an answer, or why a
	// decision isn't needed, on withdraw. On dock-leave it's why the last
	// decision went by itself, "" when the user answered it or asked to leave, and on
	// dock-size why another has just taken the place of the one the user was on.
	Reason string `json:"reason,omitempty"`
	// Sessions are the sessions an action names.
	Sessions []string `json:"sessions,omitempty"`
	// Rows is how tall the strip wants to be, with dock-size.
	Rows int `json:"rows,omitempty"`
	// Focus asks InOut to let the strip take the keys after o.
	Focus bool `json:"focus,omitempty"`
	// Keep tells InOut, with dock-size, that the strip always has a line where
	// Claude runs, so its box stays while the window moves to another session.
	Keep bool `json:"keep,omitempty"`
}

// TakesAway is whether a, once done, leaves its decision waiting no more, or no
// longer one of Claude's calls. send names a session and not its decisions, so
// serve marks those as it takes them.
func (a Action) TakesAway() bool {
	switch a.Do {
	case "strip-answer", "answer-send", "choose", "condition", "text", "withdraw", "park", "agree", "overrule":
		return a.ID != ""
	}
	return false
}

// Ref names one decision: its store folder and id.
type Ref struct {
	Folder string `json:"folder"`
	ID     string `json:"id"`
}

// Option is one way to settle a decision, with its case: what it changes,
// its pros and cons, and why it wasn't picked. Why and WhyNot are an older
// decision's single pro and con.
type Option struct {
	ID             int      `json:"id"`
	Label          string   `json:"label"`
	Changes        string   `json:"changes,omitempty"`
	Pros           []string `json:"pros,omitempty"`
	Cons           []string `json:"cons,omitempty"`
	NotChosen      string   `json:"notChosen,omitempty"`
	Why            string   `json:"why,omitempty"`
	WhyNot         string   `json:"whyNot,omitempty"`
	FromDiscussion bool     `json:"fromDiscussion,omitempty"`
	// Run is the one-line command or action the option will carry out.
	Run string `json:"run,omitempty"`
}

// Recommendation is the option Claude would pick, and why.
type Recommendation struct {
	Option int    `json:"option"`
	Reason string `json:"reason"`
}

// Source is a file path or a URL a decision rests on.
type Source struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// Answer is what the user chose or said.
type Answer struct {
	Option     *int   `json:"option,omitempty"`
	Text       string `json:"text,omitempty"`
	Condition  string `json:"condition,omitempty"`
	AnsweredAt string `json:"answeredAt,omitempty"`
	// OverruleReason is why the user went against Claude's pick.
	OverruleReason string `json:"overruleReason,omitempty"`
	// Order is an order's items as the user left them, by the number Claude gave each.
	Order []int `json:"order,omitempty"`
	// Says is a few words for a list on an edit or an order, whose Text is long.
	Says string `json:"says,omitempty"`
	// Kept is what the user had typed or moved when they sent Claude's own instead.
	Kept string `json:"kept,omitempty"`
}

// inBrief is the answer's own words as a list shows them.
func (a *Answer) inBrief() string {
	if a.Says != "" {
		return a.Says
	}
	return a.Text
}

// ThreadEntry is one line of a decision's discussion.
type ThreadEntry struct {
	Who      string `json:"who"`
	Text     string `json:"text"`
	At       string `json:"at"`
	Revision *int   `json:"revision,omitempty"`
	Via      string `json:"via,omitempty"`
}

// ReopenedBy is set when a decision this one depends on changed its answer.
type ReopenedBy struct {
	ID  string  `json:"id"`
	At  string  `json:"at"`
	Was *Answer `json:"was,omitempty"`
}

// HeldFor is set while an answer waits for its tab's next message.
type HeldFor struct {
	Tab     string `json:"tab"`
	Session string `json:"session"`
}

// Context is a copy of the decision's session record, as stored.
type Context struct {
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
	Now     string `json:"now,omitempty"`
	Step    string `json:"step,omitempty"`
}

// Outcome is something done as a result of the decision.
type Outcome struct {
	At      string   `json:"at"`
	Did     string   `json:"did"`
	Commits []string `json:"commits,omitempty"`
	Files   []string `json:"files,omitempty"`
}

// Decision is one decision as the pane draws it. Folder is the store folder
// it was read from, which serve adds.
type Decision struct {
	// repo is set while a list has two decisions of this id (nameClashes).
	repo           string
	ID             string          `json:"id"`
	Number         int             `json:"number"`
	Group          string          `json:"group,omitempty"`
	Section        string          `json:"section"`
	Kind           string          `json:"kind"`
	Title          string          `json:"title"`
	Short          string          `json:"short,omitempty"`
	Problem        string          `json:"problem,omitempty"`
	ProblemBy      string          `json:"problemBy,omitempty"`
	Checked        string          `json:"checked,omitempty"`
	IfNothing      string          `json:"ifNothing,omitempty"`
	ForWhom        string          `json:"forWhom,omitempty"`
	FollowsUp      string          `json:"followsUp,omitempty"`
	Scenario       string          `json:"scenario"`
	Options        []Option        `json:"options"`
	Draft          string          `json:"draft,omitempty"`
	Items          []string        `json:"items,omitempty"`
	Recommendation *Recommendation `json:"recommendation,omitempty"`
	Sources        []Source        `json:"sources,omitempty"`
	DependsOn      []string        `json:"dependsOn,omitempty"`
	Blocks         string          `json:"blocks,omitempty"`
	IsTask         bool            `json:"isTask,omitempty"`
	ReopenedBy     *ReopenedBy     `json:"reopenedBy,omitempty"`
	State          string          `json:"state"`
	ParkedReason   string          `json:"parkedReason,omitempty"`
	ParkedAt       string          `json:"parkedAt,omitempty"`
	Answer         *Answer         `json:"answer,omitempty"`
	// TakenBack is the answer u took back, while it waits for the user again.
	TakenBack *Answer       `json:"takenBack,omitempty"`
	Thread    []ThreadEntry `json:"thread,omitempty"`
	CreatedAt string        `json:"createdAt"`
	SentAt    string        `json:"sentAt,omitempty"`
	Session   string        `json:"session,omitempty"`
	Project   string        `json:"project,omitempty"`
	ProjectID string        `json:"projectId,omitempty"`
	Tab       string        `json:"tab,omitempty"`
	DecidedBy string        `json:"decidedBy,omitempty"`
	Overruled bool          `json:"overruled,omitempty"`
	AgreedAt  string        `json:"agreedAt,omitempty"`
	HeldFor   *HeldFor      `json:"heldFor,omitempty"`
	// ToldAt is set once Claude was handed the answer, until it reads it.
	ToldAt string `json:"toldAt,omitempty"`
	ToldTo string `json:"toldTo,omitempty"`
	// Checking is set while it is checked before it is taken as Claude's
	// call. It waits for the user meanwhile.
	Checking bool `json:"checking,omitempty"`
	// Impact is easy-to-undo, changes-outcome, hard-to-undo or
	// leaves-machine. Clarity and ClarityReason are the clarity check's
	// verdict and why.
	Impact        string `json:"impact,omitempty"`
	Clarity       string `json:"clarity,omitempty"`
	ClarityReason string `json:"clarityReason,omitempty"`
	// ImpactRaisedFrom is the impact Claude gave, when the check found it
	// higher.
	ImpactRaisedFrom string `json:"impactRaisedFrom,omitempty"`
	// ImpactNoModel is that no model checked its impact, as token use was low.
	ImpactNoModel bool `json:"impactNoModel,omitempty"`
	// Holding is set by serve only: it is in a running hold.
	Holding bool `json:"holding,omitempty"`
	// sendsIn is a holding decision's time left as its tab says it.
	sendsIn string
	// Drafted is set by serve only: something typed on it is saved on disk.
	Drafted bool `json:"drafted,omitempty"`
	// From is set by serve only: another session of the project asked it.
	From *Asker `json:"from,omitempty"`
	// Waiting is "blocked" or "carrying-on", or empty when Claude didn't say.
	Waiting  string    `json:"waiting,omitempty"`
	Context  *Context  `json:"context,omitempty"`
	Outcomes []Outcome `json:"outcomes,omitempty"`
	Folder   string    `json:"folder"`
}

// BeingChecked is whether the decision is going through a check.
func BeingChecked(d Decision) bool { return IsBeingChecked(d.State, d.Checking) }

// IsBeingChecked is the one rule for a decision being checked, which serve
// uses too: the clarity check's state, or the impact check's Checking flag
// on one still waiting (open or live). A Checking left on an answered one
// doesn't count.
func IsBeingChecked(state string, checking bool) bool {
	return state == "clarity-check" || checking && (state == "open" || state == "live")
}

// Call is one of Claude's calls in Claude's calls, with the number of the
// tab its session is open in, 0 when none is.
type Call struct {
	Decision
	TabNumber int `json:"tabNumber,omitempty"`
	// TabProject is that tab's InOut project, "" at the top level.
	TabProject string `json:"tabProject,omitempty"`
	// Place is where the call's session is, set for the big picture only.
	Place *Place `json:"place,omitempty"`
}

// TabLabel is how text names a tab: "tab 3 in decisions-revamp", "tab 3"
// at the top level, or "" when its number isn't known. InOut numbers tabs
// within their own project's list, so two projects can each have a tab 3.
func TabLabel(number int, project string) string {
	if n := tabNumberIn(number, project); n != "" {
		return "tab " + n
	}
	return ""
}

// tabNumberIn is TabLabel without the "tab ": "3 in decisions-revamp", "3",
// or "".
func tabNumberIn(number int, project string) string {
	switch {
	case number <= 0:
		return ""
	case project == "":
		return fmt.Sprint(number)
	default:
		return fmt.Sprintf("%d in %s", number, project)
	}
}
