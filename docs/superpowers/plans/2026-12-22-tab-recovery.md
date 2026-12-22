# Lost tabs can always be brought back

Brief: the InOut project's `briefs/tab-recovery.md`. Test first, a commit per task.

## What the evidence says about the missing notification

A Claude stopped from outside already goes through `Hook` -> `tell(newsStopped)`, which writes to the
notification list even with a window on the tab. `notifications.json` has no such entry for the planner,
nor any "stopped" at all since 18 December. That leaves two ways to be silent: InOut had been asked to
close the tab, or the program went between the hook clearing the record's Claude and the news being told
(`tell` finds no tab, `dropped` finds no Claude). The second can be reproduced, so it's fixed. The reason
kept with each close tells the two apart from now on. A window on the tab also hid the macOS notification,
though the tab then vanishes, so a tab that closes with its Claude is told of anyway.

## Tasks

1. **Stopped notification.** The entry keeps how its Claude ended (`claudeEnd`: reason, by the user, told).
   `tell` and `dropped` both claim it, so exactly one speaks.
2. **Why a tab closed.** `CloseFor(id, why)`; `drop` works out the reason: asked for, Claude ended (reason),
   program exited (status). Kept in `closedTab.Reason`, sent in `protocol.ClosedTab.Reason`, logged.
3. **Found ended at start.** `startOne` puts every bar tab it can't bring back in the history, in bar order,
   with a reason. `closedKept` goes from 50 to 200, and the permanent record holds the rest.
4. **Permanent record.** `store.TabLog`, `tab-record.jsonl`, 0600. Lines: opened, changed, closed, reopened.
   Written from `save`, `drop` and `startOne`. Rewritten to the latest line per tab once it passes 8 MB,
   leaving out tabs closed over 90 days ago.
5. **Dated copies.** `tabs-copies/`, one at each start before anything is changed and one a day, 14 days.
6. **Getting them back.** `inout tab closed` shows time and reason, `--all` adds the permanent record with
   old ids, `inout tab reopen <old id>`. Parents and places follow a reopened tab to its new id.
7. README, more-than-50 test, upgrade test, real binary check, fresh review, full suite, forum post.
