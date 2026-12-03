# Decisions plugin design

This document outlines how the decisions mod (`~/claude-decisions`, a Claude Code mod) becomes InOut's first real plugin, and the host changes it needs. It's written for a builder to plan from. The plugin system it builds on is `docs/superpowers/specs/2026-12-04-plugins-design.md`.

A first draft, written while A answers the choices in the decisions pane (d20 to d27). Where an answer is still open, this document follows the recommendation and says so, so it can change.

## Why

A uses InOut every day and switched to it on 4 December. The decisions pane is the thing A misses most from Claude Code's own UI, and the roadmap ("Projects and the harness") wants decisions to become InOut-wide: every session's decisions in one place, a row in the notification list for each new one, a threshold for how much an agent brings to A, and a list of Claude's own calls A can agree with or overrule. None of that fits inside a Claude Code mod, which only sees its own session.

## Goals

- Claude's questions and decisions go into a pane docked in InOut, answered by number, and sent back to the Claude that asked.
- The pane opens on the tab A is on. Every session's decisions are one key away.
- A new decision anywhere gets a row in InOut's notification list, a toast when it's on another tab, a badge on its tab and a count in the top bar.
- A threshold per project (per workstream once those exist) decides which choices Claude takes itself. Every choice is still a decision record, marked as Claude's call.
- A list of every call Claude made since A last looked, across sessions, where A can agree or overrule. An overrule goes back to that session as A's answer.
- The harness (when it comes) can read those calls through a Claude tool.
- A's existing decisions come with it.

## Non-goals

- Everything the mod does on day one. Quick-model and fork replies in a discussion, the assumptions batch, and the Session page's pull request checks come after the first version (pending d24).
- Workstreams themselves, the harness, and the home page. The plugin is shaped so they fit.
- Redirecting Claude's AskUserQuestion tool into the pane. The rules tell Claude not to use it (d27).

Anti-goals: anything that types over a draft A has half-written, and any choice Claude makes without leaving a record.

## How answers get back to Claude

This was the spec's main Open Question. Pending d20, the answer is: hook first, typing only into an empty prompt.

A new host method, `claude/deliver`, lets a plugin leave text for one tab's Claude. The server keeps it in a queue per tab. `inout hook`, which Claude Code already runs for every PostToolUse, Stop and UserPromptSubmit in an InOut tab, asks the server for anything queued and prints it as Claude Code hook output:

| What Claude is doing | What happens |
| --- | --- |
| Working (between tool calls) | The next PostToolUse hook prints it as `additionalContext`, so Claude reads the answers mid-turn |
| Ending its turn | The Stop hook answers `{"decision": "block", "reason": <the answers>}`, so Claude carries on with them instead of stopping |
| Idle, prompt empty | Nothing would run a hook, so the plugin types the answers into the tab with Enter (`tab/send` under a new rule, below) |
| Idle, A has a draft | Held. The next UserPromptSubmit (A sending the draft) prints them as `additionalContext`. The strip says "2 answers go with your next message" |

Whether the prompt is empty is read from the tab's screen: Claude Code's input box with nothing after its `>`. If that can't be told, the plugin holds the answers rather than type.

`claude/deliver` returns straight away with whether a Claude is running in the tab. What's queued and not yet picked up is dropped when the tab's Claude session changes (a `/clear`) and the plugin is told, so it can mark those answers ready again.

The typing rule is the spec's proposal, widened for the global list: while handling something A did (`command/run`, `popup/answered`, or a new `panel/action` the pane's process sends through its plugin), a plugin may type into the tab that action names, once, within 5 seconds. The pane's send screen names the target tab, so sending to a session on another tab from the all-sessions list works too. `mayTouch` stays as it is for typing from a tool call.

The same route carries a question A asks in a decision's discussion (to the main session), and an overrule from the calls list. The message board in the roadmap needs it too ("every other session in the project is told about it at its next turn").

Hook output has to be printed within `inout hook`'s one second, so the server answers the hook call with whatever is queued; it never waits on the plugin. The Stop hook only blocks when something is actually queued, so it can't loop (Claude Code also stops a run of blocks after eight in a row).

Also considered: Claude Code's cross-session inbox (`CLAUDE_CODE_MESSAGING_SOCKET`), which reaches an idle Claude without typing. Messages there arrive labelled as coming from another session and can't approve anything, so a "yes" to a go-ahead wouldn't count as A's. Set aside for answers; it may suit the message board.

## Pieces

- **The plugin** is a Go program in its own repository (`git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`), installed like tally with `inout plugin install`. One binary, two modes: `serve` (the plugin process: the store, Claude's tools, badges, delivery) and `pane` (the panel, a Bubble Tea program in InOut's colours). The pane talks to `serve` over a Unix socket in the plugin's data folder. Pending d21.
- **The store** is the mod's: one JSON file per decision under `~/.claude/decisions/<repository>/`, read and written in the same format, with new fields added and none changed (d25). The mod outside InOut and the plugin inside it see the same decisions.
- **Host changes** in InOut, on this branch: `claude/deliver` and the hook side of it, the action rule for `tab/send`, a `panel/action` route so the pane's process can say "A did this", and plugin text in `inout mcp`'s instructions and the SessionStart note (d27).
- **The mod** stands down inside InOut tabs when the plugin is installed, so Claude never sees two sets of tools (pending d22). Outside InOut it works as now.

## Claude's tools

Under the `inout` MCP server, so Claude sees `mcp__inout__decisions_add` and so on. The same as the mod's (`decisions_add`, `_update`, `_list`, `_answer`, `_session`, `_search`, `_get`, `_related`), with:

- `decisions_add` takes a required `stakes`: `small` (easy to undo, affects nobody else), `medium`, or `big` (hard to undo, customer-facing, security, money). It applies the project's threshold (below).
- `decisions_calls` (new, read-only): every decision taken as Claude's call since a time, across every repository and session, newest first, with the option taken, the reason, the stakes, the tab and session it came from, and whether A has agreed or overruled it. For the harness to summarise, and for any Claude A asks "what did you decide while I was away?".

Each call arrives with the tab, Claude session id, project and folder (`mcp/call`'s params), so the tools know whose decision it is without Claude saying.

## The threshold

Pending d23. Four levels, set per project from the pane:

| Level | Claude takes itself |
| --- | --- |
| Ask about everything | nothing |
| Take small calls (default) | `small` |
| Take small and medium | `small`, `medium` |
| Auto | everything |

`decisions_add` checks the decision's stakes against its project's level. Under it, the decision is stored as answered with the recommended option, section `claudes-call`, `decidedBy: "claude"`, and Claude gets back "Taken as your call: option 2. Carry on; A can overrule it from the calls list." A go-ahead, task or question is never taken this way: Claude can't approve its own action or answer for A. A decision with no recommendation can't be taken either.

Before workstreams exist the level is kept per InOut project in the plugin's data folder (d26). Each decision records its project, so the setting can move to workstreams later.

## The pane

A panel docked right (`prefix D`, `ctrl+shift+d`), driven by the keys the mod uses, so A's habits carry over (`enter`, numbers, `a`, `c`, `p`, `s`, `b`, `u`, `h`, `esc` back to the tab).

- **This tab** (what it opens on): the decisions of the Claude session in the tab A is on, grouped as the mod groups them, with the session card at the top. It follows A from tab to tab (`window/focus`).
- **Everything** (`tab` in the pane): every session's open decisions, grouped by project then session, waiting ones first. Enter on a session's heading goes to its tab.
- **Claude's calls** (`C`): every call Claude made since A last looked, newest first: what it chose, why, the stakes, and the tab. `1` agrees, `2` overrules (opens the decision to pick another option or type one), and the overrule is sent to that session. Opening the list counts as looking.
- **A decision**, **the send screen** and **the Session page** as in the mod, with conditions, parking and unsending. Sending names the tab it goes to.

Discussions in the first version send A's question to the main session over the same delivery route, and Claude answers with `decisions_update` or a reply the plugin catches from the next Stop event's transcript. Pending d24.

## Around InOut

| Where | What |
| --- | --- |
| Notification list | A row for each new decision that waits for A, through `toast/show` (which already records into the list): "d31 · Where share links live · Decisions plugin" |
| Toast | The same line, in windows not on that tab |
| Tab badge | `◆ 2` on a tab whose Claude has 2 decisions waiting, `● ` when there's an unread reply |
| Strip | "2 decisions waiting · prefix D", or "2 answers go with your next message" |
| Top bar | Open decisions across everything, and unseen calls, in the top bar's plugin slot (being built on `plugins-topbar`) |

## What Claude is told

Pending d27. A plugin adds a paragraph to `inout mcp`'s server instructions (a new `instructions` file in the manifest) and to the note `inout hook` prints at SessionStart. The decisions plugin's paragraph is the mod's rules section, cut to what still applies, plus the threshold ("this project takes small calls itself: give stakes honestly").

## Testing

Go tests for the host changes, run by `make test`. The plugin has its own tests: the store against the mod's own JSON files (copied in as fixtures), the threshold, delivery, and the pane's screens through Bubble Tea's test helpers. An end-to-end test installs the plugin into a server with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temporary folders and drives a fake Claude tab. Nothing runs against A's live InOut.

## Left to the builder

- The plugin's package layout and the pane's exact look (drawn as a mockup for A first, as InOut's look was).
- How `serve` and `pane` talk over their socket.
- The wording of the notification row and toasts.

## Open Questions

- d20 to d24 in the decisions pane. This document follows the recommendations until they're answered.
- Should `decisions_session` stay in this plugin? Stage 4's summary plugin keeps "Claude's record of each session", which overlaps with the Session page.
- How the harness asks for "the calls that matter": is `stakes` enough, or does it want A's past overrules too?
