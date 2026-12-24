# Hidden values: plan

**Goal:** no value hidden in a settings file reaches the history, a run or `diff`, and accepting a change never writes a blank over a real value.

**Design:** `docs/superpowers/specs/2026-12-24-improve-3G-hidden-values-design.md`. Tests first in each task. Test data is made up.

| Task | Files | Tests |
|---|---|---|
| 1. Blank and restore a settings file's text: `hide(rel, data)`, `restore(want)` | `internal/improve/repo/hidden.go` | `hidden_test.go`: each field in the design's table, lines kept, blanks unique, unreadable, a blank in the real file |
| 2. Blank at the copy | `walk.go` `one` | a token isn't in any object in the repo; a file that doesn't parse is left out and named, and its last version stays |
| 3. Put back at the write | `apply.go` `put`, `write` | change beside a blank; change to the blanked line; whole file; everything; real secret changed by hand since; blank in a file the user never changed; a blank removed, copied, moved out of `env`; new text not valid JSON |
| 4. Blank both sides of a diff, and block what a run can't do | `git.go` `writeTree`, `diff.go`, `hidden.go` `view` | an old run with a raw value prints none; a run that sets or removes one is blocked and refused |
| 5. Start a run from blanked files with no parent | `run.go` | `git log -p` in the run's folder has no old value |
| 6. Blank the digest | `run/run.go` `begin`, `hidden.go` `Scrub` | a hidden value in a transcript isn't in digest.md |
| 7. InOut's settings (needs settings-place in main) | `hidden.go` | a hidden plugin value reaches none of the three places |

Tasks 1 to 6 build on each other, so they run in order in one session.

Checks: `make lint`, `GOFLAGS=-buildvcs=false go test -race ./internal/improve/...` and the improve tests in `internal/server` and `internal/cli`. Then a fresh reviewer, overwrite case first.
