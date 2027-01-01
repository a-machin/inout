# Commands

What you can run in a shell, and what InOut gives Claude.

## Commands

The ones you'd run yourself. `inout help <command>` has each one's flags. What Claude runs is in Commands for Claude.

| Command | What it does |
| --- | --- |
| `inout` | Opens the window |
| `inout restart` | Swaps a running server for the installed build. Tabs carry on |
| `inout version` | Prints the version |
| `inout keys` | Shows what key names the terminal sends for each key you press, which is useful for `keys` in settings |
| `inout config save`, `load`, `undo` | Move your setup to another computer (see [Moving a setup to another computer](settings.md#moving-a-setup-to-another-computer)) |
| `inout project export` | Write a project to a plain folder (see [Carrying a project out](projects.md#carrying-a-project-out)) |
| `inout usage` | Run from your Claude Code status line script, so InOut knows how much of your week is gone (see [A usage budget](sessions.md#a-usage-budget)) |
| `inout setup` | Sets up Claude Code, or says which other agents it found, and on Linux emoji and copying. `--uninstall` takes Claude Code's part out and says how to remove the rest, and `--undo-emoji-font` the emoji one. `inout install-claude` is another name for it |
| `inout update` | Installs a new release. `--check` only looks, and `--undo` goes back to the build before |
| `inout plugin install`, `list`, `remove`, `off`, `on`, `doctor` | Manage plugins (see [Using plugins](using-plugins.md)) |
| `inout perf` | Says when InOut was slow, and why (see [When it's slow](troubleshooting.md)) |
| `inout improve` | Keeps the history of your instruction files and handles the weekly suggestions: `commit`, `diff`, `apply`, `digest`, `run`, `ready` and `status` |
| `inout help` | Lists every command, or one command's flags |

## Commands for Claude

These are what Claude runs from inside a tab. None of them starts a server. Outside an InOut tab, or with nothing answering, the commands say so and exit 1, and the MCP tools say so in their answer. A mistake in how a command is run (an unknown flag, say) prints that command's usage and exits 2.

| Command | What it does |
| --- | --- |
| `inout help [<command>]` | Lists every command, or shows one command's flags and an example (`inout <command> --help` does the same) |
| `inout look "<line>"` | Lights the tab up purple with that line; `inout look --clear` puts it out |
| `inout report working\|needs_you\|done\|error\|paused\|idle ["<message>"] [--session <id>]` | For agents other than Claude: says what the one in this tab is doing, so it shows in the lists (see [docs/agents.md](agents.md#saying-what-its-doing)) |
| `inout commands list`, `inout commands save --name <name> "<command>"` | Lists the project's saved commands, or saves one (see [Saved commands](copying.md#saved-commands)). `--replace` changes the one with that name. |
| `inout tour set '<stops as JSON>'` | How a session gives you [a tour of its change](sessions.md#a-tour-of-a-change) when you've asked for one. InOut refuses one with a line that isn't in its file |
| `inout goes start --name <name> --way <way> --way <way> --size small\|large "<the job>"` | Starts two to four sessions on one job, each going about it differently, once you've said yes (see [Several goes at one job](sessions.md#several-goes-at-one-job)). `inout goes list` says how they're getting on and which you picked |
| `inout wait main\|session\|check\|time ... --for <how long>` | Has InOut wake this session when something happens (see [Waiting for a thing](sessions.md#waiting-for-a-thing)). `inout wait list` and `inout wait end [<id>]` go with it |
| `inout dev [start\|restart\|stop\|add\|remove] [<name>]` | The project's dev servers: lists them, or gives the one that's running and starts it when there is none (see [Dev servers](sessions.md#dev-servers)) |
| `inout offer <file> [--line N]` | Offers the file and prints what you picked (`viewed`, `edited`, `copied`, `not opened`, or `still waiting` after 10 s) |
| `inout tab new [--under] [--claude <prompt>] [--agent <id>] [--model <name>] [--prompt <text>] [--label <name>] [--cwd <dir>] [--group <name>]` | Opens a tab after this one (or under it with `--under`) without moving your focus, and prints its id. `--agent` starts another agent in it, such as `codex` (see [docs/agents.md](agents.md)) |
| `inout tab closed [--all]` | Lists the tabs that closed lately, with when and why. `--all` lists every one in the longer record, with its id |
| `inout tab reopen [<n or id>]` | Reopens one: the last, or the one with that number or id |
| `inout goto <id>` | Takes the window you last typed in to that tab. An agent's waits for what you're typing, as `inout act` does |
| `inout act [<action>]` | Runs one of InOut's own actions by name, as an agent does when you ask it to: `inout act split-pane 4 --beside 2`, `inout act resize-pane 4 --side wider`, `inout act fold kitchen-timer`, `inout act board`. On its own it lists them. One that takes you somewhere waits while you're typing, and for a line you've left half typed or a question that's up where your keys are, so that the rest doesn't go to another session. After six seconds the bottom bar offers it on `ctrl+shift+g` instead ([Sessions](sessions.md)), unless it's one like "previous session", which the agent is told to try again. The answer says how to undo it, and `main-agent-acts.jsonl` in the state folder keeps who did what |
| `inout settings [--project <project>] [<name> [<value>]]` | Lists InOut's settings or a project's, or changes one as an agent does when you ask it to: `inout settings theme nord`, `inout settings --project this about "Rings when the eggs are done."`. `--clear` takes one out so its default counts, `--if-empty` leaves one a project has, `--changes` lists the last changes, and `--undo <id>` puts one back (see [Asking an agent to change a setting](settings.md#asking-an-agent-to-change-a-setting)) |
| `inout notes-path` | Prints this tab's notes file (under `tab-notes/` in the state folder), making it if needed |
| `inout mcp` | The same as an MCP server, for Claude Code |

`inout mcp` gives Claude the tools below rather than commands to remember. It also tells Claude how to keep its tabs tidy: group related tabs, name its tab from the work, close what it opened once done, and never switch your window unless you asked.

Which tabs a session may touch:

- `read_tab` reads any tab in the same project or the same repo.
- `send_to_tab`, `update_tab` and `close_tab` only touch tabs the session opened, sessions it started included. `update_tab` works on its own tab too.
- `send_to_tab` can also press keys, but only in a shell tab that same session opened, main agents included, and only to vi, vim, nvim, nano, less, man and the Python and Node prompts. Ctrl+C goes to other programs too. It presses none when an agent, InOut, tmux, ssh or Docker runs in the tab, or once you've pressed a key, pasted or clicked there yourself, until the session runs something else at the shell's prompt. At a prompt, a password or a question it only presses Ctrl+C.
- Text `send_to_tab` types is refused at a password. It's refused at a yes or no too, unless the session's own last command there started the program that asks and you haven't touched the tab since.
- `sessions_find`, `session_open` and `notifications_list` go by the same sessions `read_tab` can read. They give short extracts with passwords and tokens taken out, never a whole record.
- The harness and main agents can use any tab, but the rules on pressing keys and on passwords and questions hold for them too: see [What main agents can do to your tabs](#what-main-agents-can-do-to-your-tabs).

| Tool | Who | What it does |
| --- | --- | --- |
| `whoami` | anyone | Its own tab, project, role and key, and which project is the repo's home and its main agent |
| `list_tabs` | anyone | The project's tabs and any the session opened, each with its project, role and key. With `all: true`, and always at the top level, every tab in every project |
| `flag` | anyone | Lights its tab up purple with a line on what it needs from you |
| `session_notes` | anyone | Adds notes to its Session block |
| `loose_ends` | anyone | Records what it left undone in work it finished ([loose ends](sessions.md#loose-ends)) |
| `offer_file` | anyone | Offers you a file to view, edit or copy the path of |
| `new_tab`, `update_tab`, `close_tab` | anyone | Opens a tab, changes one's name, group or place, or closes one |
| `read_tab`, `send_to_tab` | anyone | Reads a tab's screen, or types or presses keys in it |
| `sessions_find` | anyone | Finds a session, open or closed long ago, by what was said in it or by its name |
| `session_open` | anyone | Opens one of those again in a tab, when you ask |
| `notifications_list` | anyone | Reads your notifications |
| `agents_list` | anyone | The agents a session can be started on, with their models |
| `pins` | anyone; harness and main agents for any tab | Lists, adds, opens, removes and restores a tab's pins |
| `goto_tab` | anyone | Takes your window to a tab, when you ask, once you aren't in the middle of typing |
| `run_action` | anyone | Runs one of InOut's own actions, or a plugin's command, by name, when you ask, as `inout act` does |
| `notes_path` | anyone | The path of its tab's notes file |
| `start_session` | anyone | Starts a session in a role under the caller, on Claude or another agent, in its project, with a first prompt, key and title, in a folder or a new git worktree |
| `forum_post`, `forum_read` | anyone | Posts to the project's forum, or to another project's when it's named, which goes to that project's main agent. A post has a one-line `summary` for you, and `needsUser` when you have something to do. `corrects` and `wrong` put right an earlier post of its own (see Corrections under The forum). `later` names those in `affects` with nothing to do about it now: they aren't woken, and get it at their next turn, or after 45 minutes without one (on low token use, only at their next turn). Reads all of it, the posts after one, those affecting a key, or one conversation by a post's `id`. In a long answer the older posts are a line each, for the newest 100 of them, and a note says how many more there are and how to read them (`before` a post) |
| `board_add`, `board_list`, `board_update` | anyone in a project; harness, by naming one | Adds, lists and changes cards on the repo's board: move, edit, take, leave, clear notes. An archived project's cards can be listed. Deleting a card, bringing one back for 30 days (yours too) and moving one to another project are for the harness and main agents, or the session that added it |
| `project_path` | anyone in a project | The project's folder |
| `project_grow` | a one-session project's session | Puts a main agent in the planner role above it, once you've said yes |
| `project_status` | harness, main agent | A project's tabs in tree order with each one's key, title, role and state, and whether each session is finished, what's left in it if not, and the memory closing it frees; a repo's main agent gets the repo's other projects too |
| `project_set_repo` | harness, main agent; anyone else once you say yes | Sets which repo a project is under in the projects list, when you say which |
| `settings` | any session for InOut's own and its own project's; harness, main agents for any project's; the rest may read those, and you're asked before they change one | Lists settings, sets one or takes it out, lists the last changes and undoes one. A few ask you first (see [Asking an agent to change a setting](settings.md#asking-an-agent-to-change-a-setting)) |
| `themes` | anyone | Lists themes, makes one, changes, renames or deletes one of yours, and undoes any of that |
| `repo_memory` | anyone in a project in the repo | What the repo's main agent keeps about it, to read |
| `repo_home_create` | harness; anyone else once you say yes | Gives a repo a home project with a main agent |
| `projects_list` | anyone | Lists every project, with what each is about |
| `project_create` | harness, main agents; anyone else once you say yes | Makes a project, with what it's about, and starts its first session |
| `project_close`, `project_restore` | harness, main agents; anyone else once you say yes | Archives a project, closing its tabs, or brings an archived one back |
| `move_tab` | harness, main agents; anyone else once you say yes | Moves a tab, and those under it, to a project or the top level |
| `roles_list` | anyone | Lists roles |
| `role_write` | harness; anyone else once you say yes | Writes a new role |
| `harness_history` | harness | Searches its earlier conversations |
| `open_side_view`, `close_side_view` | anyone in a tab the sessions list has | Opens a read-only view beside the session from some text or a file (up to 256 KB), or replaces the one there; closes it |

### Which tab a program is in

A program says which tab it's in with `INOUT_TAB_ID`, which it could set to any tab's. So InOut checks each call against the program that made it, and a session can't pass itself off as another. One that runs in another tab is refused.

What a session's command leaves running is still the session's once the command's shell has gone, as long as InOut saw that shell while it ran. It looks every two seconds, so it misses one that a quick command such as `make serve &` starts and leaves, and it forgets them when it restarts.

Sometimes InOut can't tell, as with a Claude inside tmux or `screen`, which run their programs apart from the tab. What such a program only reports, such as how its tests went or what its Claude is doing, is left out and noted in the server's log, and you aren't asked about it. When it wants something, such as to read the forum, InOut asks you, once for each program: "Let a program act as Till?". The question says what it wants, what a yes and a no do, and to say no if you don't know, and `v` shows which program it is. Until you say yes it's refused. A Claude is told so as it starts, and that using one of InOut's tools has you asked. After a yes it works as it would in the tab: its state shows, and your answers and forum posts reach it. That lasts until the program ends, through a restart of InOut too. A no lasts as long.

If you or a script run a second InOut, say to try a build, a command goes to the InOut whose tab it runs in, as `INOUT_SOCKET` says. When `HOME`, `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` points at a different one, the command is refused and says which is which, so nothing meant for the second is done in the first. Claude's hooks still go to the tab's, so a Claude you run with another `HOME` keeps its state in the list. To use the second, clear `INOUT_SOCKET` and `INOUT_TAB_ID`. In this repo, `scripts/throwaway` starts one with folders of its own and stops only what it started.

A plugin's own program isn't in any tab. InOut started it, so it doesn't ask you which tab it's in. A plugin allowed to read your tabs can list your projects, and it can't do anything as one of your tabs, or as you: a command such as `inout plugin remove` is refused when a plugin runs it. So is one InOut can't trace to a program while plugins are running.

`inout tab closed` and `inout tab reopen` go by the same check. In a shell of yours they cover every tab that closed, as they do for the harness and main agents. For any other session they cover the tabs it opened and those of its own project or repo.

### What main agents can do to your tabs

The main harness and every main agent (a project's, a repo's or a standing project's) can read, type into, close, move, rename and flag any tab, in any project and at the top level, shells included. So "restart the stalled sessions" or "close the finished ones" works whoever opened them. Every other session, and a Claude in a float, only touches tabs it opened, or asks you first.

### What any other session asks you first

You needn't go to a main agent to have something done. Ask whichever session you're in to make, archive or restore a project, set its repo or settings, give a repo a main agent, add a role, start a project's main agent, or move, rename, close or flag a tab it didn't open. InOut puts the question up in its window, such as "Archive the project Kitchen timer?" with the sessions that would close, and nothing happens until you press `y`. What wouldn't work anyway is refused without asking you, and so is everything while no InOut window is open. Typing into a tab it didn't open stays with main agents.

Press `g`, or click it, to go to the session that asked before you answer. If you're on that session already, `g` takes the question away so you can read it first. That answers nothing: the question waits up to an hour more, or until the command that asked is stopped, and the session shows as needing you in the lists, with what's asked. It comes up again there when you press `ctrl+shift+g`, as the bottom bar says, or when you go to another session and come back. Other questions wait for a minute while you read. When that session has closed the question says so and there's no `g`. The questions you bring up yourself about another tab, such as closing it, have `g` too, and going there drops them. A question you don't answer goes after ten minutes, and the session is told that nobody answered.

Only you can answer those questions, so what counts as your window goes by where it was opened:

| Where `inout` is run | What it opens |
|---|---|
| Outside InOut: any terminal, tmux, or over ssh | Your window, which does everything |
| In a shell tab you opened and typed in | A window that only shows things. It can go between tabs and read them. It can't type in one, answer a question, close a tab or change a setting, as InOut can't tell it from something an agent left running there. Use the window that tab is in |
| In a session's tab, a shell a session opened or last typed in, or a plugin's page or panel | Nothing. It says why |
| From something a tab left running after it closed | Nothing, whoever opened the tab |

A terminal app started from one of InOut's tabs can count as being in that tab. `inout restart` and `inout update` work from any of them once you've said yes.

This guards against a mistake, or an agent that has been misled. It isn't a wall. An agent that can run commands runs as you, so a program that cuts itself off from its tab looks like one of your own.

Updating a tab or all of them, having every working session [finish up and stop](sessions.md#finish-up-and-stop) or letting them carry on, and carrying on the sessions a failed sign-in or a usage limit stopped, are asked about whoever wants them, main agents and the harness included. Carrying on after a sign-in or a limit leaves out sessions in a project that you or its budget asked to stop. Letting everyone carry on, which you're asked about too, starts those that had been told to finish up.

### Words that don't show

Some characters don't show on a screen, nor do words inside a terminal code, and an agent reads them all the same. So InOut takes them out of what others wrote before it gives it to a session or shows it to you: posts, cards, notes, a wait's answer, what one session sends another, and what its tools and plugins say. Where it did, the text says so, such as "(3 hidden characters taken out)". What's stored isn't changed. In the notes tab, which is for editing them, each one has a � in its place.

Joined emoji, flags, and the joiners that Persian, Hindi and other scripts are written with stay. Your own words are never changed: what you type or paste, your posts, your cards until someone edits them, and a question you type into a plugin's box.

Where taking something out would change what it does, InOut refuses it or leaves it and says so. Text one session sends to another tab is refused, and so are a command an agent or plugin runs, a role or a standing project's prompt an agent writes, and a plugin's tool with hidden characters in the names it takes. A folder's path in an answer is left as it is, with a warning beside it.

### How main agents do it

- **Your answers stay yours.** No session types into a tab with a permission prompt or a question up. In a tab it didn't open, a main agent doesn't type while you have something half typed either, or while the shell is running a program, which may be asking something. The tool says which it was. The forum, board, notes, plugins' panels and plugins' own tabs, such as Weekly suggestions, are never typed into.
- **Closing** works on any tab but the agent's own, working ones included. One with something half typed, or a question up, is only closed when the agent passes a short quote of what you said to allow it. A closed tab is in Closed tabs, and `ctrl+shift+t` reopens it: a Claude in its conversation, anything else as a fresh shell in its folder. A float, and the forum, board and notes, aren't in the list (the last three open again from their own keys with everything in them).
- **Projects** too: any of them can make, archive or restore one when you ask, so you needn't go to the main harness for it. Archiving refuses while a session there is working or needs you, and with something half typed in another tab there until you've said it's fine. When an agent only closes a project's main agent, the project stays open, and InOut asks before starting that agent again.
- **There's a log.** `main-agent-acts.jsonl` in the state folder has a line for each thing a main agent did to a tab it didn't open, or to a project: when, who, what and which one, never what was typed. The Session block shows the last one after the session's state or context ("InOut typed 14:02") when there's room.

The harness, planners, repos' main agents and standing projects' main agents direct work and never do it. They read anything, brief sessions, check what comes back and keep their own notes, plans and board. Edits, commits, merges, builds and tests go to a session under them, and several small jobs can share one. They close the sessions they started once those have finished: merged or handed on, with nothing running, half typed, uncommitted or needing you. InOut tells them this each time they start or compact, so it holds even if your own role files are older. It goes by the main agent's role (`harness`, `planner`, `repo` or `standing`), so one you gave another role isn't told. A one-session project's session does its own work, so it isn't told to direct.

InOut knows a main agent by its own record of the tab, and checks that the call came from a program running in that tab. A session can't become one by renaming itself.

`inout setup` adds `inout hook` to Claude Code's user settings (`~/.claude/settings.json`), leaving any other hooks where they are, and registers `inout mcp` as the `inout` MCP server. Run it again after moving `inout` and it replaces its own entries with the new path. `--uninstall` takes both out. It rewrites the settings file, so don't run it while Claude Code is changing its own settings.
