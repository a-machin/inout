# Main agents work with any tab

The user, 23 Dec: "all main agents don't have restrictions on the tabs they can affect". Until now a session could only type into, close or change a tab it opened itself, so a main agent asked to restart stalled sessions or close finished ones couldn't.

This replaces the narrower harness-only design of 18 December.

## Who

The main harness, and each project's main agent: an ordinary project's, a repo's and a standing project's. `mainAgent` in `internal/server/scope.go` decides it from the server's own record of the tab: the harness's role, or key `main` in a project whose first tab with that key is this one. A float is never one, even over a main agent's tab. Every other session keeps the old rule.

A role or key can be set by: opening the harness (InOut only), `project_create`, `repo_home_create` and standing projects (harness or InOut only), `project_grow` (the project's main agent), `move_tab`, `start_session` (refuses key `main` and the harness's role), and reopening a closed tab (which drops key `main` if the project has another). Names, titles and groups don't count.

The caller's tab id comes from `INOUT_TAB_ID`, which any program can set. So when a call says it is from a main agent, the server asks the system which process is on the other end of the socket, and refuses unless that process runs under that tab's own program. This stops a session passing itself off as a main agent. It isn't a wall against a program running as the user that sets out to do harm: one can still speak to the socket as a window does. A main agent's own program that has been cut loose from its tab (`nohup`, tmux) is refused too.

## What

| | A tab it opened (any session) | Any other tab (main agents) |
| --- | --- | --- |
| Read | yes | yes |
| Rename, group, place, flag, move to a project | as before | yes |
| Type | yes, unless a prompt or question is up | only at a Claude's or a shell's prompt with nothing half typed |
| Close | yes | yes; with something half typed, or a prompt or question up, it needs `confirmed` |

- Nobody types at another session's prompt or question. For a tab the caller opened this is new.
- A question counts as up when Claude Code said so, or when its prompt box is away and a choice is picked on the screen. The screen is needed because any key, an arrow included, or another tool finishing makes InOut count the question as answered.
- In a tab it didn't open, a main agent types to a Claude only when the prompt box is on the screen and empty. The hint Claude Code draws there, or the next prompt it suggests, is faint, so it doesn't count. Something typed and deleted again doesn't either: two seconds after the last key the box is believed over the mark InOut keeps, if Claude Code has drawn anything since. If a later Claude Code draws its box another way, main agents are refused rather than let through.
- A shell running a program is refused: it may be asking something, and InOut can't tell. So is one waiting for the rest of a command (`dquote>`) or asking a question of its own. That goes by the look of the cursor's row, so a shell whose own prompt is a bare `>` or ends in `?` is refused, and an unusual continuation prompt or a `read -p "Name: "` gets through.
- The forum, board, notes and plugins' panels are never typed into by a session. What's typed in the forum is posted as the user.
- The check runs in the tab's input queue, after every key typed before it.
- A session never closes or types into its own tab.
- `project_close` also refuses while a session in it has something half typed, unless it is given `confirmed`.
- A tab with the main agent's own tab under it isn't moved, as that would move the agent.
- `confirmed` is a short quote of what the user said. It's kept in the log.

## The log

`main-agent-acts.jsonl` in the state folder has a line for each thing a main agent does to a tab it didn't open: when, who, what, which tab. Never the text typed. Reading isn't logged. The tab keeps the last one, and the Session block shows it at the end of the state line when there's room.

## Telling main agents

The MCP server's instructions give every session the rule for ordinary ones. As a main agent starts, and after a compact, InOut's start hook adds a short paragraph saying that rule isn't theirs. Only main agents get it. It isn't in the MCP instructions because Claude Code cuts those when they're long.
