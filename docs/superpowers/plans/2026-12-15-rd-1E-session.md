# 1E Session block and record Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fill 0A's Session block stub so it spells out the highlighted session (S05, S11), add Claude's record float (W3 panel 1) and the in-block close question (W3 panel 2).

**Architecture:** Pure line builders in `sessionlines.go` turn a `protocol.TabInfo` (plus its decisions badge) into the block's lines; `sessionblock.go` implements 0A's `Block` with a small state (picked link, close question); `recordfloat.go` implements 0A's `Float`. Links open through `open.go`. Everything reads 0B's facts off the `tabs` message; no new server request.

**Tech Stack:** Go, Bubble Tea v2, lipgloss, InOut's internal/app test harness and goldens.

**Spec:** `docs/superpowers/specs/2026-12-15-rd-1E-session-design.md`

## Global Constraints

- Build only after `git -C /Users/aaronmachin/inout-redesign merge-base --is-ancestor rd-shell redesign` and the same for `rd-facts` both succeed and main has posted it; then `git merge redesign` into `rd-session`.
- Files you may change: `internal/app/sessionblock.go`, `sessionlines.go`, `recordfloat.go`, `open.go` and their `_test.go`; goldens `internal/app/testdata/session-*.golden`; `internal/builtin/notes/inout-plugin.toml` (only the ctrl+shift+o line); Task 2's listed lines. Anything else is a forum request (0B/main server, 1H keys, 1F floats).
- Goldens at 200x50 (decided.md, Records).
- Colours from the boards via `internal/theme` (1C sets theme.NeedsYou to #c79bff): working #e5b567, needs-you/◆ purple, done #7fc98f, muted #8f95a0, plan bar #4fc1c9.
- UI text exactly as the spec's tables: `o record · x close`, `◌ working 2m · Edit pane/text.go`, `Plan ▰▰▰▱▱ 3 of 5`, `Context 38% · ◆ 1 decision`, `Close 5K1 Text box?`, `y close · n keep`, `5K1 Text box · record`, `o / esc close`, `tab links · ⏎ open · d decision · esc close`.
- Never run `inout` against A's server; real runs only through `wt-run.sh 1E`.
- Commit style: `feat(app): ...`, ending with the Co-Authored-By line.

## Review Focus

1. A tab vanishes (closed elsewhere) while the block, the close question or the record float shows it: block falls back to the new selection, question and float close without panicking. Test in Task 5 (`TestAskCloseTabGone`) and Task 6 (`TestRecordFloatTabGone`).
2. Very long Summary / Now / tool / link labels and CJK or emoji text: every line stays within the block width (lipgloss width, not len). Test in Task 1 (`TestLinesFitWidth`).
3. Record with links but no branch (not a git folder), or branch but no record: link walk wraps correctly with 1 or 0 links. Test in Task 4 (`TestLinkWalkEdges`).
4. A tabs update arrives while a link is picked and the link list shrinks: pick is clamped, never out of range. Test in Task 4 (`TestPickClampedOnUpdate`).
5. x pressed twice, or y after the tab has gone done: one TypeClose only. Test in Task 5 (`TestCloseSendsOnce`).

## Parallel groups

Task 1, then Task 2 (independent of 1, can run beside it). Task 3 after 1. Tasks 4 and 5 both edit `sessionblock.go`: one after the other, after 3. Task 6 (own file) can run beside 4 and 5 once 3 is done. Task 7 after 6. Task 8 last.

Cross-workstream: Tasks 3-8 need 0A (rd-shell) and 0B (rd-facts) merged. Task 6's d needs 1F's `RunCommandOver`; if 1F hasn't merged, d shows 1F's stub message and the test for d is skipped with a note naming 1F. Task 7's key is registered by 0A (p72).

---

### Task 1: Line builders

**Files:**
- Create: `internal/app/sessionlines.go`
- Test: `internal/app/sessionlines_test.go`

**Interfaces:**
- Consumes: `protocol.TabInfo` (with 0B's `Branch`, `Tool`, `Created`, `Record`), `protocol.Decoration`.
- Produces:
  - `type sessionFacts struct { Tab protocol.TabInfo; Badge string; Now time.Time }` (Badge = decisions plugin tab.badge text, "" if none)
  - `type sessionKind int` with `kindClaudeRecord, kindClaudeBare, kindShell, kindHarness`; `func kindOf(t protocol.TabInfo, harness bool) sessionKind`
  - `func stateLine(f sessionFacts) (text string, colour color.Color)`
  - `func planBar(done, total int) string` (one cell per item up to 10, scaled to 10 above)
  - `func decisionText(badge string) string` ("◆ 1" -> "◆ 1 decision", "◆ 3" -> "◆ 3 decisions", "↗" -> "↗ held", "" -> "")
  - `type sessionLink struct { Label, URL, Path, State string }`; `func sessionLinks(t protocol.TabInfo) []sessionLink` (branch first with Path = t.Repo, then Record.Links)
  - `func linkLabel(l sessionLink) string` (label, else kind, else host; plus state)
  - `func blockLines(f sessionFacts, w int) []styledLine` where `type styledLine struct{ Text string; Style lipgloss.Style }`; implements the spec's table and the d243 variants; hint not included
  - `func wrap2(s string, w int) []string` (two lines max, `…` on the second)

- [ ] **Step 1: Write failing tests**

`TestStateLine`: working since 2m with Tool "Edit pane/text.go" -> `◌ working 2m · Edit pane/text.go`; working, no tool -> `◌ working 2m`; needs_you 5m -> `● needs you 5m`; done at 10:58 -> `✓ finished 10:58`; Look set -> starts with `✦ `.
`TestPlanBar`: (3,5) -> `▰▰▰▱▱`; (0,1) -> `▱`; (10,20) -> 10 cells with 5 filled.
`TestDecisionText`: the four cases above.
`TestBlockLinesS05`: the S05 5K1 facts (Key 5K1, Title "Text box", RoleLabel builder, Summary "Building the answer box in the decisions pane, with vim keys.", Now "wiring vim keys into the box", 3 of 5, Branch dr-textbox, 38%, badge "◆ 1") at w=33 -> texts equal S05's lines 1-8 verbatim.
`TestBlockLinesVariants`: no record -> line 3 starts `Asked: `, no `Now:`/`Plan` lines; shell -> `3 zsh · shell`, folder, `Branch ...`; no branch -> no Branch line; record with links -> Branch line ends `· 2 links`.
`TestLinesFitWidth`: 300-char Summary, CJK title, emoji tool at w=20 -> every `lipgloss.Width(line) <= 20`.

- [ ] **Step 2:** `go test ./internal/app -run 'TestStateLine|TestPlanBar|TestDecisionText|TestBlockLines|TestLinesFitWidth'` -> FAIL (undefined).
- [ ] **Step 3:** Implement in `sessionlines.go`. Times use the same formatter Home uses today (find `home.go`'s "Working for" text and reuse its duration helper).
- [ ] **Step 4:** Same command -> PASS.
- [ ] **Step 5:** Commit `feat(app): Session block line builders`.

### Task 2: Plan steps and last prompt on the tabs message [only if 0B's final status didn't take p40]

**Files:**
- Modify: `internal/protocol/protocol.go` (SessionRecord, new PlanStep, TabInfo.PromptAt/LastPrompt)
- Modify: `internal/server/record.go` (0B's `readRecord`: fill Plan)
- Modify: where the server builds TabInfo from `claude.Session` (find with `grep -n "ContextUsed" internal/server/*.go`): set LastPrompt and PromptAt
- Test: `internal/server/record_test.go`, the TabInfo builder's test file

**Interfaces:**
- Produces: `SessionRecord.Plan []PlanStep`; `type PlanStep struct{ Text string \`json:"text"\`; Status string \`json:"status,omitempty"\` }`; `TabInfo.PromptAt int64 \`json:"promptAt,omitempty"\``; `TabInfo.LastPrompt string \`json:"lastPrompt,omitempty"\``.

- [ ] **Step 1:** `TestReadRecordPlanSteps`: a record file with 14 top-level items, one 120-char text, statuses done/active/todo -> Plan has 12 items, text cut to 80, statuses kept. `TestTabInfoLastPrompt`: a claude.Session with LastPrompt "fix the race" at T -> TabInfo.LastPrompt "fix the race", PromptAt T.Unix(). If claude.Session has no prompt time, add `PromptAt time.Time` set beside LastPrompt in `state.go`'s UserPromptSubmit case and list that line in the status.
- [ ] **Step 2:** `go test ./internal/server -run 'TestReadRecordPlanSteps|TestTabInfoLastPrompt'` -> FAIL.
- [ ] **Step 3:** Implement, touching only these lines.
- [ ] **Step 4:** Same -> PASS; `go test ./internal/protocol ./internal/claude` -> PASS.
- [ ] **Step 5:** Commit `feat(server): record plan steps and last prompt for the record float`; post a `note` to 0B and main naming the lines.

### Task 3: The block drawn (S05, shell, no record, harness, forum, Everything)

**Files:**
- Modify: `internal/app/sessionblock.go` (0A's stub)
- Test: `internal/app/sessionblock_test.go`; goldens `session-s05`, `session-shell`, `session-norecord`, `session-harness`

**Interfaces:**
- Consumes: Task 1; 0A's `Block`, `m.Selection()`, `m.TabBadges(id)`, `m.FocusedBlock()`; 1D's highlighted row kind (from `m.Selection().Tab` plus whether that tab is the project's Main; forum = the forum tab kind).
- Also consumes 0A's `m.OnSelect(func(prev, now Selection))` (p135): register once (in the block's constructor or 0A's shell setup) a listener that, when `now.Tab != prev.Tab`, clears `pick` and cancels a pending close question (`closing = ""`, focus left where it is).
- Produces: `func (s *sessionBlock) facts(m *Model) (sessionFacts, bool)` (false = nothing to describe); Title "SESSION"; `Rows` 11, or 0 with Everything picked (`Selection().Scope == ScopeEverything`); `Focusable` false when Rows is 0 or the forum row is highlighted; `Hints` per kind: record `o record · x close`, bare `o notes · x close`, shell `x close`, harness `⏎ open · o record`.

- [ ] **Step 1:** Tests: `TestSessionBlockS05` builds a 200x50 shell harness (0A's `shellHarness(t)`) with the 5K1 facts and `golden(t, h, "session-s05")`; same for shell tab, no-record session and the Harness row highlighted. `TestSelectionChangeResets` (pick a link, then SelectTab another session -> pick cleared; same with a close question up -> question gone, nothing sent). `TestSessionBlockEverythingHidden`: SelectEverything -> block draws nothing and `Focusable` false. `TestSessionBlockForumRow`: forum highlighted -> `Pick a session to see it here`, block not focusable; any other non-session row (1K's board) the same.
- [ ] **Step 2:** `go test ./internal/app -run TestSessionBlock` -> FAIL.
- [ ] **Step 3:** Implement `Title`, `Rows`, `View`, `Hints`, `Focusable`, `Focused` (clears pick). The hint row is the block's last inside row.
- [ ] **Step 4:** `go test ./internal/app -run TestSessionBlock -update`, read every golden against S05's text, then rerun without `-update` -> PASS.
- [ ] **Step 5:** Commit `feat(app): Session block shows the highlighted session`.

### Task 4: Links (S11)

**Files:**
- Create: `internal/app/open.go`, `open_test.go`
- Modify: `internal/app/sessionblock.go`
- Test: `sessionblock_test.go`; golden `session-s11-link`

**Interfaces:**
- Produces: `var openTarget = func(target string) error` (exec `open`/`xdg-open`; a var so tests swap it); `func openLink(l sessionLink) tea.Cmd` (http/https URL, `file://` or absolute path that exists; else returns a bottom bar message "Can't open <label>: not a web address or a path"); `sessionBlock.pick int` (-1 none); `Do` handles `keys.NextLink`, `keys.PrevLink`, `keys.ListOpen`, `keys.ListUp` (returns false), `keys.ListDown` (true, no-op); `Mouse` click on line 7 opens, click on the `◆` part calls `s.openDecisions(m)` (stub until Task 6 gives it a body).

- [ ] **Step 1:** Tests: `TestLinkWalk` (focus block, tab -> line 7 `› branch dr-textbox  1 of 3`, tab -> `› PR open  2 of 3`, shift+tab back, tab past the last -> none picked); `TestLinkOpen` (enter with PR picked -> openTarget got the URL; with none picked -> terminal focused on that session); `TestLinkWalkEdges` (no branch and one link; no links at all: tab does nothing); `TestPickClampedOnUpdate`; `TestOpenLinkRefuses` (`ftp://x` -> message, openTarget not called); `TestFocusFromListEnd` (j past column 2's last row focuses the block; k returns to the list); `TestArrowsWhenVimOff`. Golden `session-s11-link`: focused, PR picked.
- [ ] **Step 2:** `go test ./internal/app -run 'TestLink|TestPick|TestOpenLink|TestFocusFromListEnd|TestArrows'` -> FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Update the golden, read it against S11, rerun -> PASS.
- [ ] **Step 5:** Commit `feat(app): walk and open a session's links from the Session block`.

### Task 5: Close question (W3 panel 2)

**Files:**
- Modify: `internal/app/sessionblock.go`
- Test: `sessionblock_test.go`; golden `session-close`

**Interfaces:**
- Produces (contract p37, used by 1D): `func (s *sessionBlock) AskClose(m *Model, tab string) tea.Cmd`; fields `closing string` (tab id) and `closeBack BlockID`; `Do(keys.CloseTab)` calls `AskClose` for the shown tab; `Key` takes y / n / esc while `closing != ""`; `func nextRow(m *Model, tab string) string` from `barorder.Rows` (below, else above, else "").

- [ ] **Step 1:** Tests: `TestAskCloseWorking` (golden `session-close`; text lines `Close 5K1 Text box?`, `It's working (2m). Claude stops;`, `its record stays.`, `y close · n keep`; focus is BlockSession); `TestAskCloseDecision` (badge ◆ 1 -> `It has 1 open decision.` before `Claude stops;`); `TestAskCloseDoneNoQuestion` (done -> TypeClose sent at once); `TestAskCloseYes` (y -> one TypeClose, SelectTab(next row), focus back to BlockList when called from there); `TestAskCloseNo` (n and esc -> nothing sent, focus back); `TestAskCloseHidden` (Everything picked -> today's confirm shows); `TestAskCloseTabGone`; `TestCloseSendsOnce`; `TestNextRow` (rows 1A1, 5K1, 2F1: closing 5K1 -> 2F1; closing 2F1 -> 5K1; only one -> "").
- [ ] **Step 2:** `go test ./internal/app -run 'TestAskClose|TestCloseSendsOnce|TestNextRow'` -> FAIL.
- [ ] **Step 3:** Implement; hidden case calls today's `m.ask` as `closeTab` (keypress.go) does.
- [ ] **Step 4:** Update the golden, read it against W3 panel 2, rerun -> PASS.
- [ ] **Step 5:** Commit `feat(app): close a session from the Session block, asking in place`; post to 1D that AskClose is on rd-session.

### Task 6: Record float (W3 panel 1)

**Files:**
- Create: `internal/app/recordfloat.go`, `recordfloat_test.go`; golden `session-record-float`
- Modify: `internal/app/sessionblock.go` (o, the ◆ click)

**Interfaces:**
- Consumes: Task 1 (`sessionLinks`, `decisionText`, `stateLine`), Task 4 (`openLink`); 0A `Float`, `OpenFloat`, `CloseFloat`, `FloatMedium`; 1F `m.RunCommandOver("decisions", "decisions.overlay")`, and 1F's way to run a plugin command as a float for `notes.record`.
- Produces: `type recordFloat struct { tab string; pick, scroll int }` implementing `Float` (`Name()` "record", `Rect` FloatMedium, `Dims()` true); `func (m *Model) OpenRecord(tab string) tea.Cmd` (record float when the tab has a Record, else runs `notes.record`); `func (s *sessionBlock) openDecisions(m *Model) tea.Cmd`; `Do(keys.Record)` in the block calls `m.OpenRecord`.

- [ ] **Step 1:** Tests: `TestRecordFloat` (golden; lines `PURPOSE`, the summary, `NOW`, `PLAN · 3 of 5`, `✓ 1 Box renders in the pane`, `◌ 4 Vim keys (now)`, `  5 Tests and handover`, `DECISIONS`, `◆ 1 waiting · d to answer`, `LINKS`, `branch dr-textbox`, `STARTED 09:40 · last prompt 2m ago`; title `5K1 Text box · record`, right `o / esc close`); `TestRecordFloatNoSteps` (Plan empty -> heading only); `TestRecordFloatKeys` (tab/enter open a link; o, esc close; j/k scroll when taller than the float); `TestRecordFallbackDossier` (no Record -> notes.record command sent, no record float); `TestRecordDThenBack` (d -> RunCommandOver called with decisions/decisions.overlay; closing the overlay float -> record float is the open float again; skip naming 1F if RunCommandOver isn't merged); `TestRecordFloatTabGone`; `TestSessionBadgeClick` (click on `◆ 1 decision` in the block -> overlay opened).
- [ ] **Step 2:** `go test ./internal/app -run 'TestRecord|TestSessionBadgeClick'` -> FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Update the golden, read it against W3 panel 1, rerun -> PASS.
- [ ] **Step 5:** Commit `feat(app): Claude's record as a float`.

### Task 7: ctrl+shift+o (0A registers the action, p72)

**Files:**
- Modify: `internal/builtin/notes/inout-plugin.toml` (remove the `ctrl+shift+o` key line of `notes.record`, keep `prefix C`)
- Modify: where the window dispatches window actions (the switch that handles 0A's new actions; find with `grep -n "FocusList" internal/app/*.go`): `keys.RecordFloat` -> toggle `m.OpenRecord(open tab)` / `m.CloseFloat()`
- Test: `recordfloat_test.go`

- [ ] **Step 1:** 0A registers `keys.RecordFloat` ("record-float", ctrl+shift+o) on rd-shell, running the notes plugin's `notes.record` until taken (p72). Find where 0A dispatches it (`grep -n RecordFloat internal/app/*.go`) and replace that body with the toggle; if it's missing after the merge, ask 1H.
- [ ] **Step 2:** `TestCtrlShiftORecord`: from the terminal, ctrl+shift+o opens the record float for the open tab; again closes it; from a column 2 focus it does the same. `TestNotesManifestNoCtrlShiftO`: the parsed notes manifest has no ctrl+shift+o key and still has prefix C.
- [ ] **Step 3:** Run -> FAIL; implement; run -> PASS.
- [ ] **Step 4:** Commit `feat(app): ctrl+shift+o opens Claude's record float`; post the notes manifest change as a `decision` note to main and 1F.

### Task 8: Whole check, real run, evidence

- [ ] **Step 1:** `make test` and `make lint` in the worktree -> both pass (server tests take about 8 minutes).
- [ ] **Step 2:** Start and seed (0B, p150), in a shell with INOUT_SOCKET and INOUT_TAB_ID empty:
```
T=/private/tmp/inout-redesign/1E; R=/Users/aaronmachin/.local/share/inout/projects/inout-redesign-implementation/wt-run.sh
PATH="$(scripts/seed-demo fakebin $T)":$PATH INOUT_DECISIONS_DIR=$T/decisions $R 1E $PWD start 200 50
export INOUT_STATE_DIR=$T/state INOUT_CONFIG_DIR=$T/config INOUT_DECISIONS_DIR=$T/decisions
scripts/seed-demo; scripts/seed-demo dump   # check 5K1 has a record, plan 3 of 5, branch, a tool
```
Add a link to 5K1's seeded record file under `$T/decisions` if seed-demo has none (S11 needs one to pick). Use `scripts/seed-demo state 5K1 done` for the done close. Capture `S05-session` (text and shot) with 5K1 open; `S11-focused-link` (ctrl+shift+h, j past the end, tab tab); `W3-1-record` (o) and `W3-1-overlay` (d) and `W3-1-back` (esc); `W3-2-close` (x); then n, and y on a done session. Try ctrl+shift+o from the terminal, enter on a PR link (browser opens) and on the branch (Finder opens), and a click on the block and on `◆ 1 decision`.
- [ ] **Step 3:** Write `evidence/1E/README.md`: each capture beside its board, keys tried and their result, and the differences with why (overlay opens over the session, not on one decision; dossier fallback over the focused tab; record lists decisions as a count; NOW in the record).
- [ ] **Step 4:** `$R 1E $PWD stop`, then `pgrep -fl "inout-rd-session/bin/inout server"` and kill any leftover by pid (p149).
- [ ] **Step 5:** Fresh review subagent on `git diff redesign...rd-session` against this plan and the spec, for gaps not style; fix with superpowers:receiving-code-review; rerun `make test`.
- [ ] **Step 6:** Final `status` to main: what's done, `make test` result line, the evidence README path, branch and last commit, that 1D's AskClose and 3J are unblocked, anything left with why.
