# Decisions revamp: notifications you can act on

This document covers the revamp of InOut's decisions, which started from A's report on 9 Dec ("decision sending doesn't work and ctrl+x tab doesn't switch to the decisions pane like this says") and grew into A's ask to make decisions "amazing". It builds on the decisions plugin design (`2026-12-04-decisions-plugin-design.md`) and changes only what's below.

The mock-up is at https://claude.ai/artifact/DBYXYSSEQ6n3SeR3stgX8F, and the research behind it (A's own feedback, other tools, decision research) is at https://claude.ai/artifact/GqZqHG1VARFcF89RkmSrVa. Both are drawn, not captured from a build.

## What was wrong

Found by reading the code, the decision files and the session transcripts (no live repro against A's InOut):

- **The hint was from the wrong product.** "5 answers not sent · ctrl+x tab, then s open" is the old Claude Code decisions mod's line (`decisions@claude-decisions`, `hooks/band.tsx:13`). The mod was meant to stand down inside InOut tabs (d22) and never did, so every InOut Claude tab runs both the mod and InOut's decisions plugin, with two panes, two sets of tools and one shared store.
- **ctrl+x is InOut's copy-mode key** (`internal/keys/keys.go:172`), so Claude never sees it.
- **"Not sent" counted answers already handed over.** InOut hands answers to Claude as a pointer at the next hook and marks them told; they only become sent once that Claude reads each with InOut's `decisions_get`. Both hints count told answers as not sent, and `s` would send them again.
- **InOut's send is invisible and waits for an idle Claude.** The pointer goes in as hidden hook context, and an idle Claude fires no hooks, so d76-d80 sat for about 6 minutes until A next typed in that tab.
- **`s` can do nothing without saying so**: when the pane isn't attached to a Claude tab (`pane/send.go:32`), and in every-session view on a session that's still open.
- The old mod and InOut's pane can each send the same answer.

Beyond the bug, A's own answers show what else falls short. About ten answers since 11 Nov are some form of "I don't understand this one - explain it more". A has asked to see what's outstanding everywhere "like notifications" (3 Dec), to get up to speed without reading the session, to send just the decision they're on, and for something better designed than "viewing another markdown file".

## What A decided

| | Decision |
| --- | --- |
| d89 | ctrl+shift+d is the one key for decisions, from anywhere. Prefix D stays. |
| d90 | Answers count as sent once they're handed to Claude. A wants to see in the Claude session that they went. |
| d91 | A small Claude Code plugin that InOut provides submits sent answers into the session as a visible prompt. |
| d104 | The notifications-style overlay is part of this revamp, not a follow-up. |
| d106 | Picking a decision opens it in a floating panel; one key docks it as today's page. |
| d110 | Confirming an answer sends it straight away, with a 5-second undo. |
| d111 | A check that each decision makes sense goes in before it reaches A (as chosen in d56). |
| (chat, 9 Dec) | A decisions dashboard: what was decided and what came of it, drawn as a flow; clicking a box shows the full decision record. |
| d114 | Built as a planned project across several sessions. |
| d100 | Each session builds subagent per task, with a review before the next task. |
| d116 | The dashboard is a tab in InOut. |
| d118 | This design is approved. |

From A's comment on the mock-up: the panel has to say what the session is about, because a decision on its own lacks the context to make a call.

## Goals

- A decision reads clearly to someone who wasn't in the session, the first time.
- A knows something is waiting without being interrupted, and sees everything outstanding, the current tab first, with one key.
- Answering takes a couple of keys and doesn't leave what A was doing.
- A sees the answer arrive in Claude, straight away, idle or not.
- A can look back at what was decided and what came of it.
- Inside InOut tabs there is one decisions product. `s` and every other key never do nothing silently.

Non-goals: answering from the phone, snooze, Claude settling decisions on a timer, changing the threshold or Claude's calls, the mod's behaviour outside InOut.

Anti-goals: anything that pops up over A's work for a new decision; pre-selecting an answer on a decision that's hard to undo.

## Approaches

For getting answers into the session (d91):

| | What | Why not |
| --- | --- | --- |
| **Small Claude plugin from InOut (chosen)** | A Claude Code mod in InOut tabs listens for InOut's deliveries and submits each as a prompt. | |
| Hooks plus a visible line | Keep the hook delivery and print a notice. | An idle Claude still waits until A types. |
| Old mod sends in InOut too | Keep the mod's pane and send in InOut tabs. | Two products owning one job, which caused today's confusion. |

For drawing the overlay and the floating panel (my call):

| | What | Why not |
| --- | --- | --- |
| **The plugin's own program in a float (chosen)** | The decisions plugin opens a space tab (a float over the current tab, `space/open`) running its Bubble Tea program in overlay mode. The overlay and the panel are two views of that one program. | |
| InOut's drop-down lists | The list type the notification list uses, filled by the plugin. | Rows are one line of plain text with no group headers, no colour inside a row and no right-aligned text (`internal/app/pluginlist.go:209-248`), so the session summaries and impact markers wouldn't fit without changing InOut's list for everyone. |
| Docked pane only | Keep today's pane, restyled. | It's the full-page step A wants to get away from. |

For the dashboard (d116):

| | What | Why not |
| --- | --- | --- |
| **A tab in InOut (chosen)** | The plugin opens a full tab running its own program in dashboard mode (`tab/open` with `kind: "command"`, which the plugin already calls in `reopen.go:170-177`). The flow is drawn in text, one decision per row, branches indented. | |
| A page in the browser | InOut serves a local page with a real flow chart. | A local web server is a bigger change to InOut, and it takes A out of the terminal. |

## The design

### 1. Sending you can see (approved earlier as d98)

**The InOut prompt plugin.** A Claude Code mod, `inout`, kept in this repo under `claude-plugin/` and installed with InOut. InOut adds its folder to `CLAUDE_CODE_PLUGIN_DIRS` in every tab's environment (`programEnv`, `internal/holder/holder.go`), so only Claude sessions inside InOut tabs get it. It does nothing unless `INOUT_TAB_ID` is set.

At `session.start` it spawns `inout deliveries watch --session <id>`, which stays connected to the InOut server and prints one JSON line per delivery for its tab. For each line it calls `$.prompt.submit({ text })`. When the submit resolves without `drop`, it runs `inout deliveries ack <id> --went`; on `drop` or a failure, `--back`. It re-spawns the watcher if it exits, and after `/clear` it passes the new session id.

What A sees in the session: a row "Prompt from the inout plugin" with "The person answered d89 in the decisions pane. Read it with mcp__inout__decisions_get and act on it; don't ask again." Mid-turn, it runs when the current turn ends.

**Spike first (my call).** Nobody has checked when `$.prompt.submit` resolves or whether the caller learns of a `drop`. The first task is a throwaway mod that submits mid-turn and while idle and logs when the promise settles and with what. "Went" is the promise settling without `drop`; if it only settles at turn end, the ack comes from the row appearing instead. Questions about a decision keep their reply capture keyed to the Stop after the ack, so the ack has to come before that turn's Stop; the spike checks this too.

**Only what A sends goes to the watcher (my call).** `claude/deliver` gains a `visible` flag, set on answers, overrules, questions and "not needed". The plugin's own check notes stay unflagged and go in as hidden context at the next hook.

**InOut server.** `deliveries/watch` and `deliveries/ack` ops and the `inout deliveries watch|ack` commands. When a watcher is connected for a tab's current Claude session, visible text goes to it straight away; `--went` sends `claude/delivered`, `--back` sends `claude/undelivered`. With no watcher (an older Claude Code, a tab started before the change) the hook path works as today, and `claude/deliver` replies `{"queued": true, "watching": false}` (`watching` is added next to today's `queued`, `internal/server/deliver.go:144`; an added field needs no plugin API version change) so the plugin can say "It goes with your next message in tab 3."

**Handed over counts as sent (d90).** An answer with `toldAt` is sent as far as the strip, the overlay and `s` are concerned. The stored state stays `ready` with `toldAt` until Claude reads it (my call), which keeps the `/clear` carry-over working (`deliver/deliver.go:466-475`). The pointer names `mcp__inout__decisions_get`.

**The old mod stands down** when `INOUT_TAB_ID` is set and `~/.local/share/inout/plugins/decisions` exists (d22): no band, pane, tools or hooks. Outside InOut it works as now. It needs a release of the mod, which waits for A's yes. **Order (my call):** the release is part of the first piece and is asked for before the overlay merges, because until it lands both products run in every InOut tab and both send answers. InOut's session tool (part 2) writes the mod's record format, so the two writing the same file in the meantime does no harm. The spike also confirms `CLAUDE_CODE_PLUGIN_DIRS` works in Claude Code 2.1.339.

### 2. Every session keeps a record (needed by 3 and 4)

The panel's context box (A's comment on the mock-up) comes from a session record: a title, a two-line summary, a "now" line, and the plan steps. Today only the old mod writes one (`session-<id>.json`, `~/claude-decisions/hooks/session.ts:25-37`), and InOut's plugin only reads its title (`tools/get.go:75-88`). Once the mod stands down, nothing would write it.

- InOut's plugin gains `decisions_session`, the same fields as the mod's tool, written to the same `session-<id>.json` so existing records keep working.
- The tool instructions ask Claude to call it at the start of real work and when the plan or focus changes, as the mod's do.
- Each decision also records whether Claude is blocked on it or carrying on. A new optional field on `decisions_add`, `waiting`: `blocked` or `carrying-on`, with a line saying what's blocked.

### 3. The overlay

ctrl+shift+d opens the overlay from anywhere: in Claude, in a shell, in the tab bar. Pressing it again, or esc, closes it and gives the keys back. Prefix D still opens today's docked pane.

- **Where it sits:** near the top centre of the window, as wide as the content needs up to most of the window, over whatever tab A is in. Today's space tabs can't do this: they always fill a fixed box 8% in from the sides (`internal/app/float.go:24, :222-232`) with a row of space tabs and a row of keys, which would look like a full page again. **My call:** InOut gets a new kind of float for plugins, a popover: top centre, sized to what the plugin asks for, with no space-tab row, taking the keys while open and giving them back when it closes. The decisions plugin declares it in its manifest. Other plugins can use it too.
- **Sessions whose tab has closed** are listed under "closed", as the every-session view does today. Enter and `s` on one reopen the session in a new tab and send, the way the every-session view already does for closed sessions (`reopen.go`) (my call). A tab that now holds a different Claude session counts as closed for this.
- **What it lists:** every open decision across InOut, grouped by session. The tab A is in comes first, then the others by most recent decision. Each group starts with the tab number and name and the session's summary line. Each row shows the id, the title and either an impact marker (easy to undo, changes outcome, hard to undo, leaves machine) or its state (answered, being checked). Below the sessions, a group "Claude's calls since you last looked" (from `calls.Since`, `calls/calls.go:30`).
- **Keys:** up/down move; enter opens the panel; `s` sends the selected session's ready answers; `o` goes to that session's tab; `g` opens the dashboard; esc closes.
- **The strip** shows a count, never a pop-up: "◆ 4 decisions (1 here, 1 hard to undo) · ctrl+shift+d". A new decision only changes the count.

### 4. The floating panel

Enter on a row turns the overlay into the panel for that decision, in the same float. From top to bottom:

1. The impact marker, tab and id.
2. The context box: what the session is for (its summary), what it's doing now (its "now" line or current plan step), and whether Claude is blocked or carrying on.
3. The title, then one line on why it needs A (the impact check's reason, already stored).
4. The scenario.
5. Every option, shown in full by default (A asked for full by default, 11 Nov): label, pros, cons, why not.

**Impact changes the behaviour (my call, from the research on defaults and automation bias).** For easy-to-undo and changes-outcome decisions the recommended option is already selected, so enter answers it. For hard-to-undo and leaves-machine decisions nothing is selected, the recommendation is marked but not picked, and the option shows what it will run where Claude gave that.

**Keys, the same on every decision:** `1`-`9` pick; enter sends; `c` adds a condition or A's own answer; `a` asks Claude about it; `x` marks it not needed; `p` docks it as today's page; esc goes back to the overlay.

**Send on confirm, with undo (d110).** Enter sends that one decision. The plugin holds it for 5 seconds before queuing it (InOut has no call to pull a queued delivery back, so the window lives in the plugin, before `s.queue` in `deliver/deliver.go:189`). The float goes back to the overlay, and the strip shows "Sent d112 to tab 3 · u undo (4s)". `u` in that time puts it back to answered-not-sent. `s` in the overlay uses the same 5-second hold. `u` is a key of the overlay, not a global one: if A closes the overlay inside the window, the send still goes ahead when the time is up, and opening the overlay again within it shows "Sent d112 to tab 3 · u undo (2s)" at the top (my call; a global undo key would need temporary key bindings InOut doesn't have, `internal/plugin/manifest.go:91`). If `decisions serve` restarts during the hold, the answer goes back to answered-not-sent.

**Asking (`a`).** The question goes in through the same visible prompt as an answer, so Claude replies straight away. The reply is captured as today and shows under the decision in the panel.

**Not needed (`x`).** Marks the decision withdrawn by A, and a visible line tells Claude "The person marked dN as not needed."

### 5. The check before a decision reaches A (d111)

When Claude calls `decisions_add`, the plugin runs a clarity check before the decision shows up anywhere. It reuses the existing haiku runner (`check/check.go:109`, `claude -p --model haiku ...`).

- **What it checks:** that the scenario is a concrete example of what happens, not an abstract property; that the title is plain words, not code names; that no ticket, PR or decision number stands alone as the thing being talked about; that a choice has more than one real option; that it isn't a repeat of a decision A has already answered in this repo (the check is given the titles of answered decisions from the last 14 days); and that the session has a record (part 2).
- **What happens (my call):** `decisions_add` stores the decision straight away in a new `checking` state, which the overlay shows as "being checked" and the strip doesn't count. The tool call then waits for the clarity check, up to 20 seconds. If it passes, the decision becomes open and the call returns its id as today. If it fails, the decision is marked withdrawn by the check (kept, so the dashboard can show it) and the call is refused with the reason, as the tool already refuses missing fields; Claude rewrites and adds it again. Claude is mid-turn when it adds a decision, so no delivery is needed. If the check doesn't answer in 20 seconds, the decision becomes open marked "not checked", rather than blocking Claude.
- The impact check stays as it is: in the background after the add, with its own queue (`check/check.go:35, :211`).

### 6. The dashboard and the full record

`g` in the overlay opens the dashboard as a full tab.

- **Left:** pieces of work with their decision counts, this week first (grouped by InOut project and session), and filters for A's answers, Claude's calls and superseded decisions.
- **Top:** counts for the selected piece of work: decisions, A's, Claude's calls, overruled, typical wait.
- **Right, the flow:** each decision is a box, flowing into A's answer (with any condition), then into what came of it: what Claude did, commits, and the decisions it led to. Claude's calls are dashed boxes.
- **The full record:** clicking a box, or enter on it, opens the whole decision over the flow: the question as it was put, the session context at the time, every option with pros, cons and why not, the recommendation, A's answer and condition, the conversation about it, when it was sent and read, and what came of it. esc goes back; up and down step through decisions.

**What came of it (my call).** Nothing links a decision to its outcome today. The delivered prompt asks Claude, once it has acted on an answer, to record what came of it with a new `decisions_outcome` tool: a line on what it did, and any commit hashes or files. "Led to" comes from `dependsOn` and `supersedes`, which Claude already sets. A decision with no outcome yet shows "nothing recorded yet".

The context box needs the session record as it was when the decision was asked, so `decisions_add` stores a copy of the summary and "now" line on the decision.

## Constraints

- Nothing runs against A's live InOut in tests (`INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temporary folders). The live plugin's `bin/decisions` is not rebuilt.
- The mod API is Claude Code 2.1.339's. A's managed security plugin skips some mod hooks (`prompt.compose`, `prompt.context`); `prompt.submit`, `session.start` and `ui.render` get through.
- ctrl+shift+d doesn't clash with the harness keys (prefix space, ctrl+shift+h, prefix S, ctrl+shift+alt+h), now on main.
- Pushing, merging, installing and releasing the mod each wait for A's yes.

## Suggested split for the planner

| Piece | Depends on | Shapes it shares |
| --- | --- | --- |
| Sending you can see (part 1) | nothing | the `visible` flag and the `{"watching"}` reply on `claude/deliver` |
| Session records and outcomes (part 2, plus `decisions_outcome` and the copy on the decision) | nothing | the session record file and the new decision fields |
| Overlay and floating panel (parts 3 and 4), including InOut's popover float | 1 for sending, 2 for the context box | the popover float in the plugin manifest |
| The check (part 5) | 2 for "has a record" | the `checking` state, which the check work adds to the store and the overlay shows |
| Dashboard and full record (part 6) | 2 | |

## Left to the builder

- The exact JSON of a delivery line and the ack, the new tool fields, and the float's geometry.
- The wording of the check's prompt and the tool instructions, within what's above.
- Tests: Go tests for the server ops and fallback; the plugin's tests for sent-at-hand-over, the undo window, the check's refusal and timeout, and the overlay's ordering; `claude plugin test` for the mod with a fake watcher.

## Open Questions

- Should the prompt plugin hold off while A has a draft in Claude's prompt box? The docs suggest a plugin's submit doesn't touch the draft; not checked.
