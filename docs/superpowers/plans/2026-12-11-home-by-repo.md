# Home page by repo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `r` on the home page switches the tree to repos, then the projects with tabs in each repo, then those tabs; and the details panel stops being cut off at the right edge.

**Architecture:** All in `internal/app/home.go`. `homeRebuild` makes either today's rows or by-repo rows, depending on a `byRepo` flag kept in `homePage`. A new `homeRepoRow` kind heads each repo; project and tab rows keep their kinds so the tab walk's numbers and clicks (`homeNumber`, `homeClick`) work unchanged.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2, charmbracelet/x/ansi.

**Spec:** `docs/superpowers/specs/2026-12-11-home-by-repo-design.md`

## Global Constraints

- Work in `/Users/aaronmachin/inout-home-by-repo`, branch `home-by-repo`. Never push, never run an installed `inout`, `make install` or `inout restart`. Never write under `~/.config/inout` or `~/.local/share/inout`. No bare `git stash`.
- Tests run with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temp folders and `INOUT_SOCKET` and `INOUT_TAB_ID` set to empty, e.g. `env INOUT_CONFIG_DIR=$(mktemp -d) INOUT_STATE_DIR=$(mktemp -d) INOUT_SOCKET= INOUT_TAB_ID= go test ./internal/app -run 'TestHome'`.
- `make build test lint` must pass. TestInfoIsQuick and TestReplayOnConnect are known flaky; rerun alone.
- Every commit message ends with a blank line then `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- User-facing words: plain UK English, no em-dashes. Strip hint is exactly `r` / `by repo` in the project view and `r` / `by project` in the by-repo view. The no-repo heading is exactly `Not in a repo`. The loose-tabs heading under a repo is the existing `topLevelHeading`.
- A tab's repo is `TabInfo.Repo` (already the git common dir's folder, so worktrees count as their main checkout). Do not add another repo lookup on the server.

## Review Focus

1. A project with tabs in two repos: shows under both, each with only that repo's tabs, and folding it under one repo doesn't fold it under the other.
2. Switching views with a tab highlighted keeps that tab highlighted (unfolding what it's under), including a tab hidden under a fold in the other view.
3. A tab whose `Repo` is empty (server hasn't worked it out yet) or isn't a git repo (a shell in `~`) goes under `Not in a repo`, and moves to its repo when the answer comes, without the highlight jumping.
4. A sub-session whose parent tab is in another repo shows directly under its project, not indented under nothing.
5. Two repos whose folders share a base name (`~/a/inout`, `~/b/inout`) stay two groups, ordered by name then path, and the details panel shows each one's full path.

---

### Task 1: By-repo rows

**Files:**
- Modify: `internal/app/home.go` (row kinds, `homeRow`, `id()`, `label()`, `homePage`, `homeRebuild`, `homeFolders`/`homeFoldersCame`/`homeFoldersMsg`)
- Test: `internal/app/home_test.go`

**Interfaces:**
- Produces:
  - `homeRepoRow` kind (added after `homeTabRow` so existing kind values don't move).
  - `homeRow.repo string`: on every row of the by-repo view, the repo path the row is under (`""` for Not in a repo). Empty in the project view.
  - `homeRow.id()`: in the by-repo view (`r.inRepo` true, a new `bool` field, since `repo` can be `""`): repo row `"repo:"+repo`; any other row `repo + "|" + <the project-view id>`. Project view ids unchanged.
  - `homePage.byRepo bool`.
  - `homePage.gitRepos map[string]bool`: per `TabInfo.Repo`, whether it's a git repo; missing while being worked out.
  - `var repoIsGit = func(dir string) bool` (true when `dir/.git` exists), swapped by tests like `worktreeOf`.
  - `func (m *Model) homeRepoRows() []homeRow`, called by `homeRebuild` when `byRepo` is set.

Rules for `homeRepoRows`:
- A tab's group is its `Repo` when `Repo != ""` and `gitRepos[Repo]` is true; otherwise `""` (Not in a repo).
- Repo rows sorted by `filepath.Base(repo)` then full path; the `""` group last. Only repos with at least one tab.
- Under each repo, at depth 1: project rows in the project view's order (live projects in `m.projects` order, then unlisted ids, then archived ones with `archived: true`), only those with a tab in this repo; then a `homeTopRow` for that repo's tabs with no project, if any. No `homeArchivedRow` heading in this view.
- Tabs at depth 2 + nesting: a tab whose `Parent` is a tab already placed in the same repo and project sits one deeper than that parent; otherwise depth 2.
- `waiting` on repo and project rows counts that group's tabs only, with the same per-tab test `projectWaiting` uses (factor it out if needed, don't duplicate it).
- Label of a repo row: `filepath.Base(repo)`, or `Not in a repo` for `""`.

- [ ] **Step 1: Write the failing tests** in `home_test.go`, using `homeWindowWith`, cloned `homeTabs` with `Repo` set, `fakeWorktrees(t)`, and `repoIsGit` swapped to treat any path under `/r/` as git. Set `m.homePage.byRepo = true` and rebuild (or press `r` once Task 2 exists; here set the field directly). Assert with `homeRowsText`:
  - `TestHomeByRepoTree`: tabs in `/r/kitchen-timer` (project A and loose), `/r/inout` (project B) and `/home/me` (loose) give, in order: `kitchen-timer`, `  A`, `    <tab>`, `  Top level`, `    <tab>`, `inout`, `  B`, `    <tab>`, `Not in a repo`, `  Top level`, `    <tab>`.
  - `TestHomeByRepoProjectInTwoRepos`: project A with one tab in each of two repos shows under both with one tab each; folding A under the first (`p.folded[firstRepo+"|project:A"]`) leaves the second shown.
  - `TestHomeByRepoUnknownRepo`: a tab with `Repo: ""` is under `Not in a repo`.
  - `TestHomeByRepoSubSession`: child tab (`Parent` = parent's ID, `Depth: 1`) in the same repo is one deeper than its parent; with the parent in another repo, the child is at depth 2.
  - `TestHomeByRepoSameBaseName`: `/r/a/inout` and `/r/b/inout` give two `inout` rows in path order.
  - `TestHomeProjectViewUnchanged`: with `byRepo` false the existing `TestHomeTreeGolden` output is unchanged (existing golden files pass untouched).
- [ ] **Step 2: Run them, expect FAIL** (`homeRepoRow`/`byRepo` undefined).
- [ ] **Step 3: Implement** the interfaces above. Work out `gitRepos` in the same off-loop command as worktree folders: `homeFolders` also collects unknown `Repo` values, `homeFoldersMsg` gains `repos map[string]bool`, `homeFoldersCame` stores them and calls `homeRebuild` if `byRepo` is on.
- [ ] **Step 4: Run `go test ./internal/app -run TestHome`, expect PASS.**
- [ ] **Step 5: Commit** `feat(home): by-repo rows`.

### Task 2: The `r` key, drawing and details

**Files:**
- Modify: `internal/app/home.go` (`homeKey`, `homeEnter`, `homeSelect`, `openHome`, `homeTreeRow`, `homeDetails`, `homeStrip`)
- Modify: the help text or docs that list Home's keys, if any (search for `"archive"` near `"new project"` in `internal/`, `docs/`, `README*`); regenerate any help snapshot with `-update`.
- Test: `internal/app/home_test.go`, golden `testdata/home-by-repo.golden`

**Interfaces:**
- Consumes: Task 1's rows, `homeNumber`, `homeArrowCol`, `homeClick`.
- Produces: `func (m *Model) homeSelectTab(tabID string)`: highlights the first tab row with that tab, unfolding what it's under (so `openHome`'s `m.homeSelect(m.focused)` becomes `homeSelectTab(m.focused)` and works in both views).

Behaviour:
- `r` (in `homeKey`'s second `switch k`, beside `n`/`m`/`a`) flips `byRepo`, rebuilds, and keeps the highlight: same tab if a tab was highlighted (`homeSelectTab`); same project if a project was (its first project row); otherwise the first row. Then `homeSync`.
- `homeEnter` on a `homeRepoRow` folds/unfolds it (as the archived heading does), so a click on it does too.
- `homeTreeRow`: a repo row is bold label plus ` ● n` in NeedsYou when waiting, like a project. A tab row's folder label is left off when it equals `filepath.Base(r.repo)` in the by-repo view.
- `homeDetails` for a repo row: title, the full path (`folder(repo, m.home, 1<<16)`, or nothing for Not in a repo), `plural(tabs, "tab")+" in "+plural(projects, "project")` (the "Top level" group doesn't count as a project), and `n waiting on you` in NeedsYou when waiting > 0.
- `homeStrip` adds `{"r", "by repo"}` or `{"r", "by project"}` after `{"/", "search"}`.

- [ ] **Step 1: Write the failing tests:**
  - `TestHomeRToggles`: press `r`, `homeRowsText` starts with the repo row; press `r` again, back to the project view's rows.
  - `TestHomeRKeepsTab`: highlight a tab, press `r`, the same tab is highlighted (`p.rows[p.sel].tab.ID`); fold its project in the project view first and check it still lands on the tab after `r` then `r`.
  - `TestHomeOpenSelectsFocusedByRepo`: with `byRepo` on, `openHome` highlights the focused tab.
  - `TestHomeByRepoNumbers`: in the by-repo view a project row and a loose tab show the same number (`homeLine`) as in the project view; a project under two repos shows its number both times.
  - `TestHomeByRepoEnterRepoFolds` and `TestHomeByRepoDragOntoProject` (press a tab, release on a project row under another repo, a `TypeMoveTab` is sent with that project).
  - `TestHomeByRepoFolderLabel`: tab in `/r/inout` cwd `/r/inout` has no `inout` label; tab cwd `/r/inout-x` (worktree) shows `inout-x`.
  - `TestHomeByRepoStrip`: strip contains `by repo`, then `by project` after `r`.
  - Golden `home-by-repo` from the `TestHomeByRepoTree` fixture with a repo row highlighted (details panel shows path, counts).
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement** the behaviour above.
- [ ] **Step 4: Run `go test ./internal/app`, expect PASS** (write the new golden with `-update` once, read it, check it looks like the spec's sketch).
- [ ] **Step 5: Commit** `feat(home): r switches Home to by repo`.

### Task 3: Details panel cut off at the right edge (d179)

**Files:** found by the investigation; likely `internal/app/home.go` (`homeView`, `homeDetails`'s `say`, `homeTreeRow`) and `internal/app/home_test.go`.

The cause is not known. Use superpowers:systematic-debugging. A's screenshot showed the panel about five columns wide (`Proje`, `Done`, `Idle`, `Last`, `In ~/`, `No fo`), so most likely every row was wider than the window and the frame clipped it, not a narrow `detailW`.

- [ ] **Step 1: Reproduce in a test.** Render `homeView` at several widths (80, 120, 160, 200) with: tab names containing emoji and ambiguous-width glyphs, a cwd longer than the panel with no spaces, long forum post text, numbers of 2 digits (10+ top-level rows), and deep nesting. Assert every line of `homeView(w, h)` has `ansi.StringWidth(line) == w` and the "│" sits at column `homeTreeWidth(w)+1` on every line. Also check `m.tabArea()` against the harness window size. Write down which case breaks it.
- [ ] **Step 2: If no case breaks it,** stop and report what was tried (do not guess a fix); the main session will ask A for the window size and screenshot.
- [ ] **Step 3: Fix the cause** (for example `ansi.Wrap` instead of `ansi.Wordwrap` so long words break; measuring with the same width function the frame uses). The test from Step 1 is the regression test.
- [ ] **Step 4: Run `go test ./internal/app`, expect PASS.**
- [ ] **Step 5: Commit** `fix(home): details panel no longer cut off` with the cause in the body.

### Task 4: Whole-branch check

- [ ] **Step 1:** `make build test lint` with the env from Global Constraints. Expect exit 0.
- [ ] **Step 2:** Fresh-subagent review of `git diff main...home-by-repo` against the spec and this plan, for gaps not style. Fix findings, re-run Step 1.
