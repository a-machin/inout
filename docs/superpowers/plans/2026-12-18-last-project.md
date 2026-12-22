# Last project key Implementation Plan

> **Changed on 22 Dec 2026**, when it was brought onto main: the key is the prefix then `shift+tab`, as `tab` is the previous session, and the history is kept by `noteProject` at the end of each update, going by the project column 2 lists. The steps below are as first built; the spec is up to date.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The prefix then `Tab` switches the window back to the project it was in before, landing on the session last open there; pressed again it goes back.

**Architecture:** A most-recent-first list of project ids on the window's shell state, updated in `selectionMoved` whenever the selection's project changes. A new keymap action `last-project` picks the first live project in that list other than the current one and calls `SelectProject`.

**Tech Stack:** Go, Bubble Tea v2, the app's test harness (`internal/app/model_test.go`).

**Spec:** docs/superpowers/specs/2026-12-18-last-project-design.md

## Global Constraints

- Action name `last-project`, label "Last project", prefix menu shown `tab`, menu text "last project", in GroupGlobal after `o`.
- No default direct key.
- Message with nowhere to go, in `m.notice`: `No other project to go back to`.
- The top level ("") counts as a project. Everything (ScopeEverything) doesn't change the project, so it never records a visit.
- UK English in comments and copy, house comment style (plain sentences saying what it is).

## Review Focus

- Start-up: the window's first project must not record "" (top level) as a visit. Test: a window started in Alpha, ctrl+b Tab, gives the message and stays.
- A project archived while remembered: skipped. Test in Task 1.
- A project deleted (gone from m.projects) while remembered: skipped. Test in Task 1.
- The prefix popup/help/README must list the key (readme_keys_test enforces README). Task 2.
- Pressing it with a float up: `SelectProject` already drops floats; covered by using SelectProject.

---

### Task 1: The history and the toggle

**Files:**
- Create: `internal/app/lastproject.go`, `internal/app/lastproject_test.go`
- Modify: `internal/app/block.go` (shell state: `recent []string`, `started bool`), `internal/app/selection_shell.go` (`selectionMoved` calls `m.projectVisited(prev, now)`), `internal/keys/keys.go` (action, label, `All()`, prefix item), `internal/app/keypress.go` (`case keys.LastProject: return m.lastProject()`)

**Interfaces:**
- Produces: `keys.LastProject Action = "last-project"`; `func (m *Model) projectVisited(prev, now Selection)`; `func (m *Model) lastProject() tea.Cmd`.

- [ ] **Step 1: Write the failing tests** in `lastproject_test.go`, on `stepWindow(t, "a1")` (Alpha pa, Beta pb, Gamma pc, top level ""), moving with `pick(h, id)` + `h.answerAll()`, and the key as `h.press("ctrl+b", "tab")` + `h.answerAll()`:
  - `TestLastProjectToggles`: on a1 (Alpha), pick Beta, select tab b2 (`h.m.SelectTab("b2")`, answerAll); press: `wantPlace(..., ScopeProject, "pa", "a1", BlockTerminal)`; press: `"pb", "b2"`; press: `"pa", "a1"`.
  - `TestLastProjectSkipsGoneProjects`: Alpha -> Gamma -> Beta. Mark Beta's previous (Gamma) archived via `h.tabs(projects with pc Archived, h.m.allTabs, h.m.focused)`; press lands on Alpha. Same with Gamma removed from the projects list.
  - `TestLastProjectWithNowhereToGo`: fresh `stepWindow(t, "a1")`, press: `h.m.notice == "No other project to go back to"`, still `"pa", "a1"`.
  - `TestLastProjectCountsTheTopLevel`: Alpha -> pick "" (top level) -> press lands on Alpha -> press lands on top level.
  - `TestEverythingIsNotAVisit`: Alpha -> `h.m.SelectEverything()` -> `h.m.SelectProject("pa")`... then pick Beta, press: lands on Alpha.
- [ ] **Step 2: Run** `go test ./internal/app -run 'LastProject|EverythingIsNotAVisit'`; expected FAIL (undefined / no move).
- [ ] **Step 3: Implement.** `projectVisited`: if `!started`, set started and return (the first selection is where the window is, not a move); if `prev.Project != now.Project`, move `prev.Project` to the front of `recent` (dedupe, cap 20). `lastProject`: walk `recent`, skip the current project and any id that isn't "" and isn't a live, unarchived entry of `m.projects`; first hit -> `m.SelectProject(id)`; none -> `m.notice = "No other project to go back to"`.
- [ ] **Step 4: Run** the same tests, then `go test ./internal/...`; expected PASS.
- [ ] **Step 5: Commit** `feat: the prefix then tab goes back to the last project`.

### Task 2: Help, README and the keymap tables

**Files:**
- Modify: `README.md` (prefix table near line 185, a row `` | `tab` | Back to the last project, on the session you had open there; again to come back | `` and a sentence in the projects paragraph at :427), `internal/keys/keys_test.go` / `menu_test.go` if they list the Global group's items.

- [ ] **Step 1:** Run `go test ./internal/...`; note failures from readme_keys_test / menu tables.
- [ ] **Step 2:** Add the README row and update any table tests to include `tab` "last project".
- [ ] **Step 3:** `go test ./...` and `go vet ./...`; expected PASS.
- [ ] **Step 4: Commit** `docs: README and help list the last project key`.

### Task 3: Real run

- [ ] Build (`make` or `go build ./cmd/...`) into the scratchpad, run it against a throwaway state dir in a separate tab, seed with `scripts/seed-demo` if it exists, and walk: project A -> B -> ctrl+b Tab -> A on the same session -> ctrl+b Tab -> B; fresh start ctrl+b Tab shows the message; prefix popup shows `tab last project`.
