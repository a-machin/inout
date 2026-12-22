# Faster tests

A full run of internal/server with -race took about 44 minutes on a busy Mac, using 0.4 of a processor. This is what was slow and what changed.

## Where the time went

- Every `go build` in a worktree ran git status over the home folder, for one to two minutes, because the home folder is a git repo itself. Builds in scripts/, the Makefile and the tests now pass `-buildvcs=false`.
- Tests listed processes with `ps`, about half a second each time. They ask the kernel instead.
- Each holder test built its own copy of inout. Each version is now built once.
- Tests waited out real intervals: 1.5 s between Claude tabs starting, the wait for notes to end, the time a window stays on a tab. Those can now be set, or the window's clock moved on. A test about the interval itself keeps the real one.
- What was left is mostly waiting for programs to start.

## Several workers

`testprocs.Run.Tests` runs a whole package over three copies of its own test binary, each given a few tests at a time and with its own folder. internal/server, internal/cli, internal/improve/repo and internal/improve/run use it. A run narrowed with `-run` isn't split. Each few tests get what is left of the run's time limit, so a test that hangs is still named. `INOUT_TEST_WORKERS=1` turns it off.

Workers rather than `t.Parallel`, because the tests set environment variables and package variables, which one process can't do for two tests at once.

## Cleaning up

`testprocs.Guard`, first in TestMain, makes the run a folder under /tmp and starts a second process that waits for the run to end, however it ends. It then stops every program that was started by a path in that folder, and whatever those started, and removes the folder. It never goes by a program's arguments, so other InOuts' holders are left alone.

A `go build` going on when a run is killed isn't stopped. It ends by itself, but can leave a folder of its own behind. The same goes for a program a test starts directly from outside the folder, such as `sleep`.
