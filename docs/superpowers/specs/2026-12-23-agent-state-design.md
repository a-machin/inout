# State from any agent

This is how a tab running Codex, or any other agent that says what it's doing, shows it: working, needs you, finished or failed. It also covers when InOut may press Enter there. The signal's format is in `2026-12-23-agent-signal-design.md`, and what happens to saved output on a restart is in `2026-12-23-old-terminal-questions-design.md`.

## Where a state comes from

In order, best first:

| Source | What it is | Used in |
| --- | --- | --- |
| Claude's hooks | as now | a tab whose kind is `claude` |
| The signal | OSC 7501, printed by the agent. Codex does this by itself | every other tab, a shell with Codex typed in it included |
| `inout report` | a command an agent's hook or a person's script runs | every other tab, when the signal says nothing |

A Claude's tab never takes the last two, so nothing about it changes. A `claude` typed in a shell is a Claude's tab from its first hook. When it ends, whatever it printed is forgotten.

`doing(record)` gives a tab's state whichever source it came from, as the same `claude.Session` the rest of InOut already reads. For a Claude that's the record's own. For another agent it's made from `record.Said`, and it has no conversation, process or transcript, so nothing mistakes the agent for a Claude. Flags raised with `inout look` are carried over, as they already work in any tab.

| Said | Shown as |
| --- | --- |
| working | `working` |
| blocked | `needs_you`, with its message, or what kind of answer it wants |
| done | `done` |
| error | `error`, with its message as the reason |
| paused (`inout report` only) | `paused` |
| idle | nothing, but known to be idle |
| nothing | nothing, and never taken for idle |

Parts of an agent that are still working when its own turn is over (the signal's child records) show as `working` with a count, as a Claude's background work does. It's told as finished once they are.

A turn that ends as "stopped" (Codex after Esc goes straight to idle) shows nothing and makes no news, as nothing says whether it was cancelled or finished.

## Where it's kept

In memory only (`TabRecord.Said`, not saved). After InOut restarts, the holder replays the last 8 MB of output and the signal in it gives the state back, marked as said before. That state is shown but isn't news: no notification, no toast, and it isn't enough to press Enter on.

What a restart loses:

- a state given with `inout report`, until the next report
- when the state began, so no time is shown beside it
- the signal, if over 8 MB has been printed since. The tab then shows nothing

## When a program ends

When the shell has the terminal again, working and needs you are cleared, and done and error are kept so that `make; inout report done` can be found later. The kernel is asked which program has the terminal, as the holder's answer can be seconds old. It's checked every 2 seconds. Enter in that shell then clears what was kept.

An agent's own tab closes when the agent exits, as now.

## No wait before showing finished

There isn't one. Codex reports only when its state changes and says done once a turn. A wait would delay every notification to guard against something Codex doesn't do. Instead the same news from one tab (the same question, for needs you) isn't told twice in 5 seconds, so an agent that flickers can't spam notifications.

## Does InOut answer "do you support this?"

Yes, except in a Claude's tab, as an answer switches on Claude's own reports. A question that arrives before the server has said which it is waits for that. A Claude typed by hand gets an answer and its reports are ignored from its first hook.

## `inout report`

```
inout report working|needs_you|done|error|paused|idle ["<message>"] [--session <id>]
inout report --session <id>
```

It's about the tab it runs in, always. The server checks that the process calling really runs in that tab, so setting `INOUT_TAB_ID` to another tab's id is refused. So is one from a Claude's tab. The message is shown for `needs_you` and `error`. `--session` is the agent's own conversation id, saved as `TabRecord.AgentSession` for resuming.

## Pressing Enter

In a Claude's tab and a plain shell nothing changes. In another agent's tab, and a shell with one running in it, Enter is pressed only when all of these hold:

- its state is idle, done, error or paused
- it said so since this InOut started, not in replayed output
- what it said isn't from before the last Enter. A state from `inout report` has to have been sent since, however long that takes. The signal comes by itself, so there it's enough that the agent has been seen at work since, or that 2 seconds have passed. Going from done to idle doesn't count as being at work, as Codex does that when it takes the result as seen
- nothing is half typed there
- it has bracketed paste on

It's checked on the tab's input goroutine, reading the terminal's own state there rather than the server's copy. When one doesn't hold, the text is typed without Enter and the answer says why. A program in a shell counts as an agent from the first time it says something until the shell has the terminal again, even if it takes its state back, as Codex does while an editor is open. Before that it's a program like any other.

Two cases type nothing at all: the agent is asking something, or it has no bracketed paste and isn't known to be idle or finished, as one letter could answer a menu. The user's own keys aren't held back by any of this.

Forum posts wake another agent's session under the same rules. If they don't hold, the post waits until the state next changes to one where they do.

## Which start of the agent it is

Each start of an agent's program gets `TabRecord.Run`, a new id. A tab it opens has it in `OpenedBy.Run`, and that's what lets the agent type into and close it. It counts only while the tab's kind is still `agent`, so a shell the tab comes back as, or anything started in it, can't use it.

## Closing a project

An agent that's working, asking, failed or paused holds `project_close` back as a Claude does. A command that failed in a shell now at its prompt doesn't. One whose state isn't known needs `confirmed`. `projects_list` counts these sessions, and those waiting.

## Not in this

- Main agents stay on Claude.
- Plugins aren't told another agent's state: `claude/state` and the `tab.claude` context mean Claude.
- Nothing is read off the screen, and no hooks are installed for Codex.
