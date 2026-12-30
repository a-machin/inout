# InOut roadmap

This document lists what InOut will do and in which stage, from the first usable terminal through to A switching over from the floatterm and what comes after. The design (`docs/superpowers/specs/2026-12-02-inout-design.md`) says why and how; this is the order. Each stage ends with something A can use day to day.

The look for every stage is mocked up on the canvas at https://claude.ai/artifact/UdhShd3SY9D2d6bo4HipVV.

Items marked *(new)* weren't in the floatterm. They were added on 3 December 2026, from the UI ideas page (https://claude.ai/artifact/ASRuixBpRhsEcvaWFGCbzo).

## Where things are (23 December)

Checked against the code on 23 December. The stages below keep what was planned and when, with a note where it was built differently. The README says how each thing works now.

Every stage is built except what's under Still to do. The redesign (specs `2026-12-15-rd-*` and `2026-12-22-rd-*`) then changed the layout, so some of what the stages describe looks different today:

| The stages say | Now |
| --- | --- |
| The tab bar, with its popup, width setting and rail mode | Two columns: Everything and Projects, then the project's sessions with the Session block under them. A narrow window shows less (a strip, a rail of 4 columns, or the terminal alone). `tabBarWidth` has gone |
| The home page | Column 1 for projects, and the session overview (prefix then `w`), a full page with a card for every session |
| A floating terminal per tab, then a floating space | Two floats: the project's (`ctrl+\`) and the global one (`ctrl+\|`), each with its own tabs and shells |
| The thin top bar with counts | One row along the top, in a window of 28 rows or more (`topBar` in settings): Overview, Catch me up, the palette, what's working, notifications and Help. What's waiting is at the bottom right, with plugins' counts |
| Toasts at the top centre | Top right of the terminal |
| The notification list | The Notifications tab of the global float (still the prefix then `N`) |
| Help docked down the right | Help is only a pop-up |
| Notes per tab | Notes per project, in InOut's own editor, as a tab of the project float |
| Claude's record as a tab in the floating space | `ctrl+shift+o` opens it over the terminal, and the Session block shows the short version |
| Tab history of 50 | 200, and `tab-record.jsonl` keeps every closed tab for at least 90 days |

Built since, and not in any stage below:

- The board: one for each repo, with a lane for each project.
- The session timeline (prefix then `Y`) and a project's changes (prefix then `V`).
- Side views, for a plan or a diagram an agent wants to show beside its session.
- Search over projects, sessions, forum posts and records (`/` in columns 1 and 2).
- A main agent for each repo, with its own memory, and standing projects that never archive.
- Weekly suggestions for the instruction files (prefix then `I`).
- Going back to the last project (prefix then `shift+tab`).
- Improving a prompt while you write it: a rough draft rewritten into a full brief (prefix then `W`).
- Finding a session from the palette by what was said in it, open or closed, with `alt+t` for open tabs and `alt+s` for closed sessions.
- Typing goes only where Ash is looking: keys typed as the window changes under them are held, not sent to the wrong program.
- Other agents beside Claude, such as Codex, each described by a small file ([docs/agents.md](agents.md)).
- An agent doing things in InOut by name when asked, such as splitting two tabs or folding a repo (`inout act`, and the `run_action` tool).
- Moving your settings, themes, agents and roles to another computer as one file (`inout config`).
- A log of InOut's slow moments, and what they're put down to (`inout perf`).
- Focus mode, which shows one project alone.
- Finishing up and stopping every session, carrying on at a set time, and a usage budget for a project.
- Closing questions, and `inout wait` for a session that needs something to happen first.
- Copying a link, file or command by letter (prefix then `h`).
- Sessions grouped by how far their work has got.
- Themes, and one setting for what InOut may use of your Claude plan.
- Claude sessions going to sleep once they have been idle for the hours you set, and waking when you go back to them. It is off until you set it.
- InOut asks in its own window before a plugin is installed or the weekly suggestions are applied, so an agent can't say yes for you.

Still to do:

- The first release. There's no version tag yet, so nothing updates itself. The checks on the Linux home PC are listed under Setup, updates and Linux.
- The palette finding actions by other words ("kill" for Close tab), and listing only the actions that apply.
- Putting a session under another by hand. Today a session goes under the one that started it.
- A session's role and its whole running command. The tab popup had them, and the columns that replaced it don't.
- A quick question offering a closed session to go to. It can take you to an open tab.
- An InOut skill for Claude in place of the floatterm one.
- From the floatterm: the tab bar along the top of the window, and a size setting for the floats.

## Stage 1: A terminal worth living in

Plan: `docs/superpowers/plans/2026-12-02-stage-1-terminal.md`.

- Holder per tab, server, app and socket. Tabs keep running through closing the app, a new build or a server crash, and come back after a Mac restart.
- Keys reach programs correctly (Shift+Enter, Ctrl+Shift combos).
- Scrollback with the wheel, copy mode, copying with wrapped lines joined.
- The vertical tab bar. New, next, previous, go to, move, close and rename tab.
- Direct keys plus a prefix key. *(new)* After the prefix, a key popup appears in a corner if you pause, with nothing dimmed behind it.
- *(new)* Vim mode, on by default. Every list and mode (tab bar, palette, copy mode, popups) moves the same way: arrows, Enter and Esc always work, and with vim mode on `hjkl`, `gg`/`G`, `Ctrl+u`/`Ctrl+d`, `/` and `n`/`N` work too, with `:` opening the palette as a command line. Keys typed into a tab always go to its program, so vim mode never takes a key from Claude or nvim.
- Relative line numbers down the left of the terminal, numbering the shell's lines and nothing else on screen, in copy mode and while scrolled back (a setting shows them always), and copy mode with the usual vim selections and counts (`v`, `V`, `Ctrl+v`, `yy`, `yiw`, `5k`).
- *(new)* Vim editing in every text box InOut draws (the palette, renaming).
- *(new)* A command palette over open tabs and every action, with each action's key shown beside it. Closed sessions, transcript search and decisions join it in stage 3.
- *(new)* A colour per project. Tabs in the same git root share a colour, kept once picked, shown on the tab's edge in the bar and on the terminal's border.
- *(new)* A floating terminal per tab on `Ctrl+\` for quick commands. It opens in the tab's folder, has its own row of tabs to switch between the other tabs' floating terminals, and follows you when you change tab. (The redesign made it one floating space for the whole window.)
- *(new)* Rail mode (the tab bar shrinks to a column of state symbols) and zoom (only the terminal shows).
- Settings file. The real look, from the canvas.
- Option/Cmd+arrow and Home/End at a shell prompt move by word and to the start or end of the line, as they did in the floatterm. (Check first what Warp already sends zsh through InOut.)

## Stage 2: Claude-aware

- `inout hook` and Claude's state per tab (needs you, working, done). The notification when one starts waiting, and opening InOut on the tab that needs you.
- `inout look`, `inout offer` (pop-up with view, edit, copy path, don't open) and Found. `inout tab new`, `inout goto`. Emoji per tab.
- *(new)* `inout mcp`: an MCP server so Claude in a tab can see which tab it is, list tabs, flag itself, offer files, open and switch tabs, rename itself, read another tab's screen and type into it, and find its notes. Each tab's program already knows its tab from `INOUT_TAB_ID` from stage 1.
- *(new)* Claude keeps its own tabs tidy, through what `inout mcp` tells it. It runs its own commands inside itself and opens a tab only for something that needs you (a login, a password prompt), offering you the tab rather than switching. `new_tab` takes a group name (made if new, joined if it exists) and `update_tab` changes a tab's name, group or position. It names its tab from its work and renames only when that changes, closes what it opened when done, and never touches tabs it didn't open.
- *(new)* Live Claude rows in the tab bar: how long it's been working, the last thing it did, and how full its context window is.
- *(new)* "Go to what needs me" (`Ctrl+Shift+g`, or the prefix then `g`): jumps to the tab that's been waiting longest. The strip shows how many are waiting.
- *(new)* Toasts: a tab you're not on that asks something or finishes shows a small card at the top centre for a few seconds. Nothing dims and it has no key of its own.
- *(new)* Jump between your own messages in a Claude tab's scrollback (`[` and `]`), with a mark at each one. Positions are recorded when Claude's "you sent a prompt" hook fires.
- *(new)* Motion, kept small: the tab bar slides into rail mode, popups ease in, a tab that just finished brightens once. Off when reduce motion is set.
- *(new)* Help as a pop-up (`Ctrl+b` then `?`, or Help in the palette). `d` docks it down the right of the screen, and InOut remembers that across restarts.
- *(new)* Mouse: click a tab to go to it, drag tabs to reorder them, click rows in popups. Dragging a tab onto a group heading comes in stage 3, and dragging onto the screen to split stays with split panes after the switch over.
- Dimming behind popups that need an answer (the palette, offer, confirmations, later quick questions). Never behind the key popup or toasts.

## Plugins (between stages 2 and 3)

Done, on main on 4 December. Plan: `docs/superpowers/plans/2026-12-04-plugins.md`. Plugin authors read `docs/plugins.md`.

A decided on 3 December that the plugin system comes before stage 3, so decisions, notes and quick questions are built as plugins once rather than moved out later. It starts with research into how VS Code, Zed, WezTerm and Neovim do plugins.

- *(new)* InOut Term is highly pluggable: plugins can add their own panes, tab-bar rows, palette entries, keys, popups and Claude tools (through `inout mcp`), and react to tab and Claude events, without changing InOut itself. Built-in features that could be plugins (quick questions, notes, the message board) are written against the same plugin interface where it's ready. Each plugin is described by a manifest file (its name, version, the InOut versions it works with, what it adds and what it needs access to), and the plugin system follows common practice from editors and terminals that already do this well (VS Code, Zed, WezTerm, Neovim): plugins run in their own process, ask for what they need up front, and a broken plugin can't take InOut down.
- Added on 4 December, built with the plugin system's toasts and popups:
  - Toasts sit at the top centre of the screen and don't interrupt: no key to press, they just go after a few seconds.
  - A notification centre: prefix then `N` drops a list down from the top centre with every toast, flag and "needs you" from any tab, newest first. Scroll through it, press Enter to go to the tab one was about, and see older ones further down.
  - Every y/n question (reload tab, reload all, quit all) is a popup in the middle of the screen with the screen dimmed behind it, not a line at the bottom.
  - A Claude in a reloaded tab is told it was reloaded and to carry on, and what InOut is.
- *(new)* The decisions mod moves into InOut Term as its first plugin. Built, in its own repo (`inout-term-plugin-agent-decisions`): a strip under the session, and a Decisions tab in the global float with Waiting, Big picture and Dashboard. A decided on 4 December to build the InOut-wide version first (the decisions parts of Projects and the harness below: every session's decisions in one place, notification rows, the threshold, Claude's calls since you last looked), carrying over only what that needs from the mod. The mod's other screens follow later, each only if A misses it.
- Added on 4 December: `inout help` and `--help` on every command, and the note every Claude reads at start says how to open a tab, so other agents don't have to dig for `inout tab new`.

- *(new, A asked 4 December)* A thin top bar, one row, for high-level counts as icons and numbers: unseen notifications, tabs that need you, and anything a plugin adds through a new `topbar` slot (the decisions plugin's open decisions, say). Clicking one, or its key, opens it (the notification list for notifications). Built in this plugin build.

## Setup, updates and Linux (built, not released)

Part 1 is on main (4 December): `inout setup`, the updater and `scripts/release`, and the Linux versions of notifications, clipboard, Reduce motion and process names. Part 2 wires them into the server, app and commands: `docs/superpowers/plans/` has its plan.

A decided on 4 December that this comes straight after plugins and before stage 3, so InOut can go on their Linux home PC and every later stage reaches both machines.

- *(new)* One command sets InOut up on a new machine. It finds Claude Code and adds the hooks and MCP server itself (`inout setup`; `inout install-claude` is now another name for it), and fixes them if InOut has moved.
- *(new)* Release builds for macOS and Linux, and InOut updating itself: it checks for a new release, installs it, and offers to reload tabs onto it.
- *(new)* InOut runs on Linux: the macOS-only parts (notifications, clipboard, how the server is started, paths) get a Linux version, and the tests run on both.
- On Linux, the floatterm's fixes for fonts that draw emoji badly come back: "symbols" tab icons and something like `fix-emoji-font`.

Built on the `linux` branch in two parts, as the spec's Status section lists. Setup is `scripts/setup` for a new machine and `inout setup` after; updating is the server checking a minute after start and every 6 hours, or `inout update`. Linux has notifications, copying (OSC 52 when no tool is installed), the systemd scope, `"tabIcons": "symbols"`, and updates turned on once the tab-loss fix passed. Tests run on both with `make test` and `make test-linux`.

Left for A:
- `make release` (`linux` is merged into `main`). The first release is v0.1.0, and A makes it (it pushes). Nothing updates itself until a tag exists.
- Check by hand on the home PC (none of this can be tested from the Mac):
  - Shift+Enter reaches Claude as a new line, and Ctrl+Shift+n moves to the next tab, in Warp on Linux.
  - Copying in copy mode reaches the clipboard, and `inout setup` says which way it went.
  - A notification shows when a Claude tab you're not on needs you, with no window open.
  - Closing Warp completely leaves tabs running, and `systemctl --user status 'inout-server-*'` shows the scope.
  - `inout update` after a `make release` on the Mac: tabs keep running, the toast shows, reload works.
  - Emoji or symbols in the tab bar look right.

## Projects and the harness (after setup, updates and Linux; before stage 3)

Spec: `docs/superpowers/specs/2026-12-04-projects-and-harness-design.md`. Plan: `docs/superpowers/plans/2026-12-04-projects-and-harness.md`. From the AWS agent harness demo (write-up: https://claude.ai/artifact/L62LiiVMQU4DX5LgEWbqnP). A decided on 4 December (d40) that a first version comes straight after setup, updates and Linux, so stage 3's own work can run through it, and that the later steps keep getting built after it.

The first version is done, on main on 5 December. The README's Projects section says how to use it.

- *(new)* Projects (workstreams) are something you launch, and everything in InOut is scoped to the one you're in. Each has its own folder for its plan, briefs and forum, can span several repos, and archives from the home page. Groups Claude named before become projects.
- *(new)* The harness: one Claude you can talk to about any project, dropped down over any tab with the prefix then `space`. It reads what's going on everywhere through its own tools, starts work as projects with the right sessions, takes you to the right place, and starts fresh with its own memory file after it has been idle.
- *(new)* Each project has a main agent, with the project's other sessions underneath it, as deep as needed. A planned project's main agent (the `planner` role) splits the work with A and starts a session per workstream.
- *(new)* Roles: a session is started as a Claude Code agent file with the tools, MCP servers, plugins and prompt for its job. InOut ships `harness`, `planner`, `builder`, `reviewer`, `scout` and `writer`, and the harness writes new ones when none fits.
- *(new)* The forum: each project's channel for its sessions. A post reaches the sessions it affects at their next prompt or tool call, wakes one that has finished its turn, and never types into one waiting on A or showing in a window. A reads and posts in the forum tab. This brings the message board forward from after switching over.
- *(new)* A home page showing every project and session as a tree, with the highlighted row's details beside it. This brings the home screen forward from after switching over.
- *(new)* The tab bar is scoped to where you are: it shows the tree of the project you're in, not every tab. The prefix then `o` switches project, and `m` moves a tab to another one.

Second version, with the decisions plugin (A, 4 December, d40). Built, apart from a project's outcome and phase, which no screen shows. The threshold is called the project's step:

- *(new)* Decisions from every session in one place, like notifications: a new decision anywhere gets a row in the notification list. The decisions pane opens on the tab you're in, with every session's decisions one key away.
- *(new, A asked 4 December)* A threshold per project for how much an agent brings to you, set on the home page or through the harness, in four steps (d38): ask me everything; ask about what changes the outcome; ask only about what's hard to undo; Auto, which takes its own recommendation on everything except what leaves the machine (a push, a PR, a deploy, a message to people, a ticket update). However high it's set, every choice it makes is still recorded as a decision, marked as Claude's call with the option it took and why. Nothing is decided without a record.
- *(new, A asked 4 December)* A list of every decision Claude made for you since you last looked, across every project, newest first: what it chose, its reason, and the tab it came from. You can agree, or overrule one, which goes back to that session as your answer. You can also ask the harness, which picks out the ones that matter and summarises them ("while you were away the auth work chose JWTs over sessions, and the plugin build kept one panel at a time").
- The home page shows a project's outcome and phase, and a session's decisions waiting. The first version shows what's waiting on A, the main agent's now line and the forum posts, but not these.

After that:

- *(new, spec `docs/superpowers/specs/2026-12-30-three-goes-design.md`)* Several goes at one job: two to four sessions do the same job in different ways, each in its own worktree, and you compare them on one page, pick one and close the others. An agent's set always asks you first. From a card you go to a go's session, or to a shell in its folder with the command that shows what it made typed and not entered, and one key comes back (spec `2026-12-31-goes-own-screen-design.md`; built, not merged yet). Later: one message to the agent when all have finished or you've picked, and a go's own dev server from its card.
- *(new, spec `docs/superpowers/specs/2026-12-31-saved-commands-design.md`)* Saved commands: a project keeps a short list of commands with blanks for the parts that change. You find one in the palette, fill the blanks, and it's typed in a shell for you to enter, or copied. Agents in the project see the same list.
- *(new, done on 23 December, spec `docs/superpowers/specs/2026-12-23-improve-prompt-design.md`)* Improve a prompt while you write it: InOut rewrites your draft into a full brief, shown beside yours with the changes marked, and Enter takes it (A, 4 December: rewrite rather than point out gaps).
- *(new)* "Catch me up". Built for every session at once rather than one: the prefix then `y` opens a full page of what's waiting for you, what has finished since you looked and what's in progress. For one session, `space` peeks it.
- *(new)* "While you were away". Built: after three days or more away, Catch me up opens as what happened in each project, what's left and which questions still matter, from records and git alone (README, "While you were away")

## Stage 3: Finding your way around

Started early, on main on 4 December: the tab popup that spells out the bar, `c` for a tab's whole command, the floating space (per tab then, one for the window since the redesign), and pins. Tab history followed the same day, and links on 15 December. The items below say what has happened to the rest.

- *(new, A asked 4 December)* A links plugin, done on 15 December (spec `docs/superpowers/specs/2026-12-15-links-plugin-design.md`, plan `docs/superpowers/plans/2026-12-15-links-plugin.md`): prefix then `l` drops a list from the top centre, like the notification list, of every link that has appeared in the tab you're on (web links, pull requests, artifacts, file paths), newest first. Enter opens one. Pinning is quick: `p` on a highlighted link, or clicking the pin beside it, keeps it at the top of the list until you unpin it (A: "important"). Claude's record keeps its tickets and pull requests, as before. The plugin gets a tab's whole scrollback through a new server call when you open the list (and Claude's transcript in a Claude tab), as plugins still don't get a tab's output as it happens. Followed up on 18 December (spec `docs/superpowers/specs/2026-12-18-links-filter-design.md`): typing filters the list, `tab` switches between All, URLs and Files, and pin moved to `ctrl+p` since letters now type. Both are list features any plugin can switch on (`filter`, `groups`).
- *(back from the floatterm, A asked 4 December)* While you move through the tab bar, a small popup beside the highlighted tab says what it is and what you can do to it: open it, rename, put it under another tab, put a label on it, see all of Claude's summary, what it found, ask a follow-up. Everything the bar shows for that tab is spelt out there in full words, not only symbols (A, 4 December: "all information should be expanded upon in there so you can understand it"): ↻ before the number ("Running on an older InOut build. Prefix then L to reload it."), ◌ and the time ("Claude has been working on this turn for 1 hour 7 minutes"), the last action in full ("Running a shell command: go test ./..."), the percentage ("94% of Claude's context used; it will compact soon"), ✓ done ("Claude finished its turn and is waiting for you"), the group label ("In the group InOut, named by Claude"), the project colour, badges from plugins, and the folder. It moves with the highlight and closes when you leave the bar. Earlier the strip of next keys was meant to replace it; A wants it back. (Built, then replaced in the redesign by the Session block, which spells out the highlighted session.)
- *(new, A asked 4 December)* The floating terminal becomes a floating space per tab. It has its own row of tabs, all belonging to the tab it was opened from: terminals, pins and the tab's notes (A, 4 December: notes live here, not in a pane down the side; docked panes are kept for things that cover every tab, like decisions). `Ctrl+\` still opens and closes it. While it's open, `Ctrl+Shift+p`/`n` move between the floating space's own tabs and leave the main tab alone. To get to another tab's floating space you close it, switch tab and open it again. This replaces stage 1's row of every tab's floating terminal, and the floating space no longer follows you when you change tab. (The redesign changed this again: there's one floating space, shared by every tab and project.)
- *(new, A asked 4 December)* Pinning text: select some text (copy mode or dragging with the mouse) and pin it. A pin belongs to the tab it came from. A key (the prefix then `P` is my suggestion) drops the tab's pins from the top centre, like the notification list, and Enter opens a pin as a tab in the floating space, where you can read it whole and copy from it. Also my suggestion: links pinned in the links plugin show in this list too, so there's one place for everything you've kept.
- *(new, A asked 4 December)* Tab history, as a browser has: done on 4 December. The last 50 tabs that closed are kept (in `closed.json`). `Ctrl+Shift+t` reopens the newest, back where it was, a Claude tab resuming its conversation; the prefix then `H` (or "Tab history" in the palette) drops the list from the top centre, like the notification list, to reopen any of them. `inout tab closed` and `inout tab reopen [n]` do the same from a shell.
- `c` on a highlighted tab shows its whole running command when it's too long for the bar. Built, and gone since the redesign.
- Not built: the palette's actions name the tab they act on and list only the ones that apply to it. Actions answer to other words too ("kill" finds Close tab).
- Palette filters: `Alt+t` for open tabs and `Alt+s` for closed sessions. Done on 23 December.
- Not built: putting a tab under another, which needs a new key: the floatterm's `Ctrl+Shift+g` is "go to what needs me" in InOut.
- Parent and child tabs, headings and folding are done by Projects and the harness: the tab bar is the project's tree, under its name, and any tab with tabs under it folds. Projects replace the suggested parent from a `.superpowers/` folder. Marks are still to come.
- Groups named by Claude became projects with Projects and the harness. A group named since is a label on its tabs.
- The tab popup says what role a tab was started as. Built, and gone with the popup.
- The palette gains closed sessions with search through transcripts: done on 23 December (spec `docs/superpowers/specs/2026-12-23-find-sessions-design.md`). Decisions in the palette are still to come, as a plugin can't add rows for what's typed yet. Decisions counts show on sessions in column 2, and decisions have their own tab in the global float.
- *(new)* Peek. Built as `space` on a session in the columns, the overview and Catch me up: what it says and the last lines of its screen, without going there. Not in the palette or on hover.

## Stage 4: Notes and quick questions

Done on 8 December. Spec: `docs/superpowers/specs/2026-12-05-notes-and-asks-design.md`. Plan: `docs/superpowers/plans/2026-12-05-notes-and-asks.md`. The README's Notes, Claude's record and quick questions section says how to use it.

- Built as one plugin that comes with InOut (A, 4 December), so the plugin interface grew until it could look and behave like InOut's own features: space tabs, dropped lists, a text box, a key in copy mode, key groups, a tab label, settings rows and a few more, all at API level 1 (`docs/plugins.md`).
- The notes per tab, as a tab in that tab's floating space, in the floatterm's files. Adding a line, adding a selection from copy mode, and the notes picker.
- Claude's record of each session, written by a small Claude after each turn, in its own tab in the floating space with the Workstreams section, and a label on the tab (done, review, blocked, parked).
- Quick questions with their answer cards, follow-ups and closing after a set time. A quick question opens in the same project as the tab it was asked from, first among its tabs. The list of quick questions counts new answers in its title, and the floatterm's earlier questions are read in once.
- The record follows the tab's current note, and floatterm records are read as they are.

Not in this stage:

- Collecting every link in a tab. Claude's record keeps the floatterm's links section (tickets and pull requests), and the stage 3 links plugin does the rest.
- `ctrl+enter` typing a line of the notes into the prompt. Built on 23 December (see stage 5).
- The notes pane down the side and the floatterm's box under the tab bar for Claude's summary. Notes live in the floating space.
- A quick question offering a closed session as a pop-up. A quick question can take you to an open tab, and the list of quick questions reopens earlier questions.
- The Quick questions group as a heading folded unless you're in it. It's a label on each one.
- Claude's record in the stage 3 tab popup. The Session block shows it now.

## Stage 5: Parity

Spec: `docs/superpowers/specs/2026-12-04-stage-5-parity-design.md`. Plan: `docs/superpowers/plans/2026-12-04-stage-5-parity.md`.

Done on 4 December:

- The settings page: the prefix then `,`, `ctrl+shift+,` or "Settings" in the palette drops a list of every setting from the top centre, like the notification list. `h`/`l` (or the arrows) change a value, Enter cycles a choice or edits a number or text, `e` opens `settings.json` in a tab. Each change is saved to the file straight away, keeping its other keys and their order, and applies without a restart, in every open window. "Reload settings" in the palette picks up a hand edit.
- Settings the floatterm had: `tabBarWidth` (16 to 60, 28 by default; gone since the redesign), `reopenTabs` (off: tabs whose program was lost, after a Mac restart say, wait in the tab history instead of starting again) and `keyHints` (the strip's key hints).
- From a sweep of the floatterm's keys and features: `q`, `h`/`l` and `H`/`L` in the tab bar; `ctrl+shift+\` for next tab and `ctrl+alt+arrows` to move a tab; a Claude tab whose conversation has gone starts a fresh `claude` rather than a resume that fails; a restore says what it did in a toast ("Reopened 7 tabs").

Not here:

- The overview of every Claude tab is built as part of the Projects home page (agreed with that session on 4 December). It adds the PR key and the worktree folder per row from the floatterm's overview.
- An InOut skill for Claude to replace the floatterm skill, covering notes and quick questions. Both are on main, so nothing is in its way now. Not started.

Built on 23 December (spec `docs/superpowers/specs/2026-12-23-floatterm-leftovers-design.md`):

- A shell InOut brings back says what last ran in it (`zsh · ran npm run dev`), and doesn't run it again. Only the program and up to two plain words are kept, so flags and most secrets never reach the file.
- A Claude whose resume exits straight away goes in the tab history and is tried once more at the next start.
- `ctrl+enter` in the notes, open in the project float over a session, types the line into that session's prompt and closes the float. It's never sent, and nothing is typed when something is half typed there. It's InOut's own call for its notes, so plugins got no new permission.
- Turning tab icons on gives an emoji to the tabs that have none.

Also built: the summary run flags a tab when Claude should have and didn't.

Still missing from the floatterm, for later:

- The tab bar along the top of the window (the floatterm's `tabbar = "top"`).
- A size setting for the floats (the floatterm's docked sizes).
- From quick questions: one offering a closed session to go to.

The switch over:

- A planned to switch over at the end of this stage, but switched early, on 4 December, during the plugin build. The floatterm stays but gets no new features. Anything from the floatterm A misses day to day jumps the queue rather than waiting for this stage.

## After switching over

- *(new)* Built (README, "Two tabs side by side"). Split panes, like a tiling window manager. Any two or more existing tabs can share the screen. Drag a tab from the tab bar onto the screen and drop it on the half or edge you want (the drop area lights up), or press the prefix then `s`, pick a tab from a list like the palette, and choose a side with `h`/`j`/`k`/`l` or the arrows. Move between panes with the prefix then `h`/`j`/`k`/`l`. Resize is a mode, like Regolith's: the prefix then `Z` starts it, `h`/`j`/`k`/`l` (or the arrows) grow and shrink the focused pane a step at a time, the strip shows those keys while it's on, and `esc` or `enter` ends it. Also swap two panes, and zoom one to the full screen and back. Taking a tab out of the layout leaves it running as a normal tab. Each pane is just a tab, so the tab bar shows which tabs are in the layout on screen.
- The message board is done by Projects and the harness, as the forum. The home screen is done by the two columns and the session overview. A new window opens on the session that's been waiting longest, or the main harness. Recent sessions to resume and what's in quick questions are along the bottom of the Overview, done on 23 December. The most used keys were left out.
