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
- The next server, had this one gone: a frozen copy has the server's lock file open too, and closing the file didn't let the lock go while another had it open.
- A window that starts the server itself: it stayed on "Starting InOut".

No start holds `ts.mu`, so other tabs' programs, screens and windows carried on.

## What happens now

- **A start has 5 s, and a second try 10 s.** The window waits 10 s for a new tab, so a second try normally lands in time. `internal/starting` does this for a tab's holder and for the server.
- **Only a frozen copy is killed:** a child of this process, that macOS says has never become a program (`P_EXEC`), and that is about as old as the wait. It's paused and looked at again first, so one that starts in between carries on.
- **It's tried again only when the first is known to be dead,** so there are never two. If the start still hasn't ended 2 s after the kill, or no frozen copy was found, InOut gives up, and ends the program if it ever does start. A copy killed because another start had waited its time doesn't use up one of this start's tries.
- **After 2 s nothing else waits:** the restore goes on to the next tab, and the window's keys are read. A server that is stopping gives up on the start then, and the tab stays saved for the next one. That goes for a new tab and one being reloaded too, and a held-up tab's float is left running.
- **The window keeps what's typed for the new tab** until it's there, for up to 10 s, as it did before. Then it says the tab didn't open, and typing goes to the tab it was asked from. Asking for another while one is still starting is refused, or both would come. Opening a file an agent offered works the same way.
- **It says so:** the window that asked says the new tab is slow to start, and the loading screen says macOS is slow to start InOut's server. Both say InOut is still trying. A tab being brought back that never starts goes to the tab history with the reason, and a toast names it.
- **The server unlocks its lock file** before closing it.
- **`git` lookups end** even if something else holds their pipe (`Cmd.WaitDelay`) or `git` itself never starts, and its frozen copy is killed. A `git` that was killed, or whose answer was cut short, counts as no answer, so it's asked again.
- **The slow log has it:** how long a window's keys waited for a new tab, and how long InOut waited for `git`.

The longest ordinary start seen was 1.2 s, at a load of 19 to 30.

## Not covered

Other programs the server runs (plugins, `ps`, `osascript`, `git worktree add`) can still wait for ever on a stuck start, but only the work that asked for them waits. A frozen copy of one of those stays until a tab, the server or `git` is also held up. If the server crashed meanwhile, that copy could keep the next one out, as it has the lock file open. This is worked out from the code, not tried.

A new tab is only refused in the window that's still waiting for one. A second window, or an agent that asks again after its own 10 s, can end up with two.

If every program is ended before the holders that keep them, as when the Mac shuts down, Claude tabs still close and go to the tab history. That's on purpose: from InOut's side their programs ended.
