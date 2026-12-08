# Projects and the harness design

This document outlines the first version of projects and the harness in InOut: projects you launch that hold their own sessions and workstreams, the session tree, roles, the harness you talk to about everything, the forum agents use to talk to each other, and the screens that show it. It's written for a builder to plan from. It comes straight after setup, updates and Linux, and before stage 3 (`docs/roadmap.md`). It's built on main once the plugins branches (`plugins`, `plugins-topbar`, `decisions-plugin`) and `linux` have merged, because it changes the tab record, the keys and the top bar those branches change, and adds to the plugin API they add.

It started from the AWS agent harness demo (write-up: https://claude.ai/artifact/L62LiiVMQU4DX5LgEWbqnP). The screens are mocked up at https://claude.ai/artifact/ULcwvQcDT9cJxdbXZN8jHm, and this design uses the option marked "Claude's pick" on each board (A, 4 December, d41).

## Why

A runs most of their work as workstreams: a planning session splits a piece of work with the planning-workstreams skill, writes a prompt per workstream into `.superpowers/<slug>/`, and A starts each one by hand (`claude -n "1B1 Expired sign-in"`), checks on each, passes things between them, and answers each one's questions on its own tab. On 4 December InOut had 31 tabs in one flat bar, sorted only by name prefixes A typed ("SD-616 ·", "Dev Env ·").

A wants InOut to do that work instead (4 December): you say what you want to work on, InOut makes a project for it, and an agent works out how big it is and starts the right sessions with the right tools. This replaces the planning-workstreams and run-workstream skills as A's way of planning; it isn't a feature beside them.

## Goals

- A says "I want to do SD-901" to the harness and gets a project with the right sessions running, without writing a prompt file or starting a session by hand.
- A big piece of work (SD-616's next part) runs as a project whose main agent plans the split with A and starts each workstream under itself.
- Everything on screen is scoped to where A is: the top level or one project.
- One tree of every project and session, which A can move through with the keyboard or mouse and go into.
- Sessions in a project tell each other what they've decided and changed, and a change reaches the session that has to act on it without A passing it on.
- Each session loads only what its job needs, through its role.

## Non-goals

- The decision threshold, Claude's calls since you last looked, decisions as notification rows and the pane opening on every session's decisions. These are the second version, built with the decisions plugin (see After the first version).
- Improve prompt and catch me up (later, see After the first version).
- Projects shared between A's Mac and Linux PC. A project's folder is on one machine.
- A sandbox. A role limits what Claude Code loads, not what the session can do on the machine.
- Supporting the planning-workstreams skill's `.superpowers/` folders inside InOut. Plans made with the skill before this carry on as they are.

## Anti-goals

- Projects feeling like a layer laid over InOut (A, 4 December, on d41: "it should be fully integrated"). They are how InOut is organised: the flat bar of every tab goes away.
- An agent in charge of every message. Sessions post to the forum and InOut delivers; the main agent isn't a relay.
- Anything leaving the machine without A. This design doesn't add any way for a session to push, post or deploy that it doesn't already have.

## Decided

Decided by A on 4 December 2026, in the decisions pane:

| | Decision | What |
| --- | --- | --- |
| d18 | What a project is | Something A launches, holding its workstreams. A project has its own folder for its plan, briefs and forum. It can span several repos, and one repo can hold several projects. The main agent plans the split with A and each workstream is a session it starts under itself. The planning-workstreams skill stops being how A plans |
| d28 | Work with no plan | Plans are optional: a project can be one session, or a main agent with loose sessions under it (Dev Env). Tabs open in the space A is in, so the harness can see them. The top level is where A is when not in a project; it isn't a project. Any tab can be moved to the top level or into a project |
| d30 | Who starts work | The harness. A says what they want to work on; the harness sizes it, makes the project, picks or writes the roles, starts the sessions, and says in one line what it did. The choice is recorded as Claude's call. Small work gets one session with only what it needs; big work gets a main agent that plans. If a one-session project turns out bigger, its agent asks A before turning it into a planned one |
| d29 | How the harness keeps up | A fresh Claude session each time A opens it after it's been closed or idle, which reads InOut's state through its tools and its own memory file. It adds to the memory after each turn. While A is going back and forth it stays one session. Older conversations can be searched |
| d35 | Missing roles | When no role fits, the harness writes a new one, uses it, and records that as Claude's call. A can edit or delete it later |
| d38 | The threshold's steps (second version) | 1 Ask me everything. 2 Ask about what changes the outcome. 3 Ask only about what's hard to undo. 4 Auto: takes its own recommendation on everything except what leaves the machine (a push, a PR, a deploy, a message to people, a ticket update), which still waits for A. Every choice is recorded either way |
| d39 | Forum wakes | When a post names a workstream whose session has finished its turn, InOut wakes it with a short prompt. A session waiting on A is never typed into |
| d40 | First version | Enough to run workstreams without the skill: projects, the scoped tab bar, the tree and home page, roles, the harness, main agents that plan and start workstreams, and the forum. The decisions parts are the second version. A's condition: the later steps keep getting built after it |
| d41 | Screens | Claude's pick on each mockup board, and fully integrated rather than second class |
| d43 | Reading tabs | A session can read any tab in its project or its repo. The repo rule A set on 3 December stays; the project rule is added beside it |
| d42 | Where it's built | In InOut's core (server and app), not as plugins. The plugin API gains the project on tab records so the decisions plugin can group by it |

Also Claude's calls in this design, for A to check while reading (each says "my call" where it comes up): a role is a Claude Code agent file; the harness's place in the frame is a line at the top of the window; the project folder's file names; how the forum reaches a working session; waking never types into the tab a window is showing; existing groups become projects on upgrade; the keys.

## Approaches considered

| Approach | What it would take | Why not, or why |
| --- | --- | --- |
| **In InOut's core (chosen, d42)** | Projects, the tree, the scoped bar, the home page, the harness's frame line, roles and the forum in the server and app. Claude's side through new `inout mcp` tools | Chosen: it can be drawn as part of InOut's own screen, which plugins can't, and it doesn't grow the plugin API while another session finishes it |
| Core for the screen, a built-in plugin for the forum and roles | The plugin API grows a project field, starting Claude with a role, and a permission to wake a session | Three API pieces mid-build for little gain, and the waking rule would be decided in two places |
| As plugins as far as possible | The plugin API grows to draw a home page and scope the tab bar | The second-class feel A doesn't want, and a large API change before the first plugin ships |
| InOut reads `.superpowers/` plans made by the skill | A project is a plan folder in a repo | A rejected this (d18): the harness replaces the skill, and the folder is in one repo |

## Words

| Word | Means |
| --- | --- |
| Project | A piece of work A launched, with its own folder and tree. "SD-616", "Dev Env", "SD-901" |
| Top level | Where A is when not in a project. Holds the harness and loose tabs (an odd shell to run a command) |
| Repo | What InOut called "project" until now: a tab's git root, which sets its colour. Renamed in the UI and code so "project" means one thing |
| Session | A Claude tab. Shells and other tabs sit in the tree too, under the session that opened them |
| Main agent | The session at the root of a project's tree. In a planned project it's the planner; in a one-session project it's that session |
| Workstream | One piece of a planned project, worked by one session at a time, named `<key> <title>` (`1B1 Expired sign-in`) as the skill names them today |
| Role | What a session is started as: its personality and instructions, model, tools and MCP servers |
| Harness | The Claude A talks to about everything, at the top level |
| Forum | A project's channel for its sessions: posts with a kind, and which workstreams they affect |

## How it fits together

```
 Top level
 ├─ Harness (role: harness) ── its own folder, memory.md, past conversations
 ├─ zsh (loose tab)
 │
 ├─ Project SD-616 ── ~/.local/share/inout/projects/sd-616/
 │   ├─ Forum (pinned first, reads forum.jsonl)
 │   ├─ Main agent (role: planner) ── writes plan.md, common.md, briefs/
 │   │   ├─ 1B1 Expired sign-in (role: builder)
 │   │   │   └─ zsh (opened by 1B1)
 │   │   ├─ 1C1 Session policy (role: builder)
 │   │   └─ 1D1 Runbook (role: writer)
 │
 └─ Project SD-901 ── one session
     └─ SD-901 Reply to partner (role: writer)

 Server: projects store, tab records (project, parent, role, key), forum store,
         wake rule, harness freshness. Sends the tree to windows.
 App:    frame line, home page, scoped tab bar, harness drop-down, forum tab.
 inout mcp: everyone's tools (forum, start_session, whoami) plus the harness's
         and main agents' tools, checked by the server against the caller's role.
 inout hook: delivers new forum posts to a working session's next turn.
```

Every piece is in InOut's core. The harness, main agents and workstreams are ordinary Claude tabs started with a role; what makes them the harness or a main agent is their role and their place in the tree.

## Projects

A project is a record in the server and a folder on disk:

| Path | What |
| --- | --- |
| `~/.local/share/inout/work.json` | Every project: id (a slug from its name), name, when it was made, its main agent's tab id, the ticket if it has one, and whether it's archived. One that won't read is moved aside to `work.json.unreadable` and InOut starts with no projects. (Today's `projects.json`, which holds repo colours, is renamed `repos.json`. The store doesn't take the name `projects.json`, because older builds still write colours there) |
| `projects/<id>/plan.md` | A planned project's plan, written by the main agent: the outcome, what it assumes, the diagram, the dependency grid and the phase table. What the skill's `README.md` held |
| `projects/<id>/common.md` | What every workstream does the same way, as the skill's `common.md` |
| `projects/<id>/decided.md` | What's settled before anyone starts, as the skill's `decisions.md`. Named so it isn't mistaken for the decisions plugin's store |
| `projects/<id>/background.md` | Research findings with `file:line` references |
| `projects/<id>/briefs/<key>-<name>.md` | One per workstream, the skill's prompts |
| `projects/<id>/forum.jsonl` | The forum (see The forum) |

The file names are my call, kept close to the skill's so A and the planner role recognise them. Everything under `~/.local/share/inout` follows `$INOUT_STATE_DIR`.

**Starting one.** The harness makes projects (d30) through `project_create`. A can also make one from the home page (`n`), which asks for a name and starts the project with a main agent in the planner role and nothing else. A new project opens on its main agent.

**Membership.** Each tab record gets a `ProjectID` (empty at the top level). A new tab joins the project of the tab it was opened from, whether A opened it or Claude did (d28). A tab can be moved into another project or to the top level from the tab bar (`m` on the highlighted tab, then a picker of projects), by dragging it onto a project on the home page, or by asking the harness. Moving a session moves the tabs under it with it.

**Repos.** A project can hold tabs from any repos. The colour per tab stays the repo's colour, so SD-616's control-plane tabs and Dev Env's claude-decisions tab look different within one tree.

**Archiving.** A project whose work is done is archived from the home page (`a`) or by the harness: its tabs close (asking first, as closing does today), its folder stays, and it moves to an "Archived" fold at the bottom of the home page.

**On upgrade.** My call: each group Claude named with `new_tab` (the `Group` field, "InOut" today) becomes a project with those tabs, with no main agent; every other tab starts at the top level. A sorts the rest by moving tabs or asking the harness ("put the SD-616 tabs in a project"). `group` stays on `new_tab` and `update_tab` as a label inside a project and stops making groups.

## The session tree

The tree is the existing `Parent` field on tab records, which already says which tab a tab was opened under. Stage 3 planned parent and child tabs, group headings and folding; this design takes that over and puts it in projects.

- A project's main agent has no parent. Everything else in the project sits under the session that started it, as deep as needed (d18).
- A project can have no main agent (a group brought over on upgrade) or tabs moved in that nothing started. Those sit at the project's root, in bar order, after the main agent if there is one. The forum tab is pinned first under the project's heading, and only shows once the project has a post or a main agent.
- A tab opened by a Claude through `new_tab` or `start_session` sits under that Claude's tab. A tab A opens in a project sits under the tab A was on, unless that's the main agent or the forum tab, where it sits at the project's root. At the top level it sits beside the tab A was on, so opening a few shells in a row doesn't nest each under the last (d65).
- Each session can carry a key and a title (`1B1`, `Expired sign-in`), set by whoever starts it. The tab's name is `<key> <title>` and Claude doesn't rename it (the skill's rule).
- Folding: any node folds (`za` with vim on, `-` and `+` without, or a click on its arrow). Folding is remembered per window.

## Roles

A role is a Claude Code agent file (the same Markdown and frontmatter as `~/.claude/agents/`), with a few InOut fields of its own. My call: Claude Code already starts a whole session as an agent (`claude --agent <name>`), so InOut uses that rather than inventing a format.

```markdown
---
name: writer
description: Drafts messages and documents in A's voice. No code changes.
model: opus
tools: Read, Grep, Glob, WebFetch, Write
disallowedTools: Bash(git push:*)
# InOut's own fields
inout:
  mcp: [inout, decisions, claude_ai_Slack, claude_ai_Atlassian]
  plugins: [decisions, workstream-planning]   # only if the spike shows this limits skills
  label: Writer
---
You draft messages, replies and documents for A ...
```

- Roles live in `~/.config/inout/roles/<name>.md`, beside `settings.json`, so a dotfiles repo carries them to the Linux PC.
- InOut ships these, copied there on first start and left alone after: `harness`, `planner`, `builder`, `reviewer`, `scout`, `writer`. `planner` carries the planning-workstreams skill's rules (from version 0.7.1), rewritten for InOut: write the plan into the project folder, start workstreams with `start_session`, use the forum where the skill used `log.md`.
- InOut starts a session in a role by reading the file and running `claude --agents '<json of this one role>' --agent <name>`, with each `inout.mcp` server added to the agent's tools as `mcp__<server>`, and `--settings` turning off every plugin not in `inout.plugins` (the spike, `docs/superpowers/research/2026-12-04-role-limits.md`, found `--strict-mcp-config` also drops InOut's own server, so it isn't used). A's own skills, Claude Code's built-in skills and `anthropic-skills:*` can't be turned off, and the tab popup says so.
- The role is saved on the tab record (`Role`), shown as a label on the tab's row and spelt out in the tab popup ("Writer: Opus, no code changes, MCP: Slack, Jira"). Claude Code doesn't keep most start flags across `--resume`, so restoring or reloading a tab passes them again from the role.
- The harness writes new roles with `role_write` when none fits (d35), recorded as Claude's call. A edits a role file like any file; a change applies to sessions started after it.

**What the spike has to answer.** Claude Code has no list of the only skills a session may use (checked 4 December against its docs: skill allow rules don't restrict, `skillOverrides` doesn't cover plugin skills). A role can set tools, model, MCP servers and the system prompt for certain. The first task in the plan is a spike: start sessions with `--settings` turning plugins off (`enabledPlugins`), with `--disable-slash-commands`, and with an agent's `skills` field, and record with `/context` what each one actually removes, and whether `--agent` survives `--resume`. Its findings decide what goes in `inout.plugins`. If nothing limits skills, roles limit what they can and say so in the tab popup.

## The harness

The harness is a Claude tab at the top level, in the `harness` role, with its own folder (`~/.local/share/inout/harness/`) as its working folder.

**Where A sees it** (fully integrated, d41). My call on the frame: the top bar the plugins work adds (one row across the top, `plugins-topbar`, with notification, needs-you and plugin counts on the right) gains, on its left, where A is and how to reach the harness. One row, not a second one:

```
 ◆ SD-616 › 1B1 Expired sign-in                    ● 2 waiting   ␣ ask the harness
```

Prefix then `space` drops the harness down from the top centre over whatever A is on, as the mockup's harness board option B shows: the harness's own terminal, about 80% wide and 60% high, with nothing dimmed behind it. Prefix then `space` again, or `esc` twice, puts it away. It's also the first row of the top level in the tab bar and on the home page, so it can be gone to like any tab.

**Fresh, with memory** (d29). When A opens the harness and it has been idle for `harness.freshAfterMinutes` (30 by default) or was closed, InOut ends the Claude in the harness tab and starts a new one in the same tab. The `harness` role tells it to read `memory.md` in its folder first, and after each turn to add what A asked, what it did and anything to keep an eye on, keeping the file under about 200 lines by folding old days into a line each. While A is going back and forth it stays one session. `harness_history` searches its earlier conversations' transcripts when the memory doesn't have the detail.

**What it does.** Answers "what's going on" questions by reading InOut's state through its tools, never by remembering it: which projects exist, each one's tree with states, what each session is waiting on, the forum's recent posts, and each session's record from the decisions mod or plugin where one exists (title, summary, now line). Starts work (d30): A says what they want to work on, it sizes it, makes the project, picks or writes the roles and starts the sessions, and says in one line what it did ("Made SD-901 with one writer session drafting the reply. Say if you want it planned as workstreams."). Takes A places: `goto_tab`, which switches A's window and its project. Moves tabs between projects when asked.

Each of its calls on A's behalf (a project's shape, a new role) is a decision recorded as Claude's call through the decisions mod's `decisions_add` with `section: claudes-call`, so it shows up today in the pane and later in the Claude's calls list.

## Main agents and workstreams

A planned project works the way the skill does, with InOut in place of A's hands:

1. The harness makes the project and starts its main agent in the `planner` role with a brief: what A wants, the ticket, the repos, anything A said.
2. The main agent brainstorms the split with A on its own tab, one question at a time in the decisions pane, as the skill says. It writes `plan.md`, `common.md`, `decided.md`, `background.md` and a brief per workstream into the project folder. A approves the map on its tab, as with the skill.
3. It starts each workstream whose dependencies are met with `start_session` (role, key, title, folder or a new worktree, and the brief as the first prompt). Each sits under the main agent in the tree.
4. Workstreams post to the forum as they go. When one posts a `status` saying it's done, InOut wakes the main agent like any session the post names, and the main agent starts what that unblocks or tells A the phase is ready to reconcile.
5. A goes into any workstream from the tree to answer its questions, as today.

A one-session project is just its session: no plan, no briefs, no forum tab unless something posts. If its agent decides the work is bigger than it looked, it asks A (d30), and on yes InOut starts a main agent in the planner role above it with the session's summary as its brief.

`start_session` on a worktree: my call is that the caller passes `worktree: "<branch>"` and InOut runs `git worktree add` beside the main checkout as the skill's `common.md` says today (`<repo>-<branch>`), failing the call with git's message if it can't.

## The forum

A project's forum is `forum.jsonl` in its folder: one JSON object per line, appended, never rewritten.

```json
{"id":"p17","at":1796341162,"from":{"tab":"3f9a…","key":"1C1","title":"Session policy"},"kind":"contract","text":"The session policy endpoint now returns 409 for an expired policy.\n```diff\n+ 409 {\"error\":\"policy_expired\"}\n```","affects":["1B"],"replyTo":""}
```

- `kind` is one of `decision`, `contract`, `status`, `question`, `challenge`, `note` (the skill's log kinds, plus `note` for anything else). `affects` is a list of workstream keys without the session number (`1B`), `all`, or empty.
- Sessions post with `forum_post` and read with `forum_read` (all posts, posts since one, or posts affecting a key). The server appends, so two sessions posting at once never lose each other's.
- A reads and posts in the forum tab: pinned first under the project's heading (prefix then `f` from anywhere in the project), showing posts newest last with their kind and who they affect, and a line at the bottom to write in. A's posts come `from` A.

**Who a post names.** A main agent's key is `main`, so a workstream finishing posts `status` with `affects: ["main"]`. A key without a session number (`1B`) names the newest open session on that workstream (`1B2` once it has taken over from `1B1`); a key with one (`1B1`) names only that session. `all` reaches every working session through the hook but wakes nobody, so sessions that have finished for good aren't started again by every announcement.

**Reaching a working session.** My call: `inout hook` adds new posts that affect a session (or `all`) to its context, on `UserPromptSubmit` and on `PostToolUse`, once each, as `additionalContext` ("New in the SD-616 forum: 1C1 Session policy, contract: ..."). The hook asks the server with a short timeout, so a slow server never holds Claude up. A post longer than about 40 lines goes in as its first lines and the post id, to read in full with `forum_read`.

**Waking a stopped session** (d39). When a post names a workstream, the server looks at each session in the project with that key:

- on `done`: it types a short prompt into it ("New forum post for you from 1C1 Session policy, contract: The session policy endpoint now returns 409... Read it with forum_read since p16 and carry on."), and the forum shows "woke 1B1";
- on `needs you`, or with any window showing that tab: it waits, and the post reaches it through the hook when A answers or leaves the tab. My call, so a half-typed message of A's is never typed into;
- working: the hook delivers it.

This is a new rule beside `mayTouch` in `internal/server/scope.go`: the server itself may type into a Claude tab in the same project as the post, only on `done` and not showing in any window, only to deliver a post, and at most once per post per session. `mayTouch`'s typing rules don't change.

## Screens

From the mockups, with Claude's pick on each board (d41).

**The frame line** (above): the top bar, with where A is and the harness's key added on its left. Its waiting count covers every project. When the `topBar` setting is off, where A is shows in the strip instead.

**The home page.** Every project and the top level as one tree, with the highlighted row's details on the right: for a project, its outcome, phase and what's waiting; for a session, its role, state, what it last did, its decisions waiting and its last forum posts. `j`/`k` and arrows move, `enter` goes to a tab (switching project), `l`/`h` unfold and fold, `n` new project, `m` move, `a` archive, `/` search. Prefix then `h` opens it from anywhere, and it's what a new window shows when no tab needs A (opening on a tab that needs A stays, from stage 2).

**The tab bar.** The tree of where A is: the project's name at the top as a heading, then two sections split by an empty row. PROJECT holds the forum and the main agent, and TABS holds everything else nested under whoever started it, with the main agent's sessions at the top of TABS one level up. There are no sections when either would be empty. At the top level: the harness first, then loose tabs, with no sections. Next and previous tab, tab numbers and dragging follow the bar's order, and dragging only moves a tab among those with the same real parent. Prefix then `space` and `ctrl+shift+h` drop down the harness for where A is (the project's main agent inside a project that has one, the top-level harness otherwise). Prefix then `shift+space`, prefix then `S` and `ctrl+alt+shift+h` always drop down the top-level harness, and the key for the one that's down puts it away while the other swaps. Prefix then `shift+space` needs the terminal to report every key, so it's provisional until checked by hand, with `S` as the fallback. Further detail is in `2026-12-09-bar-sections-and-harness-keys-design.md`. Prefix then `o` opens a picker of projects to switch to. "Go to what needs me" works across every project and switches project to get there. Rail mode shows the same tree as symbols.

**The harness drop-down** (above).

**The forum tab** (above).

The decisions board and the improve prompt board are for the second version and later.

## inout mcp

New and changed tools. The server checks each call against the caller's tab: its project, role and place in the tree.

| Tool | Who | What it does |
| --- | --- | --- |
| `whoami` | everyone | Gains the tab's project, role, key, title and main agent |
| `list_tabs` | everyone | Gains project, role and key. Lists every tab, in every project and the top level, each with its project |
| `start_session` | everyone | Starts a Claude in a role under the caller, in the caller's project: `role`, `prompt`, `key`, `title`, `cwd` or `worktree`. Returns its tab id |
| `forum_post` | anyone in a project | Posts: `kind`, `text`, `affects`, `replyTo` |
| `forum_read` | anyone in a project | Posts, all or `since` an id or `affecting` a key |
| `project_path` | anyone in a project | The project's folder |
| `projects_list` | everyone | Every project with its main agent, how many sessions, what's waiting |
| `project_status` | harness, main agent | A project's tree: each tab's key, title, role, state, how long idle, its decisions session record's now line if there is one |
| `project_create` | harness | `name`, `ticket`, `shape` (`single` or `planned`), and for `single` the session's `role`, `prompt` and `cwd`. Makes the project and starts its first session |
| `move_tab` | harness | Moves a tab, and the tabs under it, to a project or the top level |
| `roles_list`, `role_write` | harness | Lists roles; writes a new one (d35) |
| `harness_history` | harness | Searches the harness's earlier conversations |

`read_tab` lets any session read a tab in its own project as well as its own repo (A, 4 December, d43), the harness read any tab, and a main agent any tab in its project. `mayTouch`'s `read-tab` case gains the same-project check beside the same-repo one. `send_to_tab`, `update_tab` and `close_tab` keep their rule: only tabs the session opened, which now includes sessions it started with `start_session` or `project_create`.

## Changes to InOut's code

| Where | Change |
| --- | --- |
| `internal/store` | `ProjectID`, `Role`, `Key`, `Title` on `TabRecord`. The git root field renamed `Repo` in Go; its JSON key stays `project` so old `tabs.json` files load |
| `internal/projects` | Becomes the repo lookup (renamed `repos`); new `internal/work` (or similar) holds the projects store, folders and the forum store |
| `internal/server` | Projects and membership, moving tabs, the tree sent to windows, starting a tab in a role, harness freshness, the forum calls, the wake rule beside `mayTouch` and the same-project case in it, delivering posts to the hook, the upgrade from groups |
| `internal/roles` (new) | Reading role files, building the `claude` command line, shipping the built-in roles |
| `internal/protocol` | Projects and each tab's project, role, key and title in the tab list; home page and move messages |
| `internal/app` | The frame line, the home page, the scoped and nested tab bar, the project picker, the harness drop-down, the forum tab, folding |
| `internal/keys` | `home` (prefix `h`), `harness` (prefix `space`), `top-harness` (prefix `S` or `shift+space`; direct `ctrl+shift+h` for the harness and `ctrl+alt+shift+h` for the top-level one), `project-picker` (prefix `o`), `forum` (prefix `f`), `move-tab` (`m` in the bar), folding. My calls, checked against the plugins branch's keys before building |
| `internal/mcp` | The tools above, and instructions telling every Claude about projects, the forum and `start_session` |
| `internal/cli` | `inout hook` delivering forum posts on `UserPromptSubmit` and `PostToolUse` |
| Plugin API | `project` (and `role`, `key`) on the tab record plugins get, as an addition at API level 1 |
| `README.md`, `docs/roadmap.md` | Projects, the harness, roles, the forum, the keys; the roadmap updated (below) |

## After the first version

A's condition on d40 is that these keep getting built. They go on the roadmap in this order:

1. **The decisions parts (second version), with the decisions plugin.** The threshold per project with d38's four steps, set on the home page and by the harness. Claude's calls since you last looked, across projects, with agree and overrule. Decisions as notification rows. The pane opening on the tab A is on, with every session's decisions one key away. What the harness needs from the decisions plugin is written for its session in `.superpowers/coordination/projects-harness-to-decisions-plugin.md`.
2. **Improve prompt**: the draft beside the rewrite, Enter takes it.
3. **Catch me up**, once stage 4's session summaries exist.

## Changes to the roadmap

- "Projects and the harness" points at this design and lists the first version, the second version and what's later.
- Stage 3: parent and child tabs, group headings and folding, and the suggested parent from a `.superpowers/` folder are done by this design. Groups named by Claude become projects. The tab popup describes a tab's project and role too.
- After switching over: the home screen and the message board are done by this design (the home page and the forum).

## Testing

Every behaviour gets a Go test, run by `make test`, and nothing runs against A's live InOut: tests set `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to a temporary folder. Starting Claude in a role is tested by the command line InOut builds, with a fake `claude` in `internal/testprocs` recording its arguments, not by starting Claude. The wake rule gets a table test like `mayTouch`'s. The upgrade from groups is tested against a `tabs.json` from before this change.

## Limitations

- A role limits what Claude Code loads, which depends on the spike. Skills may not be limitable one by one.
- Project folders are on one machine.
- The forum reaches a working session at its next prompt or tool call, not mid-thought.
- The harness's memory is its own summary. A detail it didn't write down needs `harness_history`.

## Left to the builder

- The package layout for projects and the forum.
- How the home page's details panel is laid out, within the mockup.
- How folding and the tree draw when the bar is narrow.
- How `harness_history` searches (plain text over the transcripts is enough).

## Open Questions

- Should a project's main agent also get the harness's fresh-with-memory treatment, or is its project folder enough memory? My guess is the folder is enough for the first version.
