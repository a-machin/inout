# Instructions repo Implementation Plan

> **For agentic workers:** built natively in one session (the tasks share one package and its types), then one fresh reviewer on the whole diff. Steps use checkbox syntax.

**Goal:** `inout improve commit | diff | apply`, and the Go functions the weekly run calls.

**Architecture:** `internal/improve` holds the run folder's shapes and locked access to `run.json`. `internal/improve/repo` holds the git repo: list, walk, commit, runs, diff, apply. `internal/cli/improve.go` is a thin command over it.

**Tech Stack:** Go standard library, the `git` binary.

**Spec:** docs/superpowers/specs/2026-12-22-improve-0B-instructions-repo-design.md

## Global Constraints

- Tests use `t.TempDir()` for `INOUT_INSTRUCTIONS_HOME`, `INOUT_STATE_DIR`, `INOUT_CONFIG_DIR` and `HOME`. Nothing reads the user's real files.
- No macOS-only paths or commands. No new dependencies.
- Messages: `Initial snapshot`; `Hand edit: <up to 5 paths> and N more`; `Weekly improvements <id>: accepted N of M`.
- Plain UK English, no em-dashes.

## Review Focus

- A home where `~/.git` exists: never touched (Task 2).
- Global git config with signing, hooks, `autocrlf`: no effect on commits, sessions' own commits work (Tasks 2, 3).
- File names with spaces, commas, non-ASCII: tracked, shown and selectable (Tasks 3, 4, 5).
- CRLF files and files with no final newline survive a commit and an apply byte for byte (Tasks 2, 4).
- The session commits again mid-review: verdicts follow their change (Task 4).

### Task 1: Run folder shapes

**Files:** `internal/paths/paths.go` (own commit), `internal/improve/run.go`, `run_test.go`

**Produces:** `paths.Instructions()`, `paths.InstructionsHome()`, `paths.InstructionsLock()`, `paths.Improvements()`, `paths.ImprovementRun(id)`; `improve.Run`, `improve.Verdict`, `improve.ReadRun(id)`, `improve.UpdateRun(id, func(*Run) error)`, `improve.ValidID(id)`, `improve.Lock(ctx, path)`.

- [ ] Test: UpdateRun creates, changes and keeps other fields; 20 at once lose nothing; `../x` isn't an id
- [ ] Implement, pass, commit

### Task 2: List, walk and Commit

**Files:** `internal/improve/repo/{list,walk,git,commit}.go` and tests

**Produces:** `repo.Open() *Repo`; `(*Repo) Commit(ctx) (Committed, error)`

- [ ] Tests: first commit is `Initial snapshot`; hand edit, new skill, deletion each make a commit; no change makes none; more than five paths; skipped files named and absent; symlink, big file, nested git repo; symlinked or grown file keeps its last version; bad list line is an error; unreadable folder is skipped and named; `~/.git` untouched; hostile global config; CRLF; 10,000 untracked files
- [ ] Implement, pass, commit

### Task 3: Runs and Diff

**Files:** `repo/{run,diff}.go` and tests

**Produces:** `StartRun(ctx, time.Time) (Started, error)`, `Diff(ctx, id) (Diff, error)`, `Patch(ctx, id) ([]byte, error)`

- [ ] Tests: id and `-2`; worktree holds the files and the real ones don't move; session can commit; two hunks numbered; added, deleted, renamed, binary, mode-only; closerLook; blocked; odd names
- [ ] Implement, pass, commit

### Task 4: Apply

**Files:** `repo/apply.go` and test

**Produces:** `Apply(ctx, id, Choice) (Applied, error)`

- [ ] Tests: two of three hunks, exact file content and one commit; changed since (skipped, named, hand edit committed first); `--all`; reject only; state becomes applied; `--head` moved; verdict follows its change; blocked refused; symlinked folder not written through; new and deleted files; no final newline
- [ ] Implement, pass, commit

### Task 5: The command

**Files:** `internal/cli/improve.go`, test; one line each in `cmd/inout/main.go` and `internal/cli/help.go` (own commit)

**Produces:** `cli.Improve(args, stdout, stderr) int`, and the table `improveCommands` where 0D and 1E add a line

- [ ] Tests: commit output names skips; diff plain and `--json`; apply by hunk, file, all; bad arguments exit 2; help
- [ ] Implement, pass, run `make test` and `make lint`, review, final status
