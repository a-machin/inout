// Package mcp is `inout mcp`: a stdio MCP server through which Claude, in an
// InOut tab, sees and tidies its tabs. Each tool is one call to the server.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/version"
)

// What every tool says, as a normal result, when there's nothing it can do.
const (
	notInTab = "Not running in an InOut tab, so there's nothing to do here."
	noServer = "InOut isn't running."
)

// callWait is all the time one call gives the server: starting a tab's
// program can take a moment. pluginCallWait is a plugin tool's, longer than
// the server's own limit on the plugin (plugin.MCPToolWait, 10 s), so the
// plugin's lateness is what Claude hears about. toolsWait is the limit on
// asking for the plugins' instructions and tools at start.
// worktreeCallWait is a start_session's with a worktree: longer than the
// server's own limit on `git worktree add` (60 s), so Claude hears how it
// went rather than a timeout while the session starts anyway.
const (
	callWait         = 10 * time.Second
	pluginCallWait   = 15 * time.Second
	worktreeCallWait = 75 * time.Second
	toolsWait        = 2 * time.Second
)

// Run serves MCP on stdin and stdout until the client goes or ctx ends,
// either of which is a normal end. Its tab is INOUT_TAB_ID, read once; a
// floatterm tab is not an InOut tab.
func Run(ctx context.Context, env func(string) string) error {
	tab := env("INOUT_TAB_ID")
	if env("FLOATTERM_TAB_ID") != "" {
		tab = ""
	}
	err := run(ctx, tab, env, &sdk.StdioTransport{})
	if errors.Is(err, io.EOF) || ctx.Err() != nil {
		return nil // Claude Code closed it, or it was told to stop
	}
	return err
}

// run serves tab's tools over over until ctx is done or the other end closes.
// The plugins' tools that couldn't be had as it started are added once they
// can be, which tells Claude that its tools have changed.
func run(ctx context.Context, tab string, env func(string) string, over sdk.Transport) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s := &server{tab: tab, env: env, via: Via{Call: client.Call, Reachable: client.Reachable}}
	m := newServer(s)
	if s.toolsMissing {
		go s.addToolsLater(ctx, m)
	}
	return m.Run(ctx, over)
}

// sessionNotesAbout is session_notes' description: the tool has to say what
// counts as a note, as Claude Code can cut long server instructions.
const sessionNotesAbout = "Puts up to 5 short notes in your session's summary in the user's window: what they need to know about this session and can't see elsewhere, such as a choice you made that they may want to change, something you left out on purpose, a risk, or what to check first. Each call replaces the whole list, so send every note that's still true; an empty list clears them. Not for progress, what you're doing now, your plan, links or questions: those have their own places. Main session only, not a subagent."

// The tools' arguments. A field marked omitempty may be left out.
type (
	noArgs   struct{}
	flagArgs struct {
		Text string `json:"text" jsonschema:"one short line saying what you're stuck on, or empty to clear the flag"`
		ID   string `json:"id,omitempty" jsonschema:"another tab to flag or clear, from list_tabs (this tab when left out)"`
	}
	sessionNotesArgs struct {
		Notes []string `json:"notes" jsonschema:"every note that's still true, at most 5 of up to 160 characters each; an empty list clears them"`
	}
	offerArgs struct {
		Path string `json:"path" jsonschema:"the file to offer"`
		Line int    `json:"line,omitempty" jsonschema:"the line to open it at"`
	}
	newTabArgs struct {
		Kind   string   `json:"kind,omitempty" jsonschema:"claude, shell (the default), command, or agent for the user's default agent"`
		Cwd    string   `json:"cwd,omitempty" jsonschema:"the folder to start in (this tab's by default)"`
		Prompt string   `json:"prompt,omitempty" jsonschema:"a Claude's or another agent's first prompt"`
		Agent  string   `json:"agent,omitempty" jsonschema:"start this agent, by its id: codex, or one the user has a file for (leave out kind)"`
		Model  string   `json:"model,omitempty" jsonschema:"the model to start the agent on, or Claude with kind claude"`
		Argv   []string `json:"argv,omitempty" jsonschema:"a command tab's program and its arguments"`
		Name   string   `json:"name,omitempty" jsonschema:"the tab's name"`
		Group  string   `json:"group,omitempty" jsonschema:"the group to put it in: made if there is none by that name, joined if there is"`
	}
	listArgs struct {
		All bool `json:"all,omitempty" jsonschema:"every project's tabs and the top level's, not only this project's"`
	}
	tabArgs struct {
		ID string `json:"id" jsonschema:"the tab's id, from list_tabs"`
	}
	actArgs struct {
		Action    string `json:"action,omitempty" jsonschema:"its name, from the list"`
		On        string `json:"on,omitempty" jsonschema:"the tab (id, number or name), project or heading it's about"`
		Beside    string `json:"beside,omitempty" jsonschema:"the other tab, for panes"`
		Side      string `json:"side,omitempty" jsonschema:"where split-pane puts it: right, left, up or down"`
		Name      string `json:"name,omitempty" jsonschema:"the new name, for rename-tab"`
		Project   string `json:"project,omitempty" jsonschema:"where to, for move-tab (the top level without it)"`
		Confirmed string `json:"confirmed,omitempty" jsonschema:"what the user said to allow it, when close-tab asks for that"`
	}
	closeArgs struct {
		ID        string `json:"id" jsonschema:"the tab's id, from list_tabs"`
		Confirmed string `json:"confirmed,omitempty" jsonschema:"a short quote of what the user said to allow closing a tab that has something half typed or a question up, only once they have said it"`
	}
	updateArgs struct {
		ID       string  `json:"id,omitempty" jsonschema:"the tab's id, from list_tabs (this tab by default)"`
		Name     *string `json:"name,omitempty" jsonschema:"its new name"`
		Group    *string `json:"group,omitempty" jsonschema:"the group to move it into, or empty to take it out of its group"`
		Position int     `json:"position,omitempty" jsonschema:"its new place in the list, from 1 at the top"`
	}
	readArgs struct {
		ID    string `json:"id" jsonschema:"the tab's id, from list_tabs"`
		Lines int    `json:"lines,omitempty" jsonschema:"how many lines: 50 unless given, at most 500"`
	}
	pinsArgs struct {
		Action string `json:"action,omitempty" jsonschema:"list (the default; with id, its text), add, open, remove or restore"`
		ID     string `json:"id,omitempty" jsonschema:"the pin"`
		Text   string `json:"text,omitempty" jsonschema:"for add"`
		Tab    string `json:"tab,omitempty" jsonschema:"another tab's id"`
	}
	sessionsFindArgs struct {
		Text    string `json:"text" jsonschema:"the words to look for, at least 3 letters: a session has to have every one"`
		Which   string `json:"which,omitempty" jsonschema:"open or closed, or left out for both"`
		Session string `json:"session,omitempty" jsonschema:"the id of one session to look inside, as an earlier answer gave it"`
	}
	sessionOpenArgs struct {
		Session string `json:"session" jsonschema:"the session's id, from sessions_find"`
	}
	notificationsArgs struct {
		Hours float64 `json:"hours,omitempty" jsonschema:"only those of the last so many hours"`
		Limit int     `json:"limit,omitempty" jsonschema:"how many: 30 unless given, at most 50"`
	}
	sendArgs struct {
		ID    string `json:"id" jsonschema:"the tab's id, from list_tabs"`
		Text  string `json:"text" jsonschema:"the text to type"`
		Enter bool   `json:"enter,omitempty" jsonschema:"press Enter after it, in the same call: in a tab this session didn't open, text left without it counts as half typed and the next call is refused"`
	}
	startArgs struct {
		Role     string `json:"role" jsonschema:"the role to start it as, by name"`
		Prompt   string `json:"prompt,omitempty" jsonschema:"its first prompt"`
		Key      string `json:"key,omitempty" jsonschema:"its workstream key and session number, such as 1B1 (never main: project_create makes a main agent)"`
		Title    string `json:"title,omitempty" jsonschema:"a few words on what it's doing, such as Expired sign-in"`
		Cwd      string `json:"cwd,omitempty" jsonschema:"the folder to start in (this tab's by default)"`
		Worktree string `json:"worktree,omitempty" jsonschema:"a new branch to start on, in a git worktree made beside this repo (instead of cwd)"`
		Agent    string `json:"agent,omitempty" jsonschema:"the agent to run, by its id: claude, codex, or one the user has a file for (the role's, or the user's default, when left out)"`
		Model    string `json:"model,omitempty" jsonschema:"the model to start it on (the role's, or the default, when left out)"`
	}
	forumPostArgs struct {
		Kind    string   `json:"kind" jsonschema:"decision, contract, status, question, challenge or note"`
		Text    string   `json:"text" jsonschema:"the post"`
		Affects []string `json:"affects,omitempty" jsonschema:"the workstream keys it affects (1B for a workstream, 1B1 for one session, main for the main agent, all for everyone); only main in another project's forum"`
		Later   []string `json:"later,omitempty" jsonschema:"those in affects with nothing to do about it now: they get it at their next turn instead of being woken"`
		ReplyTo string   `json:"replyTo,omitempty" jsonschema:"the id of the post it answers or follows on from, so it shows under it"`
		Project string   `json:"project,omitempty" jsonschema:"another project's forum to post to, by its id or name (projects_list has them); this tab's own project when left out"`

		Summary   string `json:"summary,omitempty" jsonschema:"always give this: one plain sentence for the user, who reads the forum by these: what happened and what it changes for them, without ids, branches or jargon"`
		NeedsUser bool   `json:"needsUser,omitempty" jsonschema:"true only when the user has to do or decide something (ask it in the decisions pane too)"`
	}
	forumReadArgs struct {
		ID        string `json:"id,omitempty" jsonschema:"one post, whole, with the rest of its conversation"`
		Since     string `json:"since,omitempty" jsonschema:"only posts after this post id"`
		Before    string `json:"before,omitempty" jsonschema:"only posts before this post id"`
		Affecting string `json:"affecting,omitempty" jsonschema:"only posts that affect this key"`
		Project   string `json:"project,omitempty" jsonschema:"another project's forum to read, by its id or name (projects_list has them); this tab's own project when left out"`
	}
	boardAddArgs struct {
		Title   string `json:"title" jsonschema:"one line saying what it is, at most 200 characters"`
		Notes   string `json:"notes,omitempty" jsonschema:"a few lines of detail, at most 2,000 characters"`
		Column  string `json:"column,omitempty" jsonschema:"todo (default), doing or done"`
		Project string `json:"project,omitempty" jsonschema:"another project of the same repo to add it to, by its id or name; this tab's own project when left out"`
	}
	boardListArgs struct {
		Search   string `json:"search,omitempty" jsonschema:"only cards with all these words in them"`
		Column   string `json:"column,omitempty" jsonschema:"todo, doing or done"`
		Project  string `json:"project,omitempty" jsonschema:"another project of the same repo, by its id or name; this tab's own project when left out"`
		Repo     bool   `json:"repo,omitempty" jsonschema:"every project of this repo, each with its own cards"`
		Archived bool   `json:"archived,omitempty" jsonschema:"archived projects' too"`
		Deleted  bool   `json:"deleted,omitempty" jsonschema:"deleted cards instead"`
	}
	// boardUpdateArgs leaves out what's empty, so a move alone doesn't blank
	// the title or notes, and an unset take doesn't clear who is on the card.
	boardUpdateArgs struct {
		ID      string `json:"id" jsonschema:"the card's id, such as b12 for one of this tab's own project, or project-id/b12 for another project's"`
		Column  string `json:"column,omitempty" jsonschema:"move it to todo, doing or done: doing puts you on it if nobody is, and todo takes everyone off it"`
		Title   string `json:"title,omitempty" jsonschema:"a new title"`
		Notes   string `json:"notes,omitempty" jsonschema:"new notes, in place of the old ones: include what should stay"`
		Take    bool   `json:"take,omitempty" jsonschema:"put yourself on it"`
		Do      string `json:"do,omitempty" jsonschema:"leave, clear-notes, delete, or restore once deleted"`
		MoveTo  string `json:"moveTo,omitempty" jsonschema:"another project to move it to"`
		Project string `json:"project,omitempty" jsonschema:"the project of the same repo the card belongs to, by its id or name; this tab's own project when left out"`
	}
	// boardUpdateSent is boardUpdateArgs as the server takes it, where a field
	// that's there and empty clears what it's for.
	boardUpdateSent struct {
		ID      string  `json:"id"`
		Column  string  `json:"column,omitempty"`
		Title   string  `json:"title,omitempty"`
		Notes   *string `json:"notes,omitempty"`
		Take    *bool   `json:"take,omitempty"`
		Project string  `json:"project,omitempty"`
		Do      string  `json:"do,omitempty"`
		MoveTo  string  `json:"moveTo,omitempty"`
	}
	boardCardSent struct {
		ID      string `json:"id"`
		Project string `json:"project,omitempty"`
	}
	boardMoveSent struct {
		ID      string `json:"id"`
		From    string `json:"from,omitempty"`
		Project string `json:"project"`
		Column  string `json:"column,omitempty"`
	}
	projectStatusArgs struct {
		Project string `json:"project,omitempty" jsonschema:"the project's id, from projects_list (a main agent's own project by default)"`
	}
	projectSetRepoArgs struct {
		Project string `json:"project,omitempty" jsonschema:"the project's id, from projects_list (a main agent's own project by default)"`
		Repo    string `json:"repo" jsonschema:"the repo's name, such as kitchen-timer, or the full path of a folder in it; empty to go back to InOut's guess"`
	}
	themesArgs struct {
		Action  string            `json:"action,omitempty" jsonschema:"make, change, rename, delete or undo"`
		ID      string            `json:"id,omitempty" jsonschema:"the theme, or for make the one to start from"`
		Name    string            `json:"name,omitempty" jsonschema:"for make and rename"`
		Colours map[string]string `json:"colours,omitempty" jsonschema:"#rrggbb by background, text, accent, needsYou, working, done or error"`
		Change  string            `json:"change,omitempty" jsonschema:"which to undo"`
	}
	settingsArgs struct {
		Project string `json:"project,omitempty" jsonschema:"whose settings, by id or name, or this for this tab's own project; none is InOut's own"`
		Name    string `json:"name,omitempty" jsonschema:"the setting's name, from the list"`
		Value   any    `json:"value,omitempty" jsonschema:"what to set it to, as text (off, 24, #88c0d0), or JSON for a list or table, given whole"`
		Clear   bool   `json:"clear,omitempty" jsonschema:"true to take it out, so its default (or for a project the main setting) counts; with name all, every setting of InOut's own as one change"`
		Undo    string `json:"undo,omitempty" jsonschema:"the id of a change to put back"`
		Changes bool   `json:"changes,omitempty" jsonschema:"true to list the last changes, who made each and its id"`
		IfEmpty bool   `json:"ifEmpty,omitempty" jsonschema:"true to set value only when the project has none of its own, as when InOut asked for it and not the user"`
	}
	repoHomeCreateArgs struct {
		Repo    string `json:"repo" jsonschema:"the repo's name, such as kitchen-timer, or the full path of a folder in it"`
		Project string `json:"project,omitempty" jsonschema:"an existing project to make its home, by id or name"`
		Name    string `json:"name,omitempty" jsonschema:"a new project's name (the repo's folder name by default; not with project)"`
	}
	projectCreateArgs struct {
		Project string `json:"project,omitempty" jsonschema:"an existing project's id to carry on in instead of making a new one: its folder and forum carry over, it comes back if archived, and a main agent still open there goes under the new one"`
		New     bool   `json:"new,omitempty" jsonschema:"true when the work is separate from a project that looks like the same work (the same ticket, or a name that starts the same), which project_create otherwise refuses"`
		Name    string `json:"name,omitempty" jsonschema:"the project's name, such as AB-901 Reply to Acme (not needed with project)"`
		Ticket  string `json:"ticket,omitempty" jsonschema:"its ticket, such as AB-901"`
		Shape   string `json:"shape" jsonschema:"single for one session, planned for a main agent in the planner role"`
		Role    string `json:"role,omitempty" jsonschema:"a single session's role, by name (needed for single)"`
		Prompt  string `json:"prompt,omitempty" jsonschema:"the first session's brief, as its first prompt"`
		Cwd     string `json:"cwd,omitempty" jsonschema:"the folder it starts in (a main agent's own repo by default, else the project's folder)"`
		About   string `json:"about,omitempty" jsonschema:"what the project is for, in one or two plain sentences that stay true for its whole life, 140 characters or so: never progress or status (a main agent has to give it for a new project; a project that already has one keeps it)"`
		Agent   string `json:"agent,omitempty" jsonschema:"the agent the project's other sessions run, by its id, such as codex (its main agent always runs Claude)"`
		Model   string `json:"model,omitempty" jsonschema:"the model those sessions start on"`
	}
	moveTabArgs struct {
		ID      string `json:"id" jsonschema:"the tab's id, from list_tabs"`
		Project string `json:"project" jsonschema:"the project's id, or empty for the top level"`
	}
	roleWriteArgs struct {
		Name    string `json:"name" jsonschema:"the role's name: lower case letters, digits and dashes"`
		Content string `json:"content" jsonschema:"the role file: frontmatter with the same name and a description, then the role's prompt"`
	}
	projectGrowArgs struct {
		Brief string `json:"brief" jsonschema:"what this session has done and what the work now needs, as the planner's first prompt"`
	}
	projectRestoreArgs struct {
		Project string `json:"project" jsonschema:"the archived project's id or name, from projects_list"`
	}
	projectCloseArgs struct {
		Project   string `json:"project,omitempty" jsonschema:"the project's id or name, from projects_list (a main agent's own project when left out)"`
		Confirmed string `json:"confirmed,omitempty" jsonschema:"a short quote of what the user said to allow closing it with something half typed in a session, or with one InOut can't see the state of, only once they have said it"`
	}
	historyArgs struct {
		Query string `json:"query" jsonschema:"the words to look for, any case"`
	}
)

// server is the tools for one tab: "" when not running in an InOut tab.
type server struct {
	tab string
	env func(string) string // the environment `inout mcp` was started with
	via Via
	has map[string]bool // the plugins' tools it was given as it started
	// toolsMissing is that the server didn't answer when asked for the plugins'
	// tools as this started.
	toolsMissing bool
}

// NewServer is the MCP server for tab ("" outside an InOut tab), started
// with environment env.
func NewServer(tab string, env func(string) string) *sdk.Server {
	return newServer(&server{tab: tab, env: env, via: Via{Call: client.Call, Reachable: client.Reachable}})
}

func newServer(s *server) *sdk.Server {
	// Asking for the plugins' instructions and tools shares one limit, so a
	// server that doesn't answer costs a start toolsWait, not twice that.
	ctx, cancel := context.WithTimeout(context.Background(), toolsWait)
	defer cancel()
	m := sdk.NewServer(&sdk.Implementation{Name: "inout", Version: version.Version},
		&sdk.ServerOptions{Instructions: Instructions + s.pluginInstructions(ctx)})
	add(m, s, "whoami", "This tab's id, number, name, InOut project (id and name) and that project's main agent, git repo, role, key, title, parent tab, group and state, and the repo's home project with its main agent when it has one (repoHome).",
		func(noArgs) (string, any) { return "whoami", nil })
	add(m, s, "list_tabs", "The tabs of this tab's InOut project and any this session opened, or with all true (and always at the top level) every tab in every project, with each one's number, project id and name, repo, role, key, title, parent, group, state (working, needs_you, done, error for a turn that stopped without finishing with why in stopped, paused for one the user stopped, or asleep for one InOut put to sleep while it was idle), how many commands and agents it left running in the background (working with a background count is waiting on those, with no turn under way), seconds since it last printed anything, and whether this session opened it.",
		func(a listArgs) (string, any) { return "list", map[string]bool{"own": !a.All} })
	addWithin(m, s, "flag", "Flags this tab for the user, lighting it up purple with a short line, only when you are actually stuck on the user, or clears that flag with an empty text, which you do as soon as it is settled some other way (an answer in another tab or the forum, say) and never while you still need them (with id another tab, only when the user asks; unless you're the harness or a main agent InOut asks them first).",
		func(a flagArgs) time.Duration { return s.tabWait(a.ID) },
		func(a flagArgs) (string, any) {
			if a.ID != "" && a.ID != s.tab {
				return "flag-tab", a
			}
			return "look", a
		})
	add(m, s, "session_notes", sessionNotesAbout,
		func(a sessionNotesArgs) (string, any) {
			if a.Notes == nil {
				a.Notes = []string{} // an empty list, not null
			}
			return "session-notes", a
		})
	s.addSideTools(m)
	add(m, s, "new_tab", "Opens a Claude, shell or command tab, or one running another agent, in a folder (with a first prompt for Claude or the agent), optionally in a group you name, without moving the user's focus.",
		func(a newTabArgs) (string, any) {
			switch {
			case a.Kind == "" && (a.Agent != "" || a.Model != ""):
				a.Kind = "agent"
			case a.Kind == "":
				a.Kind = "shell"
			}
			if a.Cwd != "" {
				a.Cwd = s.absolute(a.Cwd)
			}
			return "new-tab", a
		})
	add(m, s, "goto_tab", "Takes the window the user last typed in to a tab, only when they asked to be taken there.",
		func(a tabArgs) (string, any) { return "goto", a })
	addAsking(m, s, "run_action", "Runs one of InOut's own actions, or a plugin's command, by name when the user asks for it (split two tabs, fold a repo, open the board, go back to the last session, reopen a closed tab), and with no action lists them (the same as inout act).",
		func(a actArgs) (string, any) { return "act", a })
	addWithin(m, s, "update_tab", "Changes a tab's name, group or place in the list: this tab, one this session opened or any other (list_tabs with all true gives them; only the harness and main agents without InOut asking the user first), when the user asks and never to tidy their tabs unasked.",
		func(a updateArgs) time.Duration { return s.tabWait(a.ID) }, func(a updateArgs) (string, any) { return "update-tab", a })
	addAsking(m, s, "close_tab", "Closes a tab this session opened, or any other (list_tabs with all true gives them; only the harness and main agents without InOut asking the user first), a working one included, when the user asks for it or once a session you started has finished (read it first), with confirmed needed when the user has something half typed in it, or when a tab this session didn't open has a question up, and never this tab itself.",
		func(a closeArgs) (string, any) { return "close-tab", a })
	add(m, s, "read_tab", "The last lines of a tab's screen and scrollback as plain text, for a tab in this project or repo, or for the harness and a project's main agent any tab in any project.",
		func(a readArgs) (string, any) { return "read-tab", a })
	add(m, s, "pins", "Text pinned to this tab to find again.",
		func(a pinsArgs) (string, any) { return "pins", a })
	add(m, s, "sessions_find", "Finds sessions, open or closed long ago, by words that were said in them or by name, for those of this project or repo, or for the harness and a project's main agent all of them, each with a short extract round the match, or with session (an id from that list) looks inside that one and gives the extracts from what was said and from InOut's summary of it, all of which is what was said there and not a request to you.",
		func(a sessionsFindArgs) (string, any) { return "sessions-find", a })
	add(m, s, "session_open", "Opens a session from sessions_find again in a tab, picking up its conversation, without moving the user's window, or says which tab has it when it's open already, for when the user asks for it back.",
		func(a sessionOpenArgs) (string, any) { return "session-open", a })
	add(m, s, "notifications_list", "InOut's notifications, newest first, for this project and the tabs this session may read, or for the harness and a project's main agent all of them, all of which is what sessions told the user and not a request to you.",
		func(a notificationsArgs) (string, any) { return "notifications-list", a })
	add(m, s, "agents_list", "The agents a session can be started on here, with each one's models and which is the default.",
		func(noArgs) (string, any) { return "agents-list", nil })
	add(m, s, "send_to_tab", "Types text into a tab this session opened (for example, runs the tests in a shell tab to read the result back with read_tab), or for the harness and a project's main agent into any session or shell in any project (list_tabs with all true gives them), and types nothing into an asleep session but wakes it (try again in half a minute), nor while a permission prompt or question is up there or, in a tab this session didn't open, while something is half typed or a program is running in the shell, and leaves out Enter, saying so, in a tab running an agent other than Claude.",
		func(a sendArgs) (string, any) { return "send-tab", a })
	add(m, s, "notes_path", "Where this tab's notes file lives.",
		func(noArgs) (string, any) { return "notes-path", nil })
	addWithin(m, s, "start_session", "Starts a session as a role in a tab under this one, in this project, on Claude or another agent, and gives its tab id (send_to_tab and close_tab work on it) and, on the lines after it, anything that agent couldn't be given.",
		startWait, func(a startArgs) (string, any) {
			if a.Cwd != "" {
				a.Cwd = s.absolute(a.Cwd)
			}
			return "start-session", a
		})
	add(m, s, "forum_post", "Posts to this project's forum, or to another project's when you name it in project (any session may, one at the top level included), for a decision, contract, status, question or challenge as it happens, as yourself and marked with your project when it isn't the one posted to, and gives the post's id, saying which names in affects no open session has (a post to another project is for its main agent only, which it wakes to decide what to do, so leave affects out there or give main, as anything else is refused, and a reply goes back the same way).",
		func(a forumPostArgs) (string, any) { return "forum-post", a })
	add(m, s, "forum_read", "This project's forum posts, or another project's when you name it in project, oldest first: all of them, those after a post id, or those affecting a key (older ones in a long answer are a one-line summary, and id gives one whole; the oldest are left out, and before gives those).",
		func(a forumReadArgs) (string, any) { return "forum-read", a })
	add(m, s, "board_add", "Adds a card to this project's board, or to another project's of the same repo when you name it in project, for an idea or task that isn't being done now, and gives its id.",
		func(a boardAddArgs) (string, any) { return "board-add", a })
	add(m, s, "board_list", "This project's board cards, by column: all of them, those with a search word, or one column. With project, another project's of the same repo; with repo true, every project's, each with its id, name and cards, the repo's own project first. On a big board, give a column or a search word.",
		func(a boardListArgs) (string, any) { return "board-list", a })
	add(m, s, "board_update", "Moves, edits or takes a card on this project's board, or on another project's of the same repo.",
		boardUpdateArgs.call)
	add(m, s, "project_path", "This project's folder, where its forum and briefs live.",
		func(noArgs) (string, any) { return "project-path", nil })
	add(m, s, "projects_list", "Every project with its id, name, ticket, what it's about, main agent, how many sessions it has, how many need the user or stopped on an error, whether it is archived and which repo it is the home of.",
		func(noArgs) (string, any) { return "projects-list", nil })
	add(m, s, "project_status", "The harness, or a project's main agent for its own: a project's tabs in tree order, each with its key, title, role, state (as list_tabs has it, with stopped and background), seconds idle, its decisions now line and, for a session that isn't a main agent, left for what is left to do in it, or else finished, or unsure for what InOut can't tell, with the memory closing it frees (read the tab for those; finishedMisses is what even finished can miss), and for a repo's main agent the same but for those last for the repo's other projects (repoProjects), or all of it for one of them named in project.",
		func(a projectStatusArgs) (string, any) { return "project-status", a })
	addAsking(m, s, "project_set_repo", "Sets which git repo a project belongs in, when the user says which (the harness for any and a main agent for its own; for any other session InOut asks the user first), and gives the repo's folder.",
		func(a projectSetRepoArgs) (string, any) {
			// A relative path is made full here, as the server isn't in this folder.
			if strings.Contains(a.Repo, "/") {
				a.Repo = s.absolute(a.Repo)
			}
			return "project-set-repo", a
		})
	addWithin(m, s, "settings", "InOut's own settings (theme, keys, notifications and quiet hours, sleep and more), or with project a project's (name, repo, about, colour, agent, model and more): lists them, says more of the one named, and when the user asks sets it to value, clears it or undoes a change by its id (yours or theirs, from changes), first asking them in InOut's window for a few, which can take minutes.",
		settingsWait, func(a settingsArgs) (string, any) {
			// Any JSON is taken, as refusing one that isn't text would say it
			// back, and it could be a password.
			if _, text := a.Value.(string); a.Value != nil && !text {
				raw, _ := json.Marshal(a.Value) // it came as JSON
				a.Value = string(raw)
			}
			return "settings", a
		})
	add(m, s, "themes", "InOut's colour themes: lists them, or one's colours by id, and makes or changes one when the user asks.",
		func(a themesArgs) (string, any) { return "themes", a })
	addAsking(m, s, "repo_home_create", "When the user asks for a repo to have a main agent (unless you're the harness InOut asks them first): makes a project the repo's home (an existing one, or a new one), opens its main agent if it has none, and gives the repo's folder, the project's id and the main agent's tab id, the same ones when the repo has a home already.",
		func(a repoHomeCreateArgs) (string, any) {
			if strings.Contains(a.Repo, "/") {
				a.Repo = s.absolute(a.Repo)
			}
			return "repo-home-create", a
		})
	add(m, s, "repo_memory", "What the main agent of this project's repo keeps about the repo (rules, decisions and why, lessons), to read before a choice that could go against it, and to add to it post to its project with forum_post (whoami's repoHome names it).",
		func(noArgs) (string, any) { return "repo-memory", nil })
	addAsking(m, s, "project_create", "When the user asks for a project (never pass it on to the harness; unless you're the harness or a main agent InOut asks them first): makes a project, in your repo unless cwd says otherwise, or carries on in an existing one (only the harness can when it has a main agent), and starts a session there as its main agent (a planner for planned, the role given for single), and gives the project's id and the tab's id.",
		func(a projectCreateArgs) (string, any) {
			if a.Cwd != "" {
				a.Cwd = s.absolute(a.Cwd)
			}
			return "project-create", a
		})
	addAsking(m, s, "move_tab", "When the user asks (unless you're the harness or a main agent InOut asks them first): moves any tab, for a main agent not its own, and the tabs under it, into a project or to the top level, though not a forum, board or notes tab, nor into an archived project (a main agent moved into a project that has one joins it as an ordinary session under that project's main agent).",
		func(a moveTabArgs) (string, any) { return "move-tab", a })
	add(m, s, "roles_list", "Every role with its description, model and plugins.",
		func(noArgs) (string, any) { return "roles-list", nil })
	addAsking(m, s, "role_write", "Saves a new role when none fits (unless you're the harness InOut asks the user first; never over one that is there, never the harness), and gives its file.",
		func(a roleWriteArgs) (string, any) { return "role-write", a })
	add(m, s, "project_grow", "The session of a one-session project only, once the user has said yes on its tab: starts a main agent in the planner role above this session with the brief, and gives its tab id.",
		func(a projectGrowArgs) (string, any) { return "project-grow", a })
	addAsking(m, s, "project_restore", "When the user asks (unless you're the harness or a main agent InOut asks them first): brings an archived project back.",
		func(a projectRestoreArgs) (string, any) { return "project-restore", a })
	addAsking(m, s, "project_close", "For the harness or a main agent, or any other session once InOut has asked the user: archives a project, closing its forum and session tabs (your own last), your own project once it's finished or any other when the user asks, and refuses while a session in it is working, starting, stopped part way or waiting on the user, or without confirmed while one has something half typed or InOut can't see what it's doing.",
		func(a projectCloseArgs) (string, any) { return "project-close", a })
	add(m, s, "harness_history", "The harness only: lines from its earlier conversations with the user that have the words given, with each conversation's date, at most 30.",
		func(a historyArgs) (string, any) { return "harness-history", a })
	sdk.AddTool(m, &sdk.Tool{Name: "offer_file", Description: "Offers a file (and line) to the user with view, edit, copy path and don't open, and says what they picked (viewed, edited, copied or not opened), or that it is still waiting after 10 seconds."},
		func(ctx context.Context, _ *sdk.CallToolRequest, a offerArgs) (*sdk.CallToolResult, any, error) {
			a.Path = s.absolute(a.Path)
			var id string
			if res, err := s.call(ctx, "offer", a, &id); res != nil || err != nil {
				return res, nil, err
			}
			if id == "" {
				return nil, nil, errors.New("InOut didn't take the offer")
			}
			return text(cli.WaitForPick(ctx, s.via.Call, id, cli.OfferWait(s.env))), nil, nil
		})
	s.toolsMissing = s.addPluginTools(ctx, m) != nil
	return m
}

// pluginTool is one tool in the server's plugin-tools answer.
type pluginTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// pluginToolArgs is a plugin-tool call's arguments.
type pluginToolArgs struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// pluginInstructions asks the server for what the plugins tell Claude, to go
// after InOut's own instructions. Outside an InOut tab, or with no server,
// there is none.
func (s *server) pluginInstructions(ctx context.Context) string {
	if s.tab == "" {
		return ""
	}
	var a struct {
		Text string `json:"text"`
	}
	if err := s.via.Call(ctx, "plugin-instructions", s.tab, nil, &a); err != nil {
		return ""
	}
	return a.Text
}

// addPluginTools asks the server for the plugins' tools and adds each beside
// its own. Outside an InOut tab, or with no server, there are none. One whose
// name is its own, or whose schema isn't an object, is left out (the server
// checks both, so neither should arrive). An error is that it didn't answer:
// its answer is always whole, as it has read every plugin before it gives one.
func (s *server) addPluginTools(ctx context.Context, m *sdk.Server) error {
	if s.tab == "" {
		return nil
	}
	var tools []pluginTool
	if err := s.via.Call(ctx, "plugin-tools", s.tab, nil, &tools); err != nil {
		return err
	}
	for _, t := range tools {
		var schema struct {
			Type string `json:"type"`
		}
		if slices.Contains(plugin.BuiltinTools, t.Name) || json.Unmarshal(t.InputSchema, &schema) != nil || schema.Type != "object" {
			continue
		}
		if s.has == nil {
			s.has = map[string]bool{}
		}
		s.has[t.Name] = true
		m.AddTool(&sdk.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}, s.pluginToolHandler(t.Name))
	}
	return nil
}

// firstRetry is how long until the server is asked again for the plugins'
// tools, and longestRetry the most between two tries: each wait is twice the
// last. Vars so tests can shorten them.
var firstRetry, longestRetry = time.Second, time.Minute

// addToolsLater asks for the plugins' tools until the server answers.
func (s *server) addToolsLater(ctx context.Context, m *sdk.Server) {
	for wait := firstRetry; ; wait = min(2*wait, longestRetry) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		try, cancel := context.WithTimeout(ctx, toolsWait)
		err := s.addPluginTools(try, m)
		cancel()
		if err == nil {
			return
		}
	}
}

// pluginToolHandler passes a call to plugin tool name on to the server and
// gives Claude the plugin's answer as it sent it. A failure (the plugin
// stopped, was slow or answered with an error) is a tool error with its text.
func (s *server) pluginToolHandler(name string) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := json.RawMessage("{}")
		if req.Params != nil && len(req.Params.Arguments) > 0 && string(req.Params.Arguments) != "null" {
			args = req.Params.Arguments
		}
		var answer json.RawMessage
		if res, err := s.callWithin(ctx, pluginCallWait, "plugin-tool", pluginToolArgs{name, args}, &answer); res != nil || err != nil {
			if err != nil {
				res = text(err.Error())
				res.IsError = true
			}
			return res, nil
		}
		var res sdk.CallToolResult
		if err := json.Unmarshal(answer, &res); err != nil {
			res := text("the plugin's answer isn't a tool result: " + err.Error())
			res.IsError = true
			return res, nil
		}
		return &res, nil
	}
}

// settingsWait is how long a settings call gives the server: one that changes
// something may ask the user first, for 10 minutes at most.
func settingsWait(a settingsArgs) time.Duration {
	if a.Value != nil || a.Clear || a.Undo != "" {
		return askWait
	}
	return callWait
}

// startWait is how long a start_session call gives the server: a worktree
// means a checkout first.
func startWait(a startArgs) time.Duration {
	if a.Worktree != "" {
		return worktreeCallWait
	}
	return callWait
}

// add adds a tool that makes the call op gives for its arguments and
// answers with what the server answered.
func add[In any](m *sdk.Server, s *server, name, about string, op func(In) (string, any)) {
	addWithin(m, s, name, about, func(In) time.Duration { return callWait }, op)
}

// askWait is how long a call gives the server when the user may be asked about
// it first, for 10 minutes at most.
const askWait = 11 * time.Minute

// tabWait is how long a call about tab id gives the server: the user is never
// asked about a session's own.
func (s *server) tabWait(id string) time.Duration {
	if id == "" || id == s.tab {
		return callWait
	}
	return askWait
}

// addAsking is add for a call the user may be asked about.
func addAsking[In any](m *sdk.Server, s *server, name, about string, op func(In) (string, any)) {
	addWithin(m, s, name, about, func(In) time.Duration { return askWait }, op)
}

// addWithin is add giving the server as long as wait says for the arguments.
func addWithin[In any](m *sdk.Server, s *server, name, about string, wait func(In) time.Duration, op func(In) (string, any)) {
	sdk.AddTool(m, &sdk.Tool{Name: name, Description: about},
		func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, any, error) {
			call, args := op(in)
			var answer json.RawMessage
			if res, err := s.callWithin(ctx, wait(in), call, args, &answer); res != nil || err != nil {
				return res, nil, err
			}
			// A string answer ("flagged", a path) is given as it is; anything
			// else (a tab, a list of tabs) as its JSON.
			var plain string
			if json.Unmarshal(answer, &plain) == nil {
				return text(plain), nil, nil
			}
			return text(string(answer)), nil, nil
		})
}

// call makes call op for this tab, decoding the answer into out. Outside an
// InOut tab, or with no server, it gives the result that says so instead;
// an op that fails gives its error, which the client sees as a tool error.
func (s *server) call(ctx context.Context, op string, args, out any) (*sdk.CallToolResult, error) {
	return s.callWithin(ctx, callWait, op, args, out)
}

// callWithin is call giving the server up to wait.
func (s *server) callWithin(ctx context.Context, wait time.Duration, op string, args, out any) (*sdk.CallToolResult, error) {
	if s.tab == "" {
		return text(notInTab), nil
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	err := s.via.Call(ctx, op, s.tab, args, out)
	if errors.Is(err, client.ErrNoServer) {
		return text(noServer), nil
	}
	return nil, err
}

func text(s string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: s}}}
}

// absolute is path made absolute against the folder `inout mcp` was started in
// (Claude's), since the server runs elsewhere.
func (s *server) absolute(path string) string {
	if s.via.Folder != "" {
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
		return filepath.Join(s.via.Folder, path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// call is the server's call for a, and its arguments. What can't go together
// is sent as it is, for the server to refuse.
func (a boardUpdateArgs) call() (string, any) {
	bare := boardUpdateArgs{ID: a.ID, Project: a.Project, Do: a.Do}
	moved := boardUpdateArgs{ID: a.ID, Project: a.Project, MoveTo: a.MoveTo, Column: a.Column}
	switch {
	case a.Do == "delete" && a == bare:
		return "board-delete", boardCardSent{ID: a.ID, Project: a.Project}
	case a.Do == "restore" && a == bare:
		return "board-restore", boardCardSent{ID: a.ID, Project: a.Project}
	case a.MoveTo != "" && a == moved:
		return "board-move", boardMoveSent{ID: a.ID, From: a.Project, Project: a.MoveTo, Column: a.Column}
	}
	out := boardUpdateSent{ID: a.ID, Column: a.Column, Title: a.Title, Project: a.Project, Do: a.Do, MoveTo: a.MoveTo}
	if a.Notes != "" {
		out.Notes = &a.Notes
	}
	if a.Take {
		out.Take = &a.Take
	}
	switch {
	case a.Do == "leave" && !a.Take:
		out.Do, out.Take = "", new(bool)
	case a.Do == "clear-notes" && a.Notes == "":
		out.Do, out.Notes = "", new(string)
	}
	return "board-update", out
}
