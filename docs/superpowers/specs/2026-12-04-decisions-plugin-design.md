# Decisions plugin design

This document outlines InOut's decisions plugin: Claude's questions and choices from every session in one place in InOut, a threshold for how much each project's agents bring to A, and a list of the calls Claude made itself. It's written for a builder to plan from. The plugin system it builds on is `docs/plugins.md`.

It starts from the decisions mod (`~/claude-decisions`, a Claude Code mod), which only sees its own session. A first chose to port the whole mod and then redesign (d24), then changed that on 4 December to build the InOut-wide version first (d560, "Vision first"), carrying only what that needs from the mod. How it looks is in the mockups (see "How it looks").

## Why

A uses InOut every day and switched to it on 4 December. The decisions pane is what A misses most from Claude Code's own UI. With several Claudes running at once, a pane per session isn't enough: A wants to see everything waiting across InOut, be told when something new arrives, let each project's agents take the calls that don't matter, and check those calls afterwards. None of that fits in a Claude Code mod.

## Goals

- Every session's decisions in one place, one key away from the tab A is on.
- A notification row (and toast) for each new decision that waits for A, and a count in the top bar.
- A threshold per project, using A's four steps (d38). Under it Claude takes its own recommendation, and the choice is still recorded.
- Claude's calls since A last looked, where A agrees or overrules; an overrule goes back to that session as A's answer.
- `decisions_calls`, a Claude tool the harness reads to summarise the calls.
- Answers reach Claude through `inout hook` only (d20).
- A's existing decisions come with it, and the mod keeps working outside InOut on the same store.

## Non-goals

- The harness, projects as the harness design has them, workstreams and the home page (`docs/superpowers/specs/2026-12-04-projects-and-harness-design.md`). The plugin is shaped so they fit, and what the harness asked for (`.superpowers/coordination/projects-harness-to-decisions-plugin.md`) is covered.
- Typing into a tab.
- The mod's other pieces, on the later list below.

Anti-goals: anything that disturbs a draft A has half-written, any choice Claude makes without leaving a record, and anything leaving the machine without A (d38).

## From the mod

Carried: the store and its file format, the tools `decisions_add`, `decisions_list`, `decisions_answer`, `decisions_update` and `decisions_get` (`decisions_get` is how Claude reads an answer, d54), the pane's list (without the session card, d31) and its decision screen, including asking about a decision with the reply from the main session.

**The later list**, each built only if A misses it: the Session page and `decisions_session`, pull request checks, fork and quick-model replies (and auto triage), parking, unsending, the assumptions batch, the thread screen, `decisions_search` and `decisions_related`, the problem writer. The mod still does all of these outside InOut.

## How answers get back to Claude

Through `inout hook` only (d20). The plugin never types into a tab. This part is built (host tasks 1 to 4).

A host method, `claude/deliver`, lets a plugin leave text for one tab's Claude. The server keeps it in a queue per tab, and `inout hook` hands it over as Claude Code hook output:

| What Claude is doing | When it reaches Claude |
| --- | --- |
| Working (between tool calls) | The next PostToolUse hook adds it as `additionalContext` |
| Ending its turn | The Stop hook answers `{"decision": "block", "reason": ...}`, so Claude carries on. It only blocks when something is queued, so it can't loop |
| Idle at the prompt | With A's next message there: the UserPromptSubmit hook adds it as `additionalContext` |
| Starting (a resumed or reopened session) | The SessionStart hook adds it |

What's handed over is a prompt to read the records, not the answers (d54): "The person answered d3 and d4 in the decisions pane. Read each with decisions_get and act on them; don't ask again." The decision file stays the only copy. When the server hands the text to a hook it tells the plugin (`claude/delivered`), which marks the answers told; an answer is sent once that session reads it with `decisions_get`. Text queued for a session that has since changed (`/clear`) or a tab that closed comes back (`claude/undelivered`) and the answers go back to ready. Answers held for an idle Claude survive a restart: the plugin records `heldFor` on each and queues them again when it starts.

On an idle Claude, pressing send delivers nothing until A next types there (the cost A accepted with d20). The pane says so when sending, and the strip reminds A (d33). A question asked about a decision goes the same way and waits for the same thing.

## The threshold

Each project has a step (d38). The same four apply everywhere, and a new project starts on step 2:

| Step | Claude takes itself |
| --- | --- |
| 1 Ask me everything | nothing |
| 2 Ask about what changes the outcome | choices that are easy to undo |
| 3 Ask only about what's hard to undo | everything except what's hard to undo |
| 4 Auto | everything except what leaves the machine |

To apply it, `decisions_add` takes `impact`, one of:

| `impact` | Meaning | Example |
| --- | --- | --- |
| `easy-to-undo` | Can be changed later without anyone noticing | Which test library to use |
| `changes-outcome` | Changes what gets built or how it behaves | Whether expired sign-ins redirect or show a message |
| `hard-to-undo` | Deleting things, spending, a migration on real data | Dropping a column |
| `leaves-machine` | A push, a PR, a deploy, a message to people, a ticket update | Posting a summary to a partner's Slack channel |

This replaces the small/medium/big `stakes` in the earlier design. `impact` is required. A decision under the project's step is stored answered with its recommended option, section `claudes-call` and `decidedBy: "claude"`, and Claude gets back "Taken as your call under step 2: option 1, <label>. Carry on; A can overrule it." A task or a question is never taken (only A can do or answer them), nor a decision with no recommendation. Every choice is recorded either way.

Where the step is kept: the plugin keeps it per InOut project in its data folder, set from the pane (`t` in every-session view cycles the highlighted project's step). My call: when the harness exists it sets the same value through a host method rather than the plugin owning the setting; `decisions_list` tells Claude its project's step so it can say so.

## Every session's decisions

The pane opens on the decisions of the tab its window is on (d36: each window's pane follows that window's tab), as the mod's list. `tab` switches to every session: open decisions from every repository's store, grouped by InOut project, then by tab, with sessions that no longer have a tab under "closed" (mockup "Every session"). `enter` opens a decision, `g` goes to its tab. Answering a closed session's decision reopens it in a new tab with `claude --resume` (d34), and the answer reaches it at SessionStart.

The project of a decision comes from the tab it was added in (`mcp/call`'s `project`), stored on the decision. Decisions from before the plugin have none and show under their repository's name.

## Claude's calls

`C` in the pane opens Claude's calls since A last looked, newest first, across everything: the decision, the option taken, the reason, the step it was taken under, and its tab. For each one A presses `a` to agree or a number to overrule with another option (or `e` for something else, typed). An overrule is A's answer: the decision is stored answered by A (`overruled: true`, the call kept in its thread), and delivered to that session as "A overruled your call on d7. Read it with decisions_get and change course." Agreeing marks it `agreedAt`. Opening the list moves "last looked" (kept in the plugin's data folder); the top bar counts the calls since then.

## Around InOut

| Where | What |
| --- | --- |
| Tab badge | `◆ 3`: decisions waiting for A from that tab's Claude (d32); `↗` when only answers held for its next message remain |
| Strip | "2 decisions waiting · prefix D", "2 answers go with your next message" (d33) |
| Notification list and toast | A row for each new decision that waits for A, through `toast/show` with its tab ("Tab 3 asks: Which claim carries the partner id"). Several in one second become one row ("Tab 3 added 4 decisions"), which also keeps the plugin inside the 5 a second allowance |
| Top bar | `◆7 ◇3`: decisions waiting across everything, then calls since A last looked (8 columns). Clicking it opens the pane on every session |

Keys: `prefix D` shows the pane (my call; a direct key would need ctrl, alt or cmd, d561, and InOut's free ones are better left to A).

## Claude's tools

Under the `inout` MCP server, so Claude sees `mcp__inout__decisions_add` and so on: the mod's `decisions_add`, `decisions_update`, `decisions_list`, `decisions_answer` and `decisions_get`, with the mod's arguments and answers, plus:

- `decisions_add` takes `impact` (above), required.
- `decisions_calls` (read-only): decisions taken as Claude's call since a time (default the last 24 hours), optionally for one project, newest first, with the option taken, the reason, the impact, the step, the tab and session, and whether A has agreed or overruled. For the harness to summarise.

Each call arrives with the tab, Claude session id, project and folder, so the tools know whose decision it is.

## Pieces

- **The plugin** is a Go program (d21) in its own repository (`git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`), installed with `inout plugin install`. One binary: `serve` (store, tools, threshold, delivery, badges, toasts, top bar), `pane` (the panel, Bubble Tea, a copy per window) and `hook` (its own Claude Code hooks).
- **The store** is the mod's: one JSON file per decision under `~/.claude/decisions/<repository>/`, read and written in the same format, with fields added and none changed (d25). New fields: `impact`, `project`, `tab`, `decidedBy`, `step`, `overruled`, `agreedAt`, `heldFor`, `toldAt`.
- **Host changes**, built on this branch: `claude/deliver` and the hook side, plugin instructions for Claude (d27), a panel per window. Still to build: plugin hooks (d49), below.
- **The mod** stands down inside InOut tabs when the plugin is installed (d22). Outside InOut it works as now.

## The plugin's own hooks (d49)

A manifest can declare Claude Code hooks; `inout install-claude` adds `inout plugin-hook`, which runs each plugin's command for its events within the plugin's own time limit (`inout hook` still never waits on a plugin). `decisions hook` reads the store itself:

| Event | What it does |
| --- | --- |
| PreToolUse on `AskUserQuestion` | Stores each question as a decision and turns the dialog down: "Added to the decisions pane as d5-d6. The person will answer there and the answers arrive with a hook; carry on with other work." |
| Stop | When the last message asks questions in chat, sends Claude back with the mod's nudge to use the pane, once per message |
| SessionStart | Adds the list of open decisions for that session |

Built last, since the vision doesn't depend on it.

## How it looks

Mockups: https://claude.ai/artifact/PSNPFyWuuivZ1G749pyd5q. "Main" and "Pane option A" show the pane on one tab, "Everything" the every-session view, "Calls" Claude's calls, "Badges" the tab badge and strip. A chose the mod's list without its session card (d31), `◆ 3` (d32), and being told about held answers when sending with a strip reminder (d33).

## What Claude is told

The plugin's `instructions.md` reaches Claude through `inout mcp` and at SessionStart (d27): the mod's rules for using the pane, less the parts about tools on the later list, plus the threshold: "Give every decision an honest impact. Under your project's step it's taken as your call and recorded; A can overrule it."

## Testing

Go tests for the host changes, run by `make test`. The plugin's own tests: the store against copies of the mod's JSON files, every tool and refusal (the mod's tests as the checklist for those carried), the threshold table, delivery, overrules, toasts and the top bar with a fake host, and the pane's screens through Bubble Tea's test helpers. An end-to-end test installs the plugin into a server with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temporary folders. Nothing runs against A's live InOut.

## Claude's calls in this design

- `impact` with four values, mapped onto d38's steps, replaces `stakes`.
- A go-ahead can be taken at Auto when its impact is below the line, as d38's Auto reads ("everything except what leaves the machine"); a task, a question or a decision with no recommendation never.
- The step is kept per InOut project by the plugin until the harness takes it over.
- `prefix D` for the pane, `tab` for every session, `C` for the calls.
- Plugin hooks (d49) are kept, built last.
- Subagents aren't stopped from adding decisions (the plugin can't tell them from the main session through `inout mcp`).

## Open Questions

- When the harness's projects arrive, does the step move to them as is, or per workstream?
- Does the harness want A's past overrules as well as the calls, to learn which kinds A overrules?
