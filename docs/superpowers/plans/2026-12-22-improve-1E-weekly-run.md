# Weekly run Implementation Plan

> **For agentic workers:** built natively in one session (the tasks share one package's types), then a fresh reviewer on the whole diff and a cold reader of the role. Steps use checkbox syntax.

**Goal:** a weekly run with nothing done by the user, and `inout improve run | ready | status`.

**Architecture:** `internal/improve/run` holds the schedule, `last-run.json`, the run's steps and `ready`. `internal/server/improve.go` gives it a session, notifications and a tab's activity, and runs two loops. `internal/cli/improve_run.go` is a thin command.

**Spec:** docs/superpowers/specs/2026-12-22-improve-1E-weekly-run-design.md

## Global Constraints

- Tests set `HOME`, `INOUT_INSTRUCTIONS_HOME`, `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` to temp folders. No real Claude.
- `server.go`: the one start line, in its own commit. Settings in their own commit. Nothing else in `internal/server` changes but the new files.
- Plain UK English, no em-dashes.

## Review Focus

- A Mac asleep for a night mid-run: the run isn't failed on waking.
- A server restarted mid-run: the ready notification still comes, once.
- An unreadable `last-run.json`: no run is set off by it.
- Clocks going forward or back between runs.

### Task 1: Settings
**Files:** `internal/settings/settings.go`, test, README's table. Own commit.
**Produces:** `settings.Improvements{Excerpts, Enabled bool; Day, Time string}`, `(Improvements) When() (time.Weekday, hour, minute int)`
- [ ] Tests: defaults; one key given keeps the others; bad day or time gets the default
- [ ] Implement, commit

### Task 2: Schedule and last-run.json
**Files:** `internal/improve/run/{schedule,state}.go`, tests
**Produces:** `Slot(now, settings.Improvements) time.Time` (latest due time at or before now), `Next(...)`, `Last` (the file) with load and save
- [ ] Tests: due, not due, missed while off, same week twice, Wednesday catch-up then Monday, both clock changes, first start isn't due
- [ ] Implement, commit

### Task 3: The run
**Files:** `internal/improve/run/{run,ready,status}.go`, tests
**Produces:** `Runner{Now, Settings, Open, Activity, Notify, Close}`, `(*Runner) Tick(ctx)`, `Start(ctx, force) (id string, err error)`, `Ready(ctx, id) (Result, error)`, `ReadStatus(ctx, now, set) (Status, error)`, `ProjectName`
- [ ] Tests: end to end with a fake session; each failure; quiet, asleep, needs-you, closed tab; late finish; waiting told once; retry next day; key letters; digest window; old digests; ready's refusals; nothing proposed
- [ ] Implement, commit

### Task 4: Role
**Files:** `internal/roles/builtin/improver.md`, `builtin_test.go`'s list
- [ ] Write it, run the role tests, commit. Give it to a cold reader and fix what they misread

### Task 5: Server
**Files:** `internal/server/improve.go`, `improve_test.go`; one line in `server.go` (own commit)
- [ ] Tests: the call starts a tab in the project with the role, key and folder; archived project comes back; the commit loop commits an edit; a throwaway with the real home does neither
- [ ] Implement, commit

### Task 6: Commands
**Files:** `internal/cli/improve_run.go`, test, three lines in `improveCommands` (own commit)
- [ ] Tests: run passes force and prints the id or the reason; ready and status output; usage
- [ ] Implement, commit

### Task 7: Check
- [ ] Throwaway with fixture transcripts, evidence in `evidence/1E/`
- [ ] Fresh review, fixes, merge `improve`, `make lint`, `make test` under the lock, final status
