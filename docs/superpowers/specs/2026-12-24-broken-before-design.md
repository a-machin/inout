# Was it broken before I touched it?

When a test fails in `scripts/test`, the output ends by saying whether that test also fails without the session's change, and how often it has failed in other sessions. A finished session whose last run had failures says the same in a line of its Session block.

Nothing kept test results before this, so the store is new.

Token use: none unasked. A failing run's output is longer by about 100 tokens a failing test, for at most 10 tests (30 in a full run, which is three runs of go test). The session was reading that output anyway. No model is called, nothing is typed into a session and no hook says more. On low it stays as it is.

## What a session reads

```
What earlier runs say about these failures. It goes by the test's name, so the cause can differ, and a failure is still a failure.
  TestSaveDraft (./internal/app)
    Without your change: passed, 3 of 3 runs on batch-6 where this branch started, most recently 20 minutes ago. Look at your change first.
    Other sessions: failed in 0 of their last 30 runs.
  TestMapZoom (./internal/app)
    Without your change: not known, as nobody has run it on batch-6 where this branch started. To find out: scripts/test -base ./internal/app -run '^TestMapZoom$'
    Other sessions: failed in 4 of their last 30 runs, in 3 sessions. It has both passed and failed on the same commit.
```

It never says a failure is fine, never runs a test again by itself, and the run exits with go's own code whatever the notes say.

## How it works

`scripts/test` runs go test through `scripts/testkeep`, which uses only Go's standard library, so it builds whatever state the rest of the code is in. It asks go for its results as JSON, prints what go test would have printed, and keeps which tests passed and failed.

- **Not kept:** a run that was stopped, a result go answered from its cache, a skipped test, and runs with `-json`, `-c`, `-list`, `-bench`, `-fuzz`, `-exec` or `-n`, which go straight to go test. When several tests were still going as a run was stopped, none of them counts as failed.
- **If testkeep can't start,** go test is run without it. If it dies part way, the run counts as failed and nothing is run again.

**The store** is `inout-tests` in the repo's git folder, so all worktrees share it and it's never committed. One small compressed file a run: when, commit, branch, tab, whether there were uncommitted changes, and the tests by package. The oldest go after 30 days, 1,000 runs or 10 MB, whichever comes first.

**The commit it started from.** The branch's own line of commits (first parents) is followed back to the first that's on the line of `main` or a `batch-` branch, or that merged one from there. So a branch that merges its batch in starts from what it merged, and one that was merged into a batch still starts from where it left. A clean run of that very commit has nothing to compare, and it says so. On `main` itself it's the last commit, or the one before when nothing is uncommitted.

**What a run there can say.** Two things are checked in git before it's taken as an answer:

- Whether some of the branch's own work is in there already, by its line of commits and its reflog. Then a failure is "not known ... it may be yours".
- Whether the branch has others' work that isn't in there. Then a pass is "not known ... your change or something this branch has merged".

**Without your change** counts only runs with nothing uncommitted. With none on that exact commit, the nearest one before it on the same branch is used, and it says how many commits away. One after it never counts, as the change may have been merged by then. The Session block only says "fails without its change too" when it failed every time on that exact commit; otherwise it "has failed without its change before".

**Parts of a test.** When subtest `b` of a test fails, and only `a` failed before, that isn't the same failure, and it says so.

**`scripts/test -base <package> -run <test>`** runs the test on that commit in a worktree of its own in the temporary folder, always at the same path so Go's one build cache is used again, and removes it. It takes its turn like any other run. Its result is kept.

**The Session block** shows the line under the state once the session isn't working: `Tests at 14:02: TestSaveDraft failed, and passes without its change`. testkeep sends it to InOut as the `tests` call. The next run in that tab replaces it, and one that passes clears it. In a block of under 10 rows it's one row, and it goes while the session asks something, so the question is never pushed out.

## What it may cost

| | At most | How it's measured |
|---|---|---|
| Added to a run that passes | 0.5 s | the same small package with `INOUT_TEST_KEEP=off` and without, 10 times each |
| Added to a run that fails, with 1,000 runs kept | 1 s | the same, with a store filled by `TestAFullStoreIsSmallAndQuick` |
| Store after 1,000 runs | 10 MB | kept to by the code; that test says the size |
| Text for one failing test | 600 characters | `TestWhatASessionReads` |

**Measured** on 30 December in a copy of this repo with 1,000 runs kept, 12 runs each way, other test runs held back but the Mac still busy (load 36):

- A run that passes: 0.08 s more by the median, 0.03 s by the fastest.
- A run that fails: 0.51 s more by the median, 0.30 s by the fastest. On 24 December it was 1.8 s, at a load of 30 to 44 with other tests running.
- The store: 220 KB for 1,000 small runs, 4.7 MB when one in 20 is a run of everything.
- What's added to the output: about 210 characters a failing test.

Starting the tool with `go run` took 1.5 to 2 s each time, so `scripts/test` keeps it built, in `inout-tests/bin`, and builds it again when its source changes.

## Our calls

- The session is told in the output alone. A tool would cost tokens in every session and has to be thought of.
- The store is in the git folder, not InOut's state folder: it's about the repo, and `scripts/test` runs without InOut too.
- Other sessions' runs count whatever they had changed. Their own breakages are in there, which is why it says how many sessions, and says when a test both passed and failed on one commit.
- A narrowed run that passes clears the line in the Session block: it's about the last run.

## Limits

- Work of this branch that reached the batch as other commits (cherry-picked or squashed) isn't seen, so a failure there can be said to be without its change. Nor is work from before a fast-forward once git has dropped it from the reflog, after 30 to 90 days.
- A branch started from another feature branch counts that one's commits as its own. Once that one is merged, a failure on the start is "it may be yours, or of one it was cut from": 13 of the 60 newest branches here. Before then, a pass says to look at your change first when it may be that one's.
- A branch that has merged another feature branch, as most here have merged token-use, gets no firm answer from a pass on the start, only from a failure. Naming what was merged, or using runs kept of that branch, would do better.
- A branch that a batch was fast-forwarded to, rather than merged, looks as if it started where it is now, so its own change counts as what was there. Merges here make a merge commit.
- Only runs with the same flags are compared (`-race`, `-tags`, `-count=20` and the like), as a race isn't seen without `-race`. So a failure in a full run, which has `-race`, isn't looked up in narrowed runs without it, and is "not known" more often. The command given to find out has the flags. Runs kept before their flags were aren't counted.
- The program in the tab needs an InOut that knows the call. An older one ignores it.

## Left out

Marking, skipping or retrying tests that fail now and then, and projects that don't use `scripts/test`. A page of such tests would take a reader for the store in the server (it's under each repo's git folder), a list by how often each both passed and failed on one commit, and a place to show it: about two days.

## Tests to run

Once, when nothing else is compiling:

- `scripts/test ./scripts/testkeep ./scripts/testqueue ./scripts/testpick`
- `scripts/test ./internal/server ./internal/app -run '^(TestATabHasWhatItsTestsSaid|TestARestoredShellSaysWhatLastRan|TestTheBlockSaysWhatIsKnownOfFailedTests|TestARestoredShellSaysWhatRan|TestReport.*)$'`

Then by hand, in a made-up repo with one test that always fails and one that fails every third run, and the times in the table above.

## After a second reader

- What was wrong with the start came from trying to pick one that answers everything. It's now the nearest, and says when it can't answer.
- A pass on a commit before the start is said, but as "not known", with the `-base` command. The Session block says it isn't known.
- What a `-base` run that was killed left behind is cleared even when git had locked it.
