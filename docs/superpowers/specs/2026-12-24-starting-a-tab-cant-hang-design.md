# Starting a tab can't hang

On 24 December a full test run stopped for 83 minutes. The server was starting a tab's holder and macOS never said whether it had started. A `git` lookup made at the same moment never ended either, though its `git` had.

## The cause

Go starts a program in two steps: it copies itself (`fork`), and the copy then becomes the program (`exec`). Between the two, the copy holds every pipe the server had open. Go waits, with no limit, on one of those pipes to hear that the second step happened.

A copy that stops between the two steps leaves both waits going for ever. Freezing one there on purpose gives the same two stacks, and killing it frees both. What stopped it on the 24th isn't known. Go's source (`runtime/sys_darwin.go`, `osinit_hack`) describes Apple library bugs that do it, and 37,224 ordinary starts didn't.

## What waited

- The restore after a restart, which brings tabs back one at a time: every tab after the stuck one.
- A restart or quit, which waits for the tab being brought back.
- A window, when the start was a new tab it asked for: all its keys, in every tab.
- `repos.Root`, when its pipe was held.

No start holds `ts.mu`, so other tabs' programs, screens and windows carried on.

## What happens now

- **A start has 10 s.** After that the server kills its own children that have been copied but haven't become a program (macOS marks those that have), and that are old enough to be this one. A child killed there never ran any of the holder, so starting again can't leave two.
- **It's tried again once,** only when the first is known to be dead. If the start still hasn't come back 2 s after the kill, InOut gives up, and ends that holder if it ever does start.
- **After 2 s nothing else waits:** the restore goes on to the next tab, and the window's keys are read. A server that is stopping gives up on the start then, and the tab stays saved for the next one.
- **The tab says so:** a new tab's window gets the error. One being brought back goes to the tab history with the reason, and a toast names it.
- **`git` lookups end** even if something else holds their pipe (`Cmd.WaitDelay`) or `git` itself never starts.

The longest ordinary start seen was 1.2 s, at a load of 19 to 30.

## Not covered

Other programs the server runs (plugins, `ps`, `osascript`, `git worktree add`) can still wait for ever on a stuck start, but only the work that asked for them waits.
