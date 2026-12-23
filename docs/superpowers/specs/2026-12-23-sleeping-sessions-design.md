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

Nothing sleeps unless Claude's own input box is the lowest thing on its screen with nothing in it, looked at just before its Claude is ended. That is what says nothing is half typed: InOut's own note of what was typed can be wrong, as when Claude starts a turn itself or Enter only adds a line. A Claude version that draws the box another way means nothing sleeps until InOut knows it. Text put aside with ctrl+s, a queued message, or anything said to be running by the box stops it too. A status line with one of those words in it (a branch called `fix/background-sync`) also keeps a session awake.

As well as that, these never do:

- a session that's working, waiting on you, blocked on a decision, or flagged and not prompted since, whether or not you've seen the flag
- one a window shows, or with something half typed in it
- one with a menu or question of Claude's own on screen, such as `/model` or how to resume
- the harness and every project's main agent, as cards and posts go to them
- one with a float open
- one with a process under it that it started itself (more than a minute after its Claude started, `inout`'s own aside)
- one whose transcript shows it ever set a timer or a watch (`ScheduleWakeup`, `CronCreate`, `Monitor`, a `watch` tool), or a subagent's does, as those end with the process
- one whose Claude has moved to another conversation (`/clear`, `/resume`), as what it left running or scheduled in the one before isn't in its transcript
- one whose conversation isn't on disk, or whose Claude was started by hand in a shell

A session resumed after a restart and not used since has no state from its hooks. It counts as idle from when its screen last changed, which is saved with the tab, so restarting InOut doesn't start the count again.

## Part way through

- **InOut stops while a session is going to sleep.** The tab is marked before its Claude is told to end, and the next server starts it again, awake. A reload cut short the same way comes back too.
- **A post or a plugin's text comes while its Claude is ending.** Nothing is given to that Claude. Once it's asleep, what came wakes it.
- **You close the tab while it's going to sleep.** It stays closed, even if InOut stops meanwhile.
- **The server dies part way.** The next one finds the waiting program with no word that the tab is asleep, and starts its Claude again.
- **A waking Claude isn't ready yet.** Nothing is typed until its empty input box is on screen, however long that takes. After two minutes with no input box on screen the tab is flagged. A box with your text in it isn't.
- **You type as soon as you open the tab.** What you type waits for its Claude and goes to it, for up to a minute. Keys with ctrl only wake it, as a ctrl+c would end a Claude that is just starting. Claude doesn't send on an enter pressed before it has drawn, so the text is left in its box.
- **InOut stops as a session wakes.** If its Claude had started, the next server finds it running and leaves it running.
- **A plugin's text is kept in memory**, as it was before, so it's lost if InOut stops before the session is up. Posts are on disk and aren't.
- **InOut stops while a session is waking.** That it's waking is saved with the tab, so the next server types the post once its Claude is up.

## What it costs

Claude Code can ask how to resume a long, old conversation ("Resume from summary" or the full session). Its docs give no way to turn that off. InOut flags the tab when the question comes up and types nothing until it's answered, so a post to such a session waits for you.

Opening a sleeping tab takes as long as `claude --resume` does. Another Claude can't reach a sleeping session with SendMessage. No extra tokens: Claude's cache lasts an hour, so a session idle for longer reads its conversation in afresh either way.
