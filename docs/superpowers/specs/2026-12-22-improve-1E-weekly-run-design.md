# Weekly run (1E)

InOut starts one improvement run a week by itself: it saves hand edits, writes the week's digest, opens a run branch, starts a session that proposes changes, and tells the user when it starts and when it's ready. The user does nothing until there's something to review.

## Goals

- A run happens every week the Mac is used, however late in the week it's switched on.
- Hand edits to instruction files are committed every 5 minutes and at server start.
- A run that goes wrong says so and is tried again the next day.
- Everything about time is testable with a fake clock.

Not goals: changing real files (the Improvements tab does that), side by side, deleting old runs. Must not happen: a run set off by installing a build, two runs at once, a new run over one the user hasn't reviewed, or a throwaway InOut reading the user's real files.

## Approaches

**When a run is due.** (a) 7 days since the last run. (b) 7 days since, and past Monday 09:00. (c) No run since the latest Monday 09:00. With (a) a run caught up on Wednesday moves every later run to Wednesday. (b) does the same, as Wednesday plus 7 days is past Monday. (c) goes back to Monday by itself and is one comparison. Chosen: (c).

**How a run becomes ready.** (a) The session writes `run.json`. (b) The session runs `inout improve ready <id>`. With (b) the command checks the work first and can tell the session what's missing, and a test can run it. Chosen: (b).

**Where the logic lives.** (a) In `internal/server`. (b) In `internal/improve/run`, with the server passing in how to open a session, notify and see a tab. (b) tests without a server or a terminal, and leaves the shared package almost alone. Chosen: (b).

**The project's main agent.** (a) A standing main agent, as the InOut project has. (b) None, only the run's session. (a) keeps a Claude open all week with nothing to do. Chosen: (b).

## Behaviour

### Settings

`"improvements": {"excerpts": false, "enabled": true, "day": "monday", "time": "09:00"}`. A day or time that can't be read gets the default. `enabled: false` stops the weekly run, not the 5-minute commits, and `inout improve run` still works. Read afresh each time. It's off too while `settings.json` can't be read. While it's off the Improvements tab says so and `M` turns it on after a question, and the notice when a run finishes says it once.

### last-run.json

```json
{"id": "2026-W52", "at": "...", "current": {"id": "2026-W52", "state": "analysing"},
 "tried": "...", "told": "...", "project": "weekly-improvements"}
```

`id` and `at` are the last run that became ready, `at` being when it started. `current` is the newest run and the last state the server saw it in. `tried` is when a run was last started, or when it failed if it did, so the next try is always a day after the user was told. `told` is the due time the user was last told a run is waiting for. When the file doesn't exist, the server writes `at` as now with no `id`, so the first run is the next Monday, not the moment a build is installed.

### Each minute

1. If `current`'s state in `run.json` differs from the one saved: save it and notify. `ready` or `applied` also sets `id` and `at`.
2. If it's `digesting` and this server isn't the one doing it: `failed`, "InOut stopped while it was reading the week's transcripts".
3. If it's `analysing` and its session has been quiet for 2 hours: `failed`. Quiet is counted a minute at a time while the server watches, so a Mac asleep overnight doesn't count, and the count is kept in `last-run.json` (`current.quiet`), so restarting InOut doesn't start it again. A session waiting on the user (a permission prompt, say) isn't quiet: its tab is already lit up. Nor is one that's working while its screen changes. One that says it's working behind a still screen has hung, so it is quiet. A closed tab fails the run after 10 minutes, which is time to reopen one closed by mistake. A tab a start has still to bring back, or can't reach, isn't closed. A session that hasn't begun after 5 minutes may be asking the user to trust its folder, which lights nothing up, so the user is told to look at it, and it's failed a day after that. When the user was told is kept in `last-run.json` (`current.stuck`), so restarting InOut neither says it again nor starts the day again.
4. If a run is due, enabled, and `tried` is over 24 hours ago or before the due time: start one. While `current` is `ready` with changes nobody has answered, tell the user once per due time that last week's is still waiting instead. While it's `digesting` or `analysing`, start nothing. If it started over a day before the due time, tell the user once per due time that it's still going and where to look, as its session may be waiting on a permission prompt.

A session whose tab was closed and reopened has a new tab id. The server follows it, and writes the new id into `run.json`, where the Improvements tab finds the session to go to.

A session that finishes late can still turn a `failed` run into `ready`, until another run has taken its place. A run whose `run.json` can't be read for five minutes is said and let go of, so it never stops later weeks. A run covers any due time up to a day after it, so one started by hand on Sunday night stands for Monday's, and moving the time doesn't start a second. A date in the future in `last-run.json` (the clock was ahead) is brought back to now.

### Starting a run

`StartRun`, then `run.json` as `digesting`, then `digest.md`, then the session, then `analysing` with the session's tab, project and key. The digest goes back to the last run's start, at least 7 days and at most 28, so a skipped week isn't lost. Any error makes the run `failed` with a reason. An error before there's an id (from `StartRun`) is notified and logged, and tried again the next day.

`digest.md` holds redacted excerpts, so it's deleted from all but the newest 8 runs. Nothing else is deleted.

The sessions of earlier runs are closed when a new one starts, if their run is over and they're idle. It can be reopened from the tab history.

### The session

- Project "Weekly improvements", found by the id in `last-run.json`, then by name, else made. Brought back if archived. It never archives itself, renamed or not. No main agent.
- Role `improver`, key `W52` (`W52b`, `W52c` for later runs that week), title `Weekly improvements <id>`.
- Starts in `$INOUT_STATE_DIR/improvements`, not the run's `tree/`. In `tree/` the copy of Claude's `settings.json` would load as project settings and run every hook twice, and a new folder each week could ask the user to trust it each week. It's still under the folder the digest leaves out.
- Permission mode is whatever the user's is. Nothing is overridden.

### Commands

```
inout improve run [--force]     prints the run's id. Asks the running InOut to start it.
                                Without --force it starts only when one is due, and says why not.
                                --force skips the due and waiting checks, not the one for a run still going.
inout improve ready <id>        the session's last step. Refuses, saying what to fix, when: summary.md is
                                missing or has no Highlights or Changes; tree/ has uncommitted changes;
                                a commit on the run's branch has a file InOut never tracks, even one
                                taken out again later;
                                a change has no line in Changes. Sets ready, finished and head,
                                or applied when nothing is proposed.
inout improve status [--json]   {"id","state","started","finished","error","files","changes","accepted","rejected","next"}
```

### Notifications

A toast, an entry in Notifications, and a desktop notification when `notify` is on. The key shown uses the user's own prefix.

- Start: `Weekly improvements: reading your week. You'll hear when there's something to review`
- Ready: `Weekly improvements: 5 changes to review. ctrl+b I, or Improvements in the global float (ctrl+|)`
- Nothing: `Weekly improvements: nothing to change this week`
- Not begun: `Weekly improvements: its session hasn't begun. It may be asking you to trust its folder, so look at W52 in the Weekly improvements project`
- Failed: `Weekly improvements didn't finish: <reason>. It tries again tomorrow` (or `on Monday at 09:00`, when a run is due before then)
- Waiting: `Weekly improvements: last week's changes are still waiting, so no new run. ctrl+b I`

### Throwaways

With `INOUT_STATE_DIR` set, and `HOME` or `INOUT_INSTRUCTIONS_HOME` the account's real home (the digest reads `HOME`), the server runs neither timer and refuses `improve run`. That is a throwaway or a test looking at the user's real files.

### Commits

At start and every 5 minutes, one at a time, away from the minute's checks as one can take 30 seconds. The list of files left out is logged when it changes. When commits fail three times in a row (a typo in `instructions.git/track`, say), the user is told, with the first line of the error, as no history is kept until it's put right. It's said again for a different error that lasts, and otherwise once a day. One or two failures are only logged, as git's own leftover locks are cleared up within that.

## Left to the builder

Internal names, and how the fake session in tests is shaped.
