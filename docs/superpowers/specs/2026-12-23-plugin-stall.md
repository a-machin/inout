# Why InOut "stopped answering" the decisions plugin on 22 December

On 22 December at 10:32 the decisions plugin logged 15 `tab/decorate` calls in a row as "InOut didn't answer", 5 seconds each. InOut had just restarted and was bringing 47 Claude tabs back, 1.5 seconds apart.

## What happened

InOut wasn't holding the calls up. The plugin wasn't reading the answers.

Each Claude that resumes sends `claude/sessionStart`. The plugin handled that on the same loop that reads InOut's answers: it read the session's whole transcript, then the whole decision store once for each other session whose decisions it carried over. While it did, answers sat unread and its calls timed out.

What points there:

- The tabs named in the timeouts are the ones back by 10:32:13, in restore order, so the round ran inside the restore.
- A dump of both processes, taken while a call was waiting in a throwaway InOut, had InOut's worker for the plugin idle and the plugin's read loop inside the transcript read.
- Over the 47 sessions of that restore, the handler took 15 to 23 seconds in all, and 42 at background priority with one event taking 9.8.

Not reproduced: the full 82 seconds. A throwaway restore gave single timeouts and rounds of 5 to 11 seconds. 47 real Claudes starting at the same time is the likely difference.

## What was ruled out

- The restore's own lock (`startMu`), held through each 1.5 second gap: only the restore and a stopping server take it.
- A slow `claude plugin list`, which starting a tab with a role runs: with it taking 4 seconds, no plugin call took over 10 ms on the build of that day.
- Every other call tried during a stuck restore: `TestNothingWaitsForARestore` has the list. It covers the plugin methods and MCP tools most used, one hook and two window messages, not every one.

## What changes in InOut

- Panels and plugins' own tabs, such as the decisions tab, come back before the other tabs. Neither can open until the restore reaches its record, which could be after every Claude tab.
- A plugin's call that takes a second or more, its wait behind the plugin's other calls included, is logged in the plugin's log. So is one still running after 5 seconds, as it may never return. A timeout there with neither line most likely means the plugin wasn't reading.
- Any other call that takes 2 seconds or more is logged by name in `server.log`, and again if it is still running after 10. A plugin's own tools are left out, as waiting up to 8 seconds is normal for them.

The plugin's own fix is on its `plugin-stall` branch: events run off its read loop, at most two transcripts are read at once, and a round of calls stops at the first one InOut doesn't answer and is tried again 5 seconds later.
