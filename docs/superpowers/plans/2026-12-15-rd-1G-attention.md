# 1G Attention Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** S07's toast and W2's notifications list as 0A overlays that never take keys or move focus, with read state that means "since you looked".

**Architecture:** Read state (`noteread.go`) and row building (`notelist.go`) are pure and tested without drawing. The toast and the list each implement 0A's `Overlay`; a small selection-change hook records visits and hides the list. Today's `modeNotifications` page goes.

**Tech Stack:** Go, Bubble Tea v2, lipgloss; tests in `internal/app` with the fake server (`start`, `press`, `server`, `golden`).

**Spec:** `docs/superpowers/specs/2026-12-15-rd-1G-attention-design.md`

## Global Constraints

- Neither overlay ever changes `m.FocusedBlock()` or `m.Selection()` by showing, hiding or fading; keys typed while either shows reach the PTY.
- Toast: terminal top-right, width `min(48, term.W-4)` (at least 14), height 4; shows 4s; fades in three 150ms steps; Motion off = gone at 4s.
- List: terminal top-right, width `min(56, term.W-4)`, height content capped at `term.H-2`; title `NOTIFICATIONS · N new` / `click to go`; footer `^⇧g go to top · ^b N hide`; empty `Nothing today`.
- Headings `NEEDS YOU`, `SINCE YOU LOOKED`. Glyphs ● needs_you, ✦ look, ✓ done, ◌ started, # forum, ◆ plugin "decisions", `·` everything else. Purple only on ● ✦ ◆.
- Rows stop at local midnight. Times: relative under NEEDS YOU, `15:04` below.
- No new keys: `keys.GoToNeedsYou` (ctrl+shift+g, prefix g) and `keys.Notifications` (prefix N).
- Files outside 1G's (model.go, keypress.go, mouse.go, view.go, topbar.go, appstate.go, server history) change only in the lines each task names (forum p49).
- Commit style: `feat(app): ...`, ending with the Co-Authored-By line.

## Review Focus

1. Two windows open: one window's save mustn't turn the other's read rows bold again (Task 1 test `TestReadsMergeKeepsLaterVisit`).
2. A history entry from a float tab: reads and goes as its parent session (Task 2 `TestRowsFloatEntryIsItsParent`).
3. A row whose session has closed: says so in the bottom bar, list stays (Task 4 `TestGoingToAClosedSessionSaysSo`).
4. Window narrower than 149 columns (terminal alone): toast and list still fit inside the terminal (Task 3/4 goldens at 120x30).
5. Toast arriving while a float is open: drawn above it, float stays open and keeps keys (Task 3 `TestToastOverAFloatLeavesItOpen`).

## Order and parallel groups

- Group A (now, no dependencies): Task 1, Task 2 in parallel. Task 2's forum/started parts use `protocol.NotifyForum`/`NotifyStarted`: if rd-facts isn't merged, define nothing new; mark those tests `t.Skip("needs 0B")` and unskip in Task 6.
- Group B (after main posts rd-shell merged into redesign, then `git merge redesign`) **[0A]**: Task 3, then Task 4 and Task 5 (4 and 5 touch the same hook; run in order).
- Group C (after rd-facts merged) **[0B]**: Task 6.
- Then Task 7 (goldens and the never-moves tests), Task 8 (real run).

---

### Task 1: Read state

**Files:**
- Create: `internal/app/noteread.go`, `internal/app/noteread_test.go`
- Modify: `internal/app/appstate.go` (two fields; the save path re-reads and merges)

**Interfaces:**
- Produces:
  - `type noteReads struct { Seen int64; Visited map[string]int64; Shown int64 }` (unix seconds, as `Notification.At`)
  - `func (r noteReads) read(n protocol.Notification, tab string) bool` — `tab` is the entry's session after float-to-parent mapping; true if `n.At <= r.Seen`, or `tab != "" && r.Visited[tab] >= n.At`, or `tab == "" && r.Shown >= n.At`. Forum entries are decided in Task 2, not here.
  - `func (r *noteReads) visit(tab string, at int64)`
  - `func mergeReads(a, b noteReads) noteReads` — max per tab, max Shown, max Seen
  - `func (r *noteReads) prune(now time.Time)` — drops Visited older than yesterday's local midnight
  - `appState.NotesVisited map[string]int64 json:"notesVisited,omitempty"`, `appState.NotesShown int64 json:"notesShown,omitempty"`
  - `m.reads noteReads` on the Model, loaded at start beside `notesSeen` (model.go:306 area)

- [ ] **Step 1: Failing tests** in `noteread_test.go`: `TestReadByFloor` (At 100, Seen 100 → read; At 101 → unread), `TestReadByVisit` (Visited["t1"]=200: entry t1 At 150 read, At 250 unread, entry t2 At 150 unread), `TestReadTablessByShown`, `TestReadsMergeKeepsLaterVisit` (a{t1:100,t2:300} + b{t1:200} → {t1:200,t2:300}), `TestPruneDropsBeforeYesterday`, `TestSavedReadsSurviveRestart` (save through appstate, start a new model from the same state dir, Visited intact), `TestClosingNoLongerMovesSeen` (show then hide the list → `m.reads.Seen` unchanged).
- [ ] **Step 2:** `go test ./internal/app -run 'TestRead|TestPrune|TestSavedReads|TestClosingNo' ` → FAIL.
- [ ] **Step 3:** Implement. The app.json save that writes these fields re-reads the file first and stores `mergeReads(disk, mine)`. `notesSeen` keeps its field and meaning as the floor; `closeNotifications` stops setting it.
- [ ] **Step 4:** Same command → PASS; `go test ./internal/app` still passes.
- [ ] **Step 5:** Commit `feat(app): notifications are read once you've been to their session`.

### Task 2: List rows

**Files:**
- Create: `internal/app/notelist.go`, `internal/app/notelist_test.go`

**Interfaces:**
- Consumes: `noteReads` (Task 1).
- Produces:
  - `type noteRow struct { Heading string; Glyph, Kind, Who, What, Project string; At int64; Relative, Unread bool; Tab string; ForumProject string; Count int }` — a heading row has only `Heading` set; `Tab` is the session to go to (parent of a float); `ForumProject` set on folded forum rows.
  - `type noteInput struct { History []protocol.Notification; Tabs []protocol.TabInfo; Projects []protocol.ProjectInfo; Reads noteReads; Open string; Now time.Time }` — `Open` is the open session, which counts as visited at `Now`.
  - `func noteRows(in noteInput) []noteRow`
  - `func noteUnread(rows []noteRow) int`
  - `func noteGlyph(n protocol.Notification) string`
  - `func (m *Model) noteInput() noteInput` and `func (m *Model) notesUnread() int` (1C's 🔔 count)

- [ ] **Step 1: Failing tests:**
  - `TestRowsPinNeedsYouOldestFirst`: tabs t1 needs_you Since 100, t2 Look LookAt 50 → rows `NEEDS YOU`, t2 (✦), t1 (●), then `SINCE YOU LOOKED`.
  - `TestRowsNeedsYouText`: t1 NeedsYou "wants to run make test", project "Decisions revamp" → `What` "wants to run make test", `Project` "Decisions revamp", `Relative` true.
  - `TestRowsSinceYouLookedNewestFirstAndToday`: entries at 09:55, 10:58 today and 23:00 yesterday → 10:58, 09:55 only.
  - `TestRowsSkipPinnedSessionsEntries`: needs_you entry for t1 while t1 is pinned → not under SINCE YOU LOOKED.
  - `TestRowsGlyphs`: one entry per kind → ● ✦ ✓ ◌ # ◆ (plugin "decisions") and `·` for stopped, offer, inout, plugin "tally".
  - `TestRowsFoldForumPerProject` **[0B]**: 3 forum entries in project P with ForumNew 2 → one unread row Count 2 and one read row Count 1, `ForumProject` P.
  - `TestRowsFloatEntryIsItsParent`: entry Tab f1 where f1.FloatOf "t1" → `Tab` "t1"; visiting t1 reads it.
  - `TestRowsOpenSessionCountsAsVisited`: entry for `Open` at Now-1 → read.
  - `TestUnreadCount`: rows with 3 unread (one pinned) → `noteUnread` 3.
- [ ] **Step 2:** `go test ./internal/app -run 'TestRows|TestUnreadCount'` → FAIL.
- [ ] **Step 3:** Implement. Project for an entry: `n.Project` when that field exists (Task 6), else its tab's `ProjectID`; forum entries with no project are left out. Pinned NEEDS YOU uses `waitingOrder` (toast.go:169). "Today" is `Now` truncated to local midnight.
- [ ] **Step 4:** Same command → PASS.
- [ ] **Step 5:** Commit `feat(app): the notifications list's rows, pinned, folded and read`.

### Task 3: Toast overlay [0A]

**Files:**
- Modify: `internal/app/toast.go`, `internal/app/model.go` (the toast tick and new fade tick cases only), `internal/app/view.go` (remove the old toast layer)
- Test: `internal/app/toast_test.go`, `internal/app/note_test.go`

**Interfaces:**
- Consumes: 0A `Overlay`, `ShowOverlay`, `HideOverlay`, `SelectTab`, `Focus(BlockTerminal)`, `Selection`, `FocusedBlock`; `m.notesShowing()` from Task 4 (stub false until then).
- Produces:
  - `type toastOverlay struct{}` (Name `"toast"`), `func toastRect(term layout.Rect) layout.Rect`
  - `toast.phase int` (0 showing, 1-2 fading, 3 gone), `type toastFadeMsg struct{}`, `const toastFadeStep = 150 * time.Millisecond`
  - `func (m *Model) goTo(tab string) tea.Cmd` — `SelectTab(tab)` then `Focus(BlockTerminal)`; a harness tab opens its float instead (1F's call). Used by Tasks 4 and 5.
  - `goToNeedsYou` order: toast (phase < 3) → list's top unread NEEDS YOU row → oldest waiting.

- [ ] **Step 1: Failing tests:** `TestToastTopRightOfTerminal` (200x50: box's right edge one column inside the terminal border, first row under the title), `TestToastSaysWhatS07Says` (line 1 contains `● 5J1 Esc back to Claude · needs you`, line 2 contains `Allow Bash(make test)?` and `^⇧g go`), `TestToastFadesInThreeSteps` (after 4s phase 1, +150ms phase 2, +150ms gone), `TestToastMotionOffGoesAtOnce`, `TestClickToastGoesThere` (Selection().Tab becomes t2, focus terminal, toast gone), `TestToastNeverMovesFocus` (toast arrives with focus on column 2 → FocusedBlock and Selection unchanged; typed "x" reaches the PTY when focus is terminal), `TestToastOverAFloatLeavesItOpen`, `TestForumAndStartedDontToast` **[0B]**, `TestGoToNeedsYouPrefersToast`. Update today's toast tests' placement expectations from top-centre to top-right.
- [ ] **Step 2:** `go test ./internal/app -run 'TestToast|TestNote|TestClickToast|TestGoToNeedsYou'` → new ones FAIL.
- [ ] **Step 3:** Implement. Show the overlay when a toast starts, hide it at phase 3 or when the list shows. Motion off: `settings.Motion` resolved the way motion.go resolves it.
- [ ] **Step 4:** Same command → PASS; `go test ./internal/app` passes.
- [ ] **Step 5:** Commit `feat(app): the toast sits in the terminal's top-right and fades out`.

### Task 4: List overlay [0A]

**Files:**
- Modify: `internal/app/notifications.go`, `internal/app/keypress.go` (the Notifications action and the removed `modeNotifications` branch), `internal/app/mouse.go` (removed `notifyClick` route), `internal/app/view.go` (removed `notesBox` layer), `internal/app/model.go` (`modeNotifications` constant), `internal/app/topbar.go` (`notesUnseenCount` → `notesUnread`)
- Test: `internal/app/notifications_test.go` (replace today's tests)

**Interfaces:**
- Consumes: `noteRows`, `noteUnread` (Task 2), `m.reads` (Task 1), `goTo` (Task 3).
- Produces: `type notesOverlay struct{ scroll int }` (Name `"notifications"`), `func (m *Model) toggleNotifications()`, `func (m *Model) hideNotifications()`, `func (m *Model) notesShowing() bool`, `func (m *Model) goToNote(r noteRow) tea.Cmd`.

- [ ] **Step 1: Failing tests:** `TestPrefixNTogglesTheList`, `TestListNeverTakesKeys` (list showing, type "abc" → PTY gets "abc", FocusedBlock and Selection unchanged), `TestListTitleCountsUnread` (`NOTIFICATIONS · 2 new`), `TestListClickGoesAndHides` (click t1's row → Selection().Tab t1, list hidden, t1's rows read, count drops), `TestGoingToAClosedSessionSaysSo`, `TestListWheelScrolls`, `TestListShowingMarksTablessShown`, `TestListDoesntCloseAFloat`, `TestCtrlShiftGFromListGoesToTopUnreadNeedsYou`, `TestListEmptySaysNothingToday`, `TestForumRowOpensThatForum` **[0B]**.
- [ ] **Step 2:** `go test ./internal/app -run 'TestPrefixN|TestList|TestGoingTo|TestCtrlShiftGFromList|TestForumRow'` → FAIL.
- [ ] **Step 3:** Implement. Showing re-reads app.json reads and merges. Draw: bold unread, dim read, ● ✦ ◆ purple, time right-aligned. Delete `notifyList`, `notifyKey`, `notifyClick`, `notesBox`, `modeNotifications`.
- [ ] **Step 4:** Same command → PASS; `go test ./internal/app` passes (remove tests only about the old page).
- [ ] **Step 5:** Commit `feat(app): the notifications list is an overlay that never takes keys`.

### Task 5: Going somewhere hides the list and records a visit [0A]

**Files:**
- Modify: `internal/app/noteread.go`. Uses 0A's `func (m *Model) OnSelect(f func(prev, now Selection))` (main, p53). If 0A didn't add it, add exactly that in 0A's selection file, called from SelectTab/SelectProject/SelectEverything and server-driven moves, and list it in the status
- Test: `internal/app/noteread_test.go`

**Interfaces:**
- Produces: `func (m *Model) notesOnSelect(prev, now Selection)`, registered with `m.OnSelect` at start — when `now.Tab != prev.Tab`: `m.reads.visit(prev.Tab, now)` and `visit(now.Tab, now)`, save, `hideNotifications()`.

- [ ] **Step 1: Failing tests:** `TestListHidesWhenYouGoSomewhere` (list showing, ctrl+shift+n to the next session → hidden), `TestSwitchingSessionsReadsItsRows` (no list involved: go to t2 via column 2 → t2's done row read).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run → PASS.
- [ ] **Step 5:** Commit `feat(app): going to a session reads its notifications and hides the list`.

### Task 6: Forum, started and Notification.Project [0B]

**Files:**
- Modify (only if 0B's final status says it didn't take p31): `internal/protocol/protocol.go` (the one field), `internal/server/history.go` (`record` fills `Project` from the tab's project), `internal/server/history_test.go`
- Test: unskip the **[0B]** tests in Tasks 2-4

- [ ] **Step 1:** `TestHistoryEntryCarriesProject` (server) if adding the field. **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `go test -race ./internal/server -run TestHistory ./internal/app` → PASS (server package takes about 8 minutes in full; run the one test).
- [ ] **Step 5:** Commit `feat(server): history entries say which project they're about`.

### Task 7: Goldens and the never-moves checks

**Files:**
- Test: `internal/app/attention_look_test.go`, `internal/app/testdata/toast-200x50.golden`, `toast-120x30.golden`, `notifications-200x50.golden`, `notifications-120x30.golden`

- [ ] **Step 1:** Tests `TestToastGolden` and `TestNotificationsGolden` at both sizes: toast over a session with focus on the terminal; list with NEEDS YOU (one ●, one ✦), SINCE YOU LOOKED with unread ✓ and # rows and read ✓ ◌ rows, using fixed `Now`.
- [ ] **Step 2:** `go test ./internal/app -run 'TestToastGolden|TestNotificationsGolden' -update`, then read each golden against S07 and W2 panel 2; fix drawing until it matches.
- [ ] **Step 3:** `make test && make lint` → both pass.
- [ ] **Step 4:** Commit `test(app): goldens for the toast and the notifications list`.

### Task 8: Real run and evidence

- [ ] **Step 1:** `R=.../wt-run.sh; $R 1G /Users/aaronmachin/inout-rd-attention start 200 50`, seed with `scripts/seed-demo`, focus 5K1, flip 5J1 to needs-you with seed-demo.
- [ ] **Step 2:** Capture `S07-toast` (text and shot) within 4s; `W2-1-row` (1C's 🔔 row if merged), `W2-2-list` after ctrl+b N, `W2-3-went` after ctrl+shift+g, `W2-4-toast-finished` after flipping a session to done.
- [ ] **Step 3:** Try a click on the toast and on a list row (tmux mouse), ctrl+b N twice; confirm keys typed with the list up reach the terminal.
- [ ] **Step 4:** Write `evidence/1G/README.md`: each capture beside its board, what differs and why (toast top-right not W2 panel 4's bottom-right; macOS click-through not built, d241; anything 0B didn't supply).
- [ ] **Step 5:** `$R 1G ... stop`.
