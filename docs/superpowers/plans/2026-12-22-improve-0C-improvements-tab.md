# Improvements Tab Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A tab in InOut's global float where the user reads a weekly run's summary and diff, accepts or rejects changes, and goes to the session that made them.

**Architecture:** A built-in plugin with a trivial main process and a Bubble Tea tab program. A reader builds a `Review` from the run folder and `inout improve diff --json`; the model draws it and holds marks; applying is one `inout improve apply` call.

**Tech Stack:** Go, bubbletea v2, lipgloss v2, charmbracelet/x/ansi, internal/tabprog, internal/client. No new dependency.

**Spec:** `docs/superpowers/specs/2026-12-22-improve-0C-improvements-tab-design.md`

## Global Constraints

- 0B's contract (forum p10) is the shape of `diff --json`, `apply --json` and `run.json`.
- Tests use `t.TempDir()` and set `INOUT_STATE_DIR`, `INOUT_CONFIG_DIR`, `INOUT_INSTRUCTIONS_HOME`. Nothing reads `~/.claude`. Fixtures are made up.
- No edits in `internal/app/` other than the test import list in `popup_test.go`, nor in `internal/plugin/` or `internal/keys/`.
- Plain UK English on screen, no em-dashes. Never the `accent`, `needs_you` or `look` colours.
- At most 8 hints, labels at most 24 characters.

## Review Focus

1. The session commits between the marks and enter: nothing is written against the wrong change, and marks on changes that still exist are kept. (Task 3)
2. A diff line holding escape sequences or tabs: drawn as plain text, no wider than the tab. (Task 2)
3. A change longer than the window: page down reaches its end without moving the cursor, and marking still acts on it. (Task 2)
4. `inout improve diff` failing, or `run.json` half written: the last good review stays up with the error under it. (Task 3)
5. Two changes with the same content in one file: a mark lands on only one of them. (Task 1)

---

### Task 1: Reading a run

**Files:** Create `internal/builtin/improvements/{review.go,improve.go}`; Test `review_test.go`, `improve_test.go`, `testdata/`

**Interfaces - Produces:**
- `type Improve interface { Diff(id string) (Diff, error); Apply(id string, c Choice) (Applied, error) }`
- `type Choice struct { Head string; Accept, Reject []Ref }`, `type Ref struct { Path string; Hunk int }`
- `type Diff struct { ID, Base, Head string; Files []File }`, `File{Path, Status, CloserLook, Blocked, Hunks}`, `Hunk{Hunk, ID, Header, Text, Whole, Verdict}`, tagged as in p10
- `type Applied struct { Commit string; Accepted, Rejected []Ref; Skipped []Skip; State string }`
- `func readReview(dir string, im Improve) (Review, error)`; `Review{Run *Run; Newer *Run; NewerChanges int; Diff Diff; Highlights []string; Why map[Ref]string}` (`NewerChanges` is -1 when it can't be told)
- `func writeFocus(dir, id string, f Focus) error`; `Focus{Path string; Hunk int; Header string}`
- `type command struct{ bin string }`, the real `Improve`; `func applyArgs(id string, c Choice) []string`

- [ ] Failing tests: `TestNewestFinishedRunIsShown`, `TestRunningRunIsNewer` (with count), `TestFailedRunIsNewer`, `TestDiscardedRunIsSkipped`, `TestNoRuns`, `TestFolderWithoutRunJSONIsSkipped`, `TestHighlightsAtMostFive`, `TestWhyIsMatchedToItsChange`, `TestApplyArgs` (accept `.claude/CLAUDE.md:2`, reject `.claude/CLAUDE.md:3` gives `improve apply 2026-W52 --hunks .claude/CLAUDE.md:2 --reject .claude/CLAUDE.md:3 --head abc --json`), `TestCommandRunsApplyOnce` (a script as `bin` that logs its arguments), `TestCommandSaysWhatWentWrong` (stderr's line is the error), `TestSameChangeTwiceHasTwoKeys`, `TestWriteFocus`
- [ ] Run `go test ./internal/builtin/improvements/`, expect build failure; implement; expect PASS; commit

### Task 2: Drawing and moving

**Files:** Create `model.go`, `view.go`, `hints.go`; Test `model_test.go`, `view_test.go`, `testdata/*.golden`

**Interfaces - Consumes:** Task 1's `Review`. **Produces:**
- `type Window interface { Goto(tab string) error; Open(tab string) (bool, error); EscUnused() error }`
- `func New(dir string, im Improve, win Window, c Colours, now func() time.Time) *Model`, with field `Vim func() bool`
- `func (m *Model) Hints() []protocol.TabHint`

- [ ] Failing tests: goldens at 137x40 and 82x24 (the tab's size in 200x50 and 100x30 windows); moving by change and by file, arrows too; vim off; cursor kept in view; page down inside a long change leaves the cursor; no line wider than the window; escape sequences stripped; closer-look, blocked and whole changes; no-run, running and failed states; hints for each state
- [ ] Implement, PASS, commit

### Task 3: Marking, applying, the session

**Files:** Modify `model.go`, `hints.go`; Test `marks_test.go`

- [ ] Failing tests: change 2 accepted and change 3 rejected, enter, `y` calls `Apply` once with both; same key takes a mark off; `A`/`R`/`E`; `E` leaves out settings.json and says so; blocked and accepted changes can't be marked; `n` writes nothing; a moved head keeps the marks still there and says to check again; a skipped change shows its reason; `focus.json` exists by the time `Goto` is called; focus written on blur; no session hint when it's closed; esc cancels the question, else `EscUnused`; nothing is read while out of sight; a failed read keeps the last review
- [ ] Implement, PASS, commit

### Task 4: The plugin

**Files:** Create `inout-plugin.toml`, `improvements.go`, `serve.go`, `run.go`; Modify `cmd/inout/main.go` (import), `internal/app/popup_test.go` (import), `docs/plugins.md`, `README.md`; Test `serve_test.go`

- [ ] Failing tests: manifest declares a global tab with command `builtin improvements tab`; `prefix i` runs `improvements.show`; `initialize` answers `{"api":1}` and `shutdown` ends it
- [ ] Implement, `make test`, `make lint`, commit

### Task 5: In a real InOut

- [ ] Fixture run in the throwaway, captures at 200x50 and 100x30 in `evidence/0C/`: open, a change accepted, after the session and back
- [ ] needs 0B: merge `improve` once 0B is in it, run against the real `inout improve diff --json` and `apply`
- [ ] A fresh reviewer on the whole diff against this plan, fixes, `make test`, `make lint`, final status

Tasks 1 to 4 build on each other's types, so they run in order.
