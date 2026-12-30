# How far along each session is

Each session with a git worktree of its own says how far its work has got, as a short word on its row and a line in its Session block. Nothing moves: grouping the rows by stage is a second piece, built once this one has proven right.

Ash's yes had two conditions.

**"Doesn't cost too much tokens": it costs none.** Token use: none unasked, on low and high alike. It's worked out from git and from the test runs `scripts/test` already keeps. No model is called, nothing is typed into a session, no hook says more and there's no new tool.

**"As long as it is accurate": a session is never shown further on than what's been seen.** The limit is 0 wrong in `TestNeverFurtherThanTheEvidence`, which runs made-up histories in real git repos and compares each step with the truth. The histories have edits, specs, commits, amends, rebases, merges both ways, stacked and new branches, and passing and failing runs. `TestNoFailureIsForgotten` does the same for runs of tests, in any order, on several trees, with and without `-race`. Being shown too early is allowed, and the test says how often. What it can't see is under Known limits.

## The stages

| Row | Session block | What has to be true |
|---|---|---|
| `plan` | Planning | No file changed for this piece of work, or only `.md` files (a spec, a plan) |
| `build` | Building | A file changed, and no test run on the files as they are now |
| `test` | Testing | Tests ran on exactly these files, and some failed or not everything is committed |
| `passed` | Passed | The tests it ran passed on exactly what's committed |
| `batch` | In a batch | Everything is committed, and is in a batch (`batch-6`, `batch-13b`; not `batch-6-settings`) |
| `in` | In main | Everything is committed, and is in main |

It goes backwards by itself, as nothing is remembered but the last test run: each look works the stage out again. An edit after a pass is `build`, and a failing run after `passed` is `test`.

`passed` isn't called "ready to merge", because most runs are narrowed. The block says how many tests: "Passed at 14:02: the 12 tests it ran passed on what's committed".

## How it knows

**That the tests were of these files.** `scripts/testkeep` works out a git tree (git's own fingerprint of every file) before and after the run, and sends it to InOut with how many tests ran and failed. After a commit, the commit's own tree has to be that one. So an edit made any way at all, by a tool, `sed`, an editor or a merge, stops the pass from counting. When the files changed during the run, nothing is sent.

**That nothing is still failing.** A run of one test can pass while another still fails on the same files. testkeep keeps what fails for each worktree, tree and set of flags, for the last 50 trees. A test comes off that list only by passing with the flags it failed with (all but `-run`, `-timeout`, `-v` and the like), in a run that began after it failed. So a pass without `-race` doesn't hide a race. A package that didn't build, or stopped outside a test, is kept the same way. Each failure is written down as it happens, so a run that was stopped or killed still counts what had failed by then, and is never a pass. When git doesn't say what files were tested, a failure counts against any files until the next run, and the word is `build`. InOut reads that file each time before it says `passed`, so it doesn't matter whether it was told of a failure. In a full run, which is three runs of go test, a pass is only said at the end.

**Whose run it was.** Every session in the worktree gets the result, so a failure a reviewer sees there counts too.

**That a session did something.** Its worktree has changes, or git's log of that worktree (the reflog) has a commit made there. Commits that came with a merge, with the branch it was cut from with a rebase of that branch, or made on another branch don't count.

**Which piece of work.** Once its commits are in a batch or main, only newer work counts. So a spec for the next piece is `plan` again, and so is a new branch with nothing done on it.

**That it's in.** Everything the worktree is on is in main (or master), here or on origin as last fetched, its last commit was made since the session began, and nothing has been put back since.

## Which sessions have one

A session with a linked git worktree, when no other session that could have a stage is in it. Main agents and the planner, repo, reviewer, scout, standing, writer and improver roles have none. Nor does a worktree on main or a batch branch.

In the main checkout there's none: what's changed there may be Ash's or another session's.

## When it looks

In the background in the server, never while a window draws or takes a key: within 7 seconds of an edit, a shell command that worked, a turn ending or a test run in that tab (a check every 2 seconds, and 5 between two looks at a tab), one tab at a time. While a window is open each tab is also looked at every minute, for edits and merges made elsewhere.

Limits: under 150 ms a look in this repo, and under 2% of one processor with 20 sessions that are doing nothing. A test run may take 0.5 s longer in all, broken-before's limit, for the tree before it and after it.

Measured on 30 December in this repo, at a load of 10 to 15: a look took 101 to 114 ms, and 46 ms of processor time with nothing changed, which is 1.5% of one processor for 20 sessions looked at once a minute. A tree took 43 to 82 ms, and a run makes two.

## Our picks

- The words are short (`plan`, `build`, `test`, `passed`, `batch`, `in`), dim, and furthest left of what's at the right of the row, so nothing that can be clicked moves for them. A row whose title would be cut to make room leaves the word out, and the block still says it. Narrow windows leave it out too.
- In a block of under 10 rows the line goes while the session is asking something, so its question is never pushed out.
- `.md` files alone are planning, so a session writing its spec isn't "building". One whose whole job is a document stays at `plan`.
- Without `scripts/test` there's no `test` or `passed`. It goes from `build` to `in`, and the block says no test run has been seen.
- A run Go answered from its cache, or that ran nothing, isn't a pass. A pass already seen on the same files still counts.
- No setting to turn it off.

## Known limits

- Edits and merges made outside the session show at the next look, up to a minute later.
- `in` and `batch` say its commits are in that branch. If the merge is reverted there, they still say so.
- An edit made and undone again while tests run isn't seen. Nor is work that's in a stash.
- Tests run without InOut around them, with `go test` itself, with `INOUT_TEST_KEEP=off`, or with flags whose results can't be read (`-json`, `-bench`, `-exec`, `-fuzz`), aren't known of.
- A failure InOut wasn't told of, as when it was restarting, can take a minute to show.
- A run whose output isn't read (`-json`, `-bench`, `-list`, `-c`), or of plain `go test` without scripts/test, counts for nothing, passed or failed.
- A squash merge isn't seen: the session stays at `passed` or `build`. So is a merge made on a git host until it's fetched.
- A session started in the main checkout that moves to a worktree itself has no stage, as InOut knows the folder it started in.
- `passed` doesn't say the right tests were run, only that those that ran passed.
- Files git ignores aren't part of the tree, so a change to one doesn't take a pass back.
