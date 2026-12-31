# Dev servers: a second copy, and one for each worktree

Two additions to `2026-12-30-dev-servers-design.md`. The picks and limits are in `C09-stage2-plan.md` in the project's folder.

## A second copy is stopped (stage 3)

While a project's server is up, a session that runs its command is stopped before any of it runs, and told where the running one is and how to restart it. That holds for a command Claude runs, a new tab and what's typed in a shell tab. It never stops what the user types themselves.

`env INOUT_OWN_COPY=1` before the command runs a copy all the same. A command counts as a copy only when it's the same program with the same arguments and variables in the same folder of a checkout, but for its port and host. Anything unclear is let through. The setting is `stopServerCopies`.

Token use: at most 150 tokens on high and 50 on low, and only when a command is stopped, which it is on both.

## One for each worktree (stage 2)

```
inout dev add web --per-worktree --port 5173 -- npm run dev -- --port {port}
```

Two sessions in two worktrees each ask for web, and each gets its own, running its own code at its own address. SERVERS shows both:

```
SERVERS 2
✓ web :5173                   main
  1a2b3c4, by 1B1 Tag filter
✓ web :5174                 photos
  5d6e7f8, by 1C1 Photos
```

**Ports.** InOut gives each the first free one of 20 from the entry's own up. A worktree's server keeps its port when it starts again, if it's still free. One is passed over when anything answers there, when another of InOut's servers has it, or when another server on a list names it. Two that start at once can't be given the same one. Nothing is stopped to free a port, and with all 20 taken nothing starts.

**What the program is told.** Its port goes in place of `{port}` in the command and address, and is in the variable `PORT`.

**Kept by worktree.** A server's notes and its tab are under `web@<the checkout's path>`. Start, stop and restart are about the worktree the caller is in, also from another repo inside it, such as a submodule. That holds for a server all share too, which used to run from the main checkout when asked for there. From outside the project's worktrees, start gives the main checkout's, and stop and restart are refused for one with its own in each worktree. In a folder that was a worktree and still has a server running, stop is about that one.

**Turns.** Starts, stops and restarts of one name go one at a time, whichever worktree they're for. So a start can wait some seconds for another worktree's restart.

**Changed kind.** A server that was running when its entry was changed from one kind to the other is still found, until it's stopped.

**A yes** is for the command with `{port}` in it and the real folder, so each worktree's first start asks.

**A second copy** is one of the same worktree's server. Another worktree's is no reason to stop a command.

**A deleted worktree.** Its server isn't stopped by InOut. Once it has ended, its notes go.

Token use: nothing new.
