# Decisions plugin design

This document outlines how the decisions mod (`~/claude-decisions`, a Claude Code mod) becomes InOut's first real plugin, and the host changes it needs. It's written for a builder to plan from. The plugin system it builds on is `docs/superpowers/specs/2026-12-04-plugins-design.md`.

A answered the main choices on 4 December (d20 to d24 in the decisions pane). d25 to d27 are Claude's calls, for A to confirm. How it looks is in the mockups (see "How it looks").

## Why

A uses InOut every day and switched to it on 4 December. The decisions pane is what A misses most from Claude Code's own UI, and the roadmap ("Projects and the harness") wants decisions to become InOut-wide: every session's decisions in one place, a row in the notification list for each new one, a threshold for how much an agent brings to A, and a list of Claude's own calls A can agree with or overrule. None of that fits inside a Claude Code mod, which only sees its own session.

## Two phases

A chose to port everything the mod does first, then do the redesign (d24).

**Phase 1, the mod in InOut.** Everything the mod's README describes, in an InOut panel: the list (without the mod's session card at the top, A doesn't want it), a decision with its discussion, the thread, the assumptions batch, the send screen, the Session page with pull request checks, conditions, parking, unsending, every kind, quick-model, fork and main-session replies, and every Claude tool. Same keys, so A's habits carry over. Badges on tabs and the strip line replace the mod's band and status line.

**Phase 2, the redesign.** Every session's decisions one key away, a notification row and a toast for each new decision, the top bar count, the threshold per project, Claude's calls since A last looked (agree or overrule), and `decisions_calls` for the harness.

Phase 1's store and tools carry the fields phase 2 needs (stakes, project, who decided) from the start, so phase 2 adds screens and rules rather than changing records.

## Goals

- Claude's questions and decisions go into a pane docked in InOut, answered by number, and get back to the Claude that asked.
- A's existing decisions come with it, and the mod outside InOut keeps working on the same store.
- Phase 2: the pane opens on the tab A is on with every session's decisions one key away; a notification row for each new decision; a threshold per project; the calls list; a Claude tool the harness can read.

## Non-goals

- Workstreams, the harness and the home page. The plugin is shaped so they fit.
- Redirecting Claude's AskUserQuestion tool into the pane (d27). The rules tell Claude not to use it.
- Typing into a tab. Nothing in this plugin types into the prompt.

Anti-goals: anything that disturbs a draft A has half-written, and any choice Claude makes without leaving a record.

## How answers get back to Claude

Through `inout hook` only (d20). The plugin never types into a tab.

A new host method, `claude/deliver`, lets a plugin leave text for one tab's Claude. The server keeps it in a queue per tab. `inout hook`, which Claude Code already runs in every InOut tab, asks the server for anything queued and prints it as Claude Code hook output:

| What Claude is doing | When the answers reach it |
| --- | --- |
| Working (between tool calls) | The next PostToolUse hook adds them as `additionalContext`, so Claude reads them mid-turn |
| Ending its turn | The Stop hook answers `{"decision": "block", "reason": <the answers>}`, so Claude carries on with them instead of stopping. It only blocks when something is queued, so it can't loop |
| Idle at the prompt | When A next sends a message: the UserPromptSubmit hook adds them as `additionalContext` beside it |

So pressing `s` on an idle Claude sends nothing yet. The answers show as "going with your next message" in the pane, on the tab's badge and in the strip, until A sends something in that tab, then they're marked sent. This is the cost A accepted for never touching the prompt.

The same applies to everything else the mod used to submit as a prompt: a question asked in a discussion with replies set to main session, and `r` on the Session page. A question to the main session on an idle Claude waits for A's next message, and the thread says so; quick-model and fork replies don't need the main session, so they answer straight away. Phase 2's overrules go the same way.

Hook output has to be printed within `inout hook`'s one second, so the server answers the hook call with whatever is queued; it never waits on the plugin. What's handed over is a prompt to read the records, not the answers (d54): "The person answered d3 and d4 in the decisions pane. Read each with decisions_get and act on them; don't ask again." The decision file stays the only copy of the answer, and a lost hook loses nothing. When the server has handed the text to a hook, it tells the plugin (`claude/delivered`), which marks the answers told; an answer is sent once that session reads it with `decisions_get`. What's queued and not yet picked up is handed back to the plugin when the tab's Claude session changes (`/clear`, a new session), and those answers go back to ready.

Also considered: typing into the tab (the plugins spec's proposal), a mix of hook and typing, and Claude Code's cross-session inbox (`CLAUDE_CODE_MESSAGING_SOCKET`). Typing can land on a half-typed draft. The inbox labels messages as from another session, and Claude Code says those can't approve anything, so a "yes" to a go-ahead wouldn't count as A's.

## Pieces

- **The plugin** is a Go program (d21) in its own repository (`git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`), installed like tally with `inout plugin install`. One binary, two modes: `serve` (the plugin process: the store, Claude's tools, badges, delivery, discussion replies) and `pane` (the panel, a Bubble Tea program in InOut's colours from the environment). The pane talks to `serve` over a Unix socket in the plugin's data folder.
- **The store** is the mod's: one JSON file per decision under `~/.claude/decisions/<repository>/`, plus `session-<id>.json` records, read and written in the same format, with new fields added and none changed (d25).
- **Host changes** in InOut, on this branch: `claude/deliver`, `claude/delivered` and the hook side; plugin paragraphs in `inout mcp`'s instructions and the SessionStart note (d27); a panel per window (below). Plugin hooks (d49): a manifest can declare Claude Code hooks (`[[claudeHooks]]` with `event`, optional `matcher`, `command` and `timeout` in seconds, at most 30). `inout install-claude` adds `inout plugin-hook` to Claude's settings for PreToolUse, Stop and SessionStart. It runs each installed, turned-on plugin's command for that event (and tool, for a matcher) with the event's JSON on stdin, within the plugin's limit, and prints their output merged; with no plugin wanting the event it exits at once. It only acts in an InOut tab. `inout hook` is unchanged and still never waits on a plugin.
- **The mod** stands down inside InOut tabs when the plugin is installed (d22): with `INOUT_TAB_ID` set and the plugin's folder present, it registers no tools, hooks or pane. Outside InOut it works as now. A change in `~/claude-decisions`.

## The plugin's own hooks (d49)

`decisions hook` reads the store itself, so it never waits on `serve`:

| Event | What it does |
| --- | --- |
| PreToolUse on `AskUserQuestion` | Stores each question as a decision, as the mod does (`integrate.ts:144-178`), and turns the dialog down with `permissionDecision: "deny"` and the reason "Added to the decisions pane as d5-d6. The person will answer there and the answers arrive with a hook; carry on with other work." |
| Stop | When `stop_hook_active` is false and the last message asks questions in chat (the mod's detector, `integrate.ts:52`), blocks with the mod's nudge, once per message |
| SessionStart | Adds the mod's "Decisions pane, as at the start of this conversation" list as `additionalContext` |

## Claude's tools

Under the `inout` MCP server, so Claude sees `mcp__inout__decisions_add` and so on. The mod's eight (`decisions_add`, `_update`, `_list`, `_answer`, `_session`, `_search`, `_get`, `_related`) with the same arguments and answers, plus:

- `decisions_add` takes `stakes`: `small` (easy to undo, affects nobody else), `medium`, or `big` (hard to undo, customer-facing, security, money). Optional in phase 1, required in phase 2 when the threshold uses it.
- Phase 2: `decisions_calls` (read-only): every decision taken as Claude's call since a time, across every repository and session, newest first, with the option taken, the reason, the stakes, the tab and session it came from, and whether A has agreed or overruled it. For the harness to summarise.

Each call arrives with the tab, Claude session id, project and folder (`mcp/call`'s params), so the tools know whose decision it is without Claude saying. Resumes are followed from `claude/sessionStart` with `source: resume`, as the mod does.

## Discussion replies

The mod's four settings carry over, set in `plugins.decisions` in `settings.json`:

- **quick model**: `claude -p --model haiku` with the decision and its thread.
- **fork**: `claude -p --resume <session> --fork-session` with the question, which has the whole conversation and, unlike the mod's fork, can read files.
- **main session**: queued through `claude/deliver` as "On decision 3 · <title>: <question>", and the reply is caught from the next Stop event's transcript.
- **auto** (default): the quick model first, handing to the main session when it can't answer.

## The threshold (phase 2)

Four levels, set per project from the pane (d23):

| Level | Claude takes itself |
| --- | --- |
| Ask about everything | nothing |
| Take small calls (default) | `small` |
| Take small and medium | `small`, `medium` |
| Auto | everything |

`decisions_add` checks the decision's stakes against its project's level. Under it, the decision is stored as answered with the recommended option, section `claudes-call`, `decidedBy: "claude"`, and Claude gets back "Taken as your call: option 2. Carry on; A can overrule it." A go-ahead, task or question is never taken this way: Claude can't approve its own action or answer for A. A decision with no recommendation can't be taken either.

Before workstreams exist the level is kept per InOut project (d26). Each decision records its project, so the setting can move to workstreams later.

## How it looks

Mockups: https://claude.ai/artifact/PSNPFyWuuivZ1G749pyd5q (the window with the pane, three pane layouts, a decision open, badge and strip options, held answers, and phase 2's every-session list and calls list). A chose the mod's list without its session card (d31; the Session page stays behind a key, d44), `◆ 3` on the tab (d32), and being told about held answers when sending plus a reminder on the strip (d33).

**Each window's pane follows that window's tab (d36).** With two windows open, each pane shows the decisions for the tab that window is on, and changes as A moves between tabs. Today a panel is one hidden tab shared by every window, so it can only show one thing. The host change: a manifest option `perWindow = true` on a panel gives each window its own panel tab, started with `INOUT_PANEL_WINDOW` set to that window's name; `panel/opened` and `window/focus` already carry the window and its tab, so `serve` tells each pane which tab to show. A panel without the option works as now. The choices were d31 to d33 in the pane, and d34 covers answering a closed session's decision: the plugin opens it with `claude --resume` in a new tab and the answers go in through the SessionStart hook.

## Around InOut

| Where | Phase | What |
| --- | --- | --- |
| Tab badge | 1 | Count of decisions waiting on that tab's Claude; a mark when answers are going with the next message |
| Strip | 1 | "2 decisions waiting · prefix D", or "2 answers go with your next message" |
| Notification list and toast | 2 | A row for each new decision that waits for A, through `toast/show` (which already records into the list) |
| Top bar | 2 | Open decisions across everything, and unseen calls, in the top bar's plugin slot (being built on `plugins-topbar`) |

## What Claude is told

A plugin adds a paragraph to `inout mcp`'s server instructions (a new `instructions` file in the manifest) and to the note `inout hook` prints at SessionStart (d27). The decisions plugin's paragraph is the mod's rules section; phase 2 adds the threshold ("this project takes small calls itself: give stakes honestly").

## Testing

Go tests for the host changes, run by `make test`. The plugin has its own tests: the store against copies of the mod's own JSON files, every tool, delivery, discussion replies with a fake `claude`, and the pane's screens through Bubble Tea's test helpers, with the mod's tests as the checklist of behaviour. An end-to-end test installs the plugin into a server with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temporary folders and drives a fake Claude tab. Nothing runs against A's live InOut.

## Claude's calls from the builder check

- **The plan covers phase 1.** Phase 2 gets its own plan once phase 1 is in use, since its Open Questions and the top bar (on `plugins-topbar`) aren't settled. Phase 1's records carry `stakes`, `project` and `decidedBy` so phase 2 needs no change to them.
- **Open decisions marked Claude's call (d25 to d27, d34) are built to their recommendation** unless A overrules them. The look choices (d31 to d33) only touch the pane, which comes late in the plan.
- **Subagents.** The mod refuses `decisions_add` from a subagent. Through `inout mcp`, a call only says which tab and session it came from, so the plugin can't tell. The tool description keeps "only the main session adds decisions" and nothing enforces it, until Claude Code is found to pass an agent marker to MCP servers.
- **Queued answers survive a restart.** The server's queue is in memory, and both it and the plugin restart with every new build. So the plugin records on each decision that it's held for a tab (a new `heldFor` field, which d25 allows), and queues held answers again when it starts.
- **Links for the Session page** (pull requests, pages) come from the transcript file, since `claude/postToolUse` only carries a short summary of the call.

## Left to the builder

- The plugin's package layout.
- How `serve` and `pane` talk over their socket.
- The wording of notification rows and toasts.

## Open Questions

- Should `decisions_session` stay in this plugin? Stage 4's summary plugin keeps "Claude's record of each session", which overlaps with the Session page.
- How the harness asks for "the calls that matter": is `stakes` enough, or does it want A's past overrules too?
