# Add and take out Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Prefix `s` lists the open tabs, puts the picked one on a chosen side of the open session, and takes a tab out of a split.

**Architecture:** The palette gains a purpose: with `palette.split` set, its rows are open tabs and "Take out" rows, and accepting one doesn't go anywhere. Picking a tab starts a small window mode, `modeSplitSide`, that waits for a side. Both end in two steps, `AddPane` and `TakeOutPane`, that 1E and 2F also call.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2.

**Spec:** `docs/superpowers/specs/2026-12-23-sp-1D-add-and-take-out-design.md`

**Every task needs 0A**: `internal/layout/panes.go`, `internal/app/panes.go` and the helpers in `internal/app/panes_test.go` (`splitWindow`, `wantPanes`, `wantAlone`, `paneScreen`, `leftPane`, `rightPane`).

## Global Constraints

- `GOFLAGS=-buildvcs=false` in front of every go command; tests through `scripts/test ./internal/<package>`. One heavy command at a time.
- Key: prefix `s`. Action `split-pane`. Menu label "split with a tab" (16 characters, the most allowed). Session group, straight after `v`. No direct key.
- The keys stay in the pane, or the column, they were in after adding.
- With no split and without prefix `s`, the palette lists and draws as before: no golden but the prefix menu's and the popup's changes.
- UK English, no em-dashes. Made-up names only, and no home folder paths.
- Commits end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.
- `internal/app/panes.go` and `model.go` belong to 0A or `main`: only the edits named here.

## Review Focus

1. The picked tab closes while the user chooses a side: nothing is added, the bar says why, and the `h` never reaches a program (Task 3).
2. An agent moves the window to another session while the list or the side question is up: nothing is added out of sight (Tasks 2 and 3).
3. A paste while choosing a side: ends the mode, no pane is added (Task 3).
4. The user types the name of a tab already in the split to add it again: only "Take out <name>" shows, never a second row that does nothing (Task 2).
5. A window too narrow for the split it's in: taking out still works from the list (Task 4).

## Files

| File | What for |
|---|---|
| Create `internal/app/splitpick.go`, `splitpick_test.go` | The steps, the rows, the side mode |
| `internal/app/palette.go` | The purpose, the two groups, title, hints, accept |
| `internal/app/palettehistory.go` | `⌥t` and `⌥s` do nothing with a purpose |
| `internal/app/model.go` | `modeSplitSide` and `splitting *splitPick` |
| `internal/app/keypress.go`, `tabcoming.go`, `floatscope.go` | Dispatch, and what happens in a float |
| `internal/app/hints.go`, `strip.go`, `view.go` | Hints, the question in the bar, no cursor while it's asked |
| `internal/app/panes.go` | `besideIn`, if 0A hasn't added it (asked in p22) |
| `internal/keys/keys.go`, `menu_test.go`, `README.md` | The key |

---

### Task 1: The two steps

**Files:** Create `internal/app/splitpick.go`, `internal/app/splitpick_test.go`. Modify `internal/app/panes.go` only if `besideIn` isn't there.

**Interfaces:**
- Consumes: `SplitBeside(tab, at string, side layout.Side) string`, `LeaveSplit(tab string)`, `otherPanes() []layout.Pane`, `splitWith(tab string) int`, `splitFits(layout.Panes) bool`, `goToTab(id string)`.
- Produces:
  - `func (m *Model) besideIn(tab, at string, side layout.Side) layout.Panes` in panes.go: the split `SplitBeside` would make. `SplitBeside` calls it.
  - `func (m *Model) AddPane(tab, at string, side layout.Side) bool`
  - `func (m *Model) TakeOutPane(tab string)`
  - `func (m *Model) sidesFor(tab, at string) []layout.Side`: those with room, in the order right, down, left, up. `tab` may be "" before one is picked, so it puts a stand-in id `"new"` there.
  - `func (m *Model) paneName(t protocol.TabInfo) string`: `harnessName(t)` for a harness; "Forum", "Board" or "Notes" plus " · " and the project's short name for those kinds; otherwise what `paletteSessions` calls it. Take that label out of `paletteSessions` into this function so there's one.

- [ ] **Step 1: Write the failing tests**

```go
func TestAddPaneOnEachSide(t *testing.T) {
	for side, want := range map[layout.Side][]string{
		layout.SideLeft: {"b", "a"}, layout.SideUp: {"b", "a"}, layout.SideRight: {"a", "b"}, layout.SideDown: {"a", "b"},
	} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		if !h.m.AddPane("b", "a", side) {
			t.Fatalf("side %d: %s", side, h.m.notice)
		}
		if got := h.m.splits[0]; !slices.Equal(got.Tabs(), want) || got.Stacked != (side == layout.SideUp || side == layout.SideDown) {
			t.Errorf("side %d: %+v", side, got)
		}
		if h.m.focused != "a" {
			t.Errorf("side %d: the keys went to %s", side, h.m.focused)
		}
	}
}

func TestAddPaneSaysWhyNot(t *testing.T) {
	h := start(t, testSettings(t), 100, 14, threeTabs)
	if h.m.AddPane("b", "a", layout.SideDown) || h.m.notice != noPaneRoom || len(h.m.splits) != 0 {
		t.Fatalf("notice %q, splits %v", h.m.notice, h.m.splits)
	}
}

func TestTakingOutThePaneWithTheKeysGivesThemToTheNext(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	h.m.TakeOutPane("a")
	if h.m.focused != "b" || len(h.m.panes()) != 2 || h.m.splitWith("a") >= 0 || !h.m.isTab("a") {
		t.Fatalf("focused %s, panes %v", h.m.focused, h.m.panes())
	}
	if h.m.notice != "zsh is out of the split, and still open" { // a's name in threeTabs
		t.Errorf("notice %q", h.m.notice)
	}
	h.m.TakeOutPane("c")
	h.wantAlone("the last but one out", "b")
	if len(h.m.splits) != 0 {
		t.Errorf("splits %v", h.m.splits)
	}
	h.srv.none(t, protocol.TypeClose)
}
```
Also `TestTakingOutAnotherPaneKeepsTheKeys` (split a and b on a, `TakeOutPane("b")`: `wantAlone(…, "a")`), and `TestSidesFor`: on 200x50 all four in the order above; in a window with height for one pane only, right and left; in 100x14, none. Check the sizes against `m.splitArea()` and use ones that give those answers. Assert that `sidesFor` leaves `m.splits` and the sent messages alone.

- [ ] **Step 2:** `cd internal/app && GOFLAGS=-buildvcs=false go test . -run 'AddPane|TakingOut|SidesFor'`. Expected: doesn't build, `AddPane undefined`.
- [ ] **Step 3: Implement.** `TakeOutPane` returns early for a tab in no split. When `tab == m.focused` it goes to the next pane with `goToTab` before `LeaveSplit`: `otherPanes()[0]`, or, when the split has no room to show, the first other of its `Tabs()`. Set the notice last, with the name uncut by project: `sessionName(m.projects, t)`.
- [ ] **Step 4:** Run the same command, then `-run 'Pane|Split|Palette'`. Expected: ok.
- [ ] **Step 5:** Commit: `feat: steps to add a pane and take one out`.

### Task 2: The list

**Files:** Modify `internal/app/palette.go`, `internal/app/palettehistory.go`, `internal/app/splitpick.go`. Test: `splitpick_test.go`.

**Interfaces:**
- Consumes: Task 1.
- Produces:
  - `type splitPick struct{ at, tab string }`: the session it was asked for in, and the tab picked ("" until then).
  - `palette.split *splitPick`, nil for the ordinary palette.
  - `func (m *Model) openSplitPicker() tea.Cmd`
  - `func (m *Model) splitRows(q string) []palItem`, which `paletteResults` returns first thing when `split` is set.
  - `func (m *Model) splitPicked(it palItem) tea.Cmd`, which `paletteAccept` calls after closing the palette. In this task a tab row only sets `m.splitting` and `m.mode`.
  - Row kind `palTakeOut`; groups `paletteTakeOut` ("IN THIS SPLIT") and `palettePages` ("MAIN AGENTS AND PAGES"). A tab `paletteSessions` leaves out is kind `palSession` with a new field `page bool`, which picks its group.
  - On Model: `splitting *splitPick`, and `modeSplitSide` at the end of the mode list.

`openPalette(viaColon)` keeps its signature; what it shares with `openSplitPicker` moves to `openPaletteFor(viaColon bool, split *splitPick)`. The picker sets `history.only = openOnly`, so the server is only asked about open tabs.

- [ ] **Step 1: Write the failing tests**, on `palWindow(t, "sd", "ab1c")` with `h.m.openSplitPicker()`:

| Test | Asserts |
|---|---|
| `TestSplitListHasEveryOtherOpenTab` | the tab ids of the rows are exactly those of `palTabs` less `ab1c`, once each: `h`, `loose`, `sdf`, `sdm`, `ab1b`, `drf`, `drm`, `dr5k`, `dr5f`. Add a board, a notes tab and an open tab of archived project `old` to the window's tabs, and those are listed too |
| `TestSplitListFromABuilderHasItsMainAgent` | typing `main` highlights `sdm`; from `sdm`, typing `1C` highlights `ab1c` |
| `TestSplitListTakesOut` | with `ab1b` beside `ab1c`: the first rows are "Take out …" for both, the highlight is on neither, and typing `Expired` leaves only the take-out row for `ab1b` |
| `TestTakeOutFromTheList` | that row and enter: `ab1b` is in no split, still in `allTabs`, no `TypeClose` sent, `ab1c` focused, `m.mode == modeTab` |
| `TestSplitListSaysATabIsInAnotherSplit` | with `dr5k` and `dr5f` in a split, highlighting `dr5k` draws "In another split: it leaves that one and comes here" in the box |
| `TestSplitListHistoryIsOpenTabsOnly` | with `withFinds`, an answer holding a closed session, `ab1c`, `ab1b` (already listed by name) and `dr5k` (not matching by name) adds only `dr5k` |
| `TestSplitListHasNoFilters` | `alt+t` and `alt+s` leave `history.only == openOnly` and the rows as they were |
| `TestSplitListEscChangesNothing` | esc: `splits` nil, mode `modeTab`, focused as before, no `TypeShow` with panes |
| `TestSplitRefusedBeforeTheList` | no room on any side: no float opens, notice is `noPaneRoom`. In a split with no more room the list opens with only take-out rows. With one open tab: "No other tab is open". With no session open: "Open a session first" |
| `TestSplitListAfterTheWindowMoved` | list open, then the server focuses another tab, then enter: nothing added, notice "The session changed, so nothing was added" |
| `TestOrdinaryPaletteHasNoneOfThis` | `openPalette(false)`: no rows of kind `palTakeOut` or with `page` set, and `⌥t` still turns the filter on |

- [ ] **Step 2:** `go test . -run 'Split|TakeOut|OrdinaryPalette'`. Expected: doesn't build.
- [ ] **Step 3: Implement.** Decisions the tests don't settle:
  - Order with nothing typed: take-out rows, RECENT, SESSIONS, pages. Take-out rows score -1 then, so `paletteBest` passes over them unless there's nothing else.
  - Which tabs are pages: those of `m.allTabs` without a row in `paletteSessions("")`, never by kind.
  - Page order: the viewed project first, then `barorder.ProjectRows`, the rest, then the top level; within one, the harness first, then the order they're in.
  - A page scores the best of `sessionScore` and `bestMatch(q, paneName(t))`.
  - `paletteRecentRows` gets sessions and pages together, so a recent forum counts.
  - Empty query text: "Pick a tab to put beside " and the session's name. In a split without room: "Take a tab out of this split".
  - Hints: `⏎` "pick" ("take out" on such a row), tab "next group", move, esc "close" last.
- [ ] **Step 4:** Same command, then `-run 'Palette|Split|Look'`. Expected: ok, with no golden changed.
- [ ] **Step 5:** Commit: `feat: the palette can pick a tab to put beside this one`.

### Task 3: The side

**Files:** Modify `internal/app/splitpick.go`, `keypress.go` (the `m.mode` switch in `key`), `hints.go`, `strip.go`, `view.go` (`cursorAt`'s list of modes without a cursor). Test: `splitpick_test.go`.

**Interfaces:**
- Consumes: `m.splitting`, `sidesFor`, `AddPane`.
- Produces: `func (m *Model) splitSideKey(k string)`, `func (m *Model) splitSideHints() []Hint`.

- [ ] **Step 1: Write the failing tests**

| Test | Asserts |
|---|---|
| `TestPickATabThenASide` | for each of `h j k l left down up right`: open, type `Expired`, enter, the key: `ab1b` on that side of `ab1c`, keys still in `ab1c`, mode `modeTab`, nothing sent as `TypeKey` |
| `TestEnterTakesTheFirstSideWithRoom` | right where it fits; below in a window too narrow for two side by side and tall enough for a stack |
| `TestAThirdPane` | from a split of `ab1c` and `ab1b`, adding `sdm` below: three panes, keys in `ab1c` |
| `TestATabMovesFromAnotherSplit` | `dr5k` from its split with `dr5f`: one split left, `dr5k` in it |
| `TestSideQuestionInTheBar` | the bar has "Put 1B Expired sign-in prompt" and hints left, below, above, right, `⏎ right`, esc cancel; with only stacking possible it offers no left or right |
| `TestASideWithoutRoom` | pressing it: `noPaneRoom`, still `modeSplitSide`, and a side with room then works |
| `TestEscAtTheSideChangesNothing` | `splits` nil, mode `modeTab`, nothing sent |
| `TestOtherKeysAtTheSideReachNothing` | `x`, `1`, `ctrl+b`: no `TypeKey` sent, still `modeSplitSide` |
| `TestThePickedTabClosesAtTheSide` | the tabs message drops it, then `h`: nothing added, notice "That tab has closed", mode `modeTab`, no `TypeKey` |
| `TestTheWindowMovesAtTheSide` | the server focuses another tab, then a pause past `typingPause`, then `h`: nothing added, "The session changed, so nothing was added", no `TypeKey` |
| `TestAPasteAtTheSideEndsIt` | mode `modeTab`, `splits` nil |

- [ ] **Step 2:** `go test . -run 'Side|ThirdPane|MovesFrom|PickATab|EnterTakes'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The bar's text goes in `barLead` as rename's does: "Put " in the mode style, then `paneName`. Sides are named left, below, above, right. A hint's `Press` is its key, so a click on it works. The checks for a closed tab and a moved window come before the side is read, and after esc.
- [ ] **Step 4:** Same command. Expected: ok.
- [ ] **Step 5:** Commit: `feat: choose the side a tab goes on`.

### Task 4: The key

**Files:** Modify `internal/keys/keys.go`, `internal/keys/menu_test.go` (`TestPrefixLetters`), `internal/app/keypress.go` (`do`), `tabcoming.go` (`aboutOpenTab`), `floatscope.go` (the "That key is for a session" case), `README.md`, four goldens. Test: `splitpick_test.go`.

**Interfaces:**
- Produces: `keys.SplitPane Action = "split-pane"`, label "Split with another tab", next to `SideView` in the constants, labels and `All()`; `on("s", "split with a tab", SplitPane)` after `v`.

- [ ] **Step 1: Write the failing tests**
  - `"s": SplitPane` in `TestPrefixLetters`.
  - `TestPrefixSFromStartToEnd`: `h.press("ctrl+b", "s")`, type, enter, `l`: two panes and the keys where they were. Then `ctrl+b`, `s`, the pane's name, enter: `wantAlone`.
  - `TestPrefixSFromAColumn`: focus on `BlockList`, the same: the split is made and focus is still `BlockList`.
  - `TestPrefixSInAFloat`: in the project float the notice is "That key is for a session, not a tab of a float" and no palette opens.
  - `TestPrefixSInANarrowWindow`: in a split, shrink the window below its least, then take the other pane out from the list: `splits` nil.
- [ ] **Step 2:** `scripts/test ./internal/keys`. Expected: FAIL on `s`.
- [ ] **Step 3: Implement**, and in `README.md`: the Session table row after `v`, "Split: put another open tab beside this session, or take one out of the split"; `split-pane` in the action names; and a short "Split panes" section after the improve-prompt one, saying what the two steps are, that a tab taken out goes on running, and that a pane needs 42 columns and 8 rows.
- [ ] **Step 4:** `go test ./internal/app -run 'TestLook(PrefixMenu|KeyPopup)' -update`, then `git diff --stat`: only `prefix-menu-80x24`, `-100x30`, `-200x50` and `popup` change, each by the new line and what it moves. Then `scripts/test ./internal/app ./internal/keys`. Expected: ok.
- [ ] **Step 5:** Commit: `feat: prefix s splits the session panel with another tab`.

### Task 5: Pages in a narrow pane, and the whole thing by hand

**Files:** Test: `internal/boardview/boardview_test.go`, `internal/notesview/notesview_test.go`, `internal/forumview/forumview_test.go`.

- [ ] **Step 1:** In each, `TestInTheSmallestPane`: the view with some content at 40 by 6 doesn't panic, and no line is wider than 40 or row past the sixth. If one fails, post it to `main` with the output: those packages aren't 1D's to change. Keep only the tests that pass.
- [ ] **Step 2:** In a throwaway InOut (temporary HOME, `INOUT_STATE_DIR`, `INOUT_CONFIG_DIR`): add on each side, add a third, move one from another split, take one out from the other pane and from its own, a forum and a board as a pane, 80 by 24. Stop only what this started.
- [ ] **Step 3:** Merge `split-panes`, run `GOFLAGS=-buildvcs=false scripts/test ./internal/app ./internal/keys ./internal/boardview ./internal/notesview ./internal/forumview`.
- [ ] **Step 4:** A fresh subagent reviews the diff against this plan for gaps. Fix what it finds and rerun.
- [ ] **Step 5:** Check the whole diff for real names, hosts and home folder paths. Post `status` to `main`.
