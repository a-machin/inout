# Sleeping sessions

23 December 2026. Off by default.

A Claude that has sat idle for a day still holds about 126 MB, and its `inout mcp` and `inout deliveries` about 25 MB more. On 23 December 66 of 83 Claudes weren't working and held 9.3 GB. This stops the Claude of a session idle for `sleepAfterHours` and starts it again when it's needed. The tab, its place, name, project and conversation stay as they are.

## What happens

`sleepAfterHours` in settings.json (0, the default, is never; 168 at most) also has a row on the settings page. Every five minutes the server looks for sessions to put to sleep. For each, the tab's program is ended and a small shell that only waits takes its place, the way a reload restarts a tab. `list_tabs` gives its state as `asleep`.

It wakes, with `claude --resume` as its role again, when:

- a window shows the tab
- a forum post names it, if its Claude had finished a turn. That is the rule for waking a session that's awake, and the post is typed in once it's back
- a plugin has text for it that you can see, such as an answered decision
- a session tries to type into it. That call fails and says to try again shortly

## What never sleeps

- a session that's working, waiting on you, blocked on a decision, or flagged and not prompted since, whether or not you've seen the flag
- one a window shows, or with something half typed in it
- one with a menu or question of Claude's own on screen, such as `/model` or how to resume
- the harness and every project's main agent, as cards and posts go to them
- one with a float open
- one with a process under it that it started itself (more than a minute after its Claude started, `inout`'s own aside)
- one whose transcript shows it ever set a timer or a watch (`ScheduleWakeup`, `CronCreate`, `Monitor`, a `watch` tool), as those end with the process
- one whose Claude has moved to another conversation (`/clear`, `/resume`), as what it left running or scheduled in the one before isn't in its transcript
- one whose conversation isn't on disk, or whose Claude was started by hand in a shell

A session resumed after a restart and not used since has no state from its hooks. It counts as idle from when the server last saw its screen change.

## Part way through

- **InOut stops while a session is going to sleep.** The tab is marked before its Claude is told to end, and the next server starts it again, awake. A reload cut short the same way comes back too.
- **A post comes while its Claude is ending.** Nothing is typed into it. Once it's asleep the post wakes it.
- **InOut stops while a session is waking.** That it's waking is saved with the tab, so the next server types the post once its Claude is up.

## What it costs

Claude Code can ask how to resume a long, old conversation ("Resume from summary" or the full session). Its docs give no way to turn that off. InOut flags the tab when the question comes up and types nothing until it's answered, so a post to such a session waits for you.

Opening a sleeping tab takes as long as `claude --resume` does. Another Claude can't reach a sleeping session with SendMessage. No extra tokens: Claude's cache lasts an hour, so a session idle for longer reads its conversation in afresh either way.
