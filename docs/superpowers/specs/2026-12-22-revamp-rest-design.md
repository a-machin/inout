# InOut UI revamp: what's left

Code root: `/Users/aaronmachin/inout/.superpowers/worktrees/revamp-finish` (branch head bca9576). Line numbers are from that head. Another agent is editing Decisions code (`dock.go`, `strip.go`, `listrows.go`, `hints.go`, `toast.go`, `everything.go` may shift), so match on function names.

Sources: `inout-term-preview.html` (+ `.superpowers/mockups/{features,floating,wire,changeview}.js`, `polish.css`), `inout-ux-review.md`, `docs/design-guidelines.md`.

## Rules for every task

- No existing feature or key is removed or re-bound. The review's "Key conflicts found" list holds: `o` project picker, `O` notes picker, `a`/`A` Ask, `t P L R D` keep their meanings, ctrl+space, ctrl+\, ctrl+|, ctrl+k belongs to the program, ctrl+shift+j unchanged.
- A new action goes in: the const block and `labels` (`internal/keys/keys.go:80`, `:168`), `All()` (`:244`), `afterPrefix` (`:315`), `do()` (`internal/app/keypress.go:254`), README key tables and the `keys` names list (README "Settings"). `TestEveryActionHasALabel`, `TestNoKeyIsBoundTwice`, `help_test.go` and `readme_keys_test.go` enforce it.
- Hints only in the bottom bar. Every action works by keyboard and by mouse. Nothing an agent does takes keys.
- Previews and Catch me up never change focus, resize a terminal, or mark anything read.
- TDD with the existing app harness (`start`, `h.press`, `h.server`, `h.plain`, `internal/app/model_test.go:154`). Goldens in `internal/app/testdata`. `go test ./...` passes after each task.

New prefix keys (all free in core and in builtin, tally and decisions manifests): `tab` previous session, `w` overview, `y` catch me up, `G` back to where I was, `i` session decisions. No new direct keys.

## Choices made

- Overview and Catch me up are full-screen pages, not float tabs. Each takes the whole window above the bottom bar, opens from its row, its key or the palette, and next and previous walk through them. This replaces the float tabs described under F3 and F4.
- Changes is a page in the panel sessions are in, not a float and not over the whole window (Ash, 22 Dec: "when I said whole page for the changes - I meant just the panel where sessions usually are, not a whole page over the tab bars"). The columns and the bottom bar stay, and next and previous go on from the session under it. It had a row in column 2 at first, taken out on 23 Dec because stepping past it opened it (Ash). This replaces the float tab described under F5, and is now rule 6 of the design guidelines.
- All three take every key but the window's own, stay underneath help, the palette, peek or the timeline and come back when that closes, and the session they hide doesn't count as looked at.
- Overview's cards don't move until the filter changes: a card that stops matching stays, later matches go at the end, and only a closed session's card goes (the highlight stays on its session).
- No top bar as in the mockup: it costs a terminal row, and its counts are already in Everything and the bottom bar. "N working" is Overview's Working filter.
- No second top nav line: the column rows, floats and palette already reach each place.
- Waiting stays `●`; the mockup's `◆` already means decisions in InOut.
- Empty-query palette order is Recent, Sessions, Projects, Actions: the mockup puts ~60 actions second, which buries everything else.
- "Visit" for previous session means a session that had terminal focus, so j/k through column 2 doesn't pollute it (review: selection is not a visit).
- Previous session is prefix then Tab only: terminals commonly eat ctrl+tab.
- Return-from-review is `^b G` and a bottom bar button, not Esc: Esc belongs to the program.
- Peek is Space on a session row or Everything row; Enter and click still go there, so nothing existing changes. The mockup's click-to-peek would have changed click.
- Peek is a snapshot refreshed every 2 s while open, plain text, not a live terminal: no resize, no new server code.
- Catch me up's boundary is the existing per-session visited time (`reads.Visited`), so no new read state.
- Panel layout: Full = today, Compact = the existing narrow strip for column 1, Focus = the existing zoom.
- Light theme is a setting; it can't repaint what programs draw, so it suits a light terminal only.
- Harness "Status / Needs me / Next task" buttons are not built: the harness is a live Claude and 1-3 are its keys; Catch me up covers the first two.
- Not built: demo-only controls (restart, row density, session details toggle), saved workspaces, mark reviewed, "See decision" links from timeline (timeline events carry no decision id), hover and right-click (mouse mode is cell motion, so hover never arrives).
- Changes covers Claude sessions in open tabs (closed tabs don't carry a Claude session id to the window). The page says so.

---

## F1. Palette ranking and previous session

```
╭ : ▏                                              ╮
│ ──────────────────────────────────────────────── │
│  RECENT                                          │
│  Release · Plugins                          ●    │  <- highlighted
│  Text box · Decisions                       ✓    │
│  SESSIONS                                        │
│  …                                               │
│  PROJECTS                                        │
│  …                                               │
│  ACTIONS                                         │
│  …                                               │
│ ──────────────────────────────────────────────── │
│  ● needs you 2m · Include the new plugin?        │  <- preview line
╰──────────────────────────────────────────────────╯
```

- Empty query: RECENT (5 last visited, not the current one, newest first), then SESSIONS (without those), PROJECTS, ACTIONS. Typed query: today's PROJECTS, SESSIONS, ACTIONS. So `^b :` `⏎` goes to the previous session.
- Sessions also match their state word (`waiting`, `working`, `done`), and a multi-word query matches when each word matches name, project or state.
- A preview line under the list for a highlighted session or project: `stateLine` + Now/NeedsYou.
- `^b tab` ("Previous session"): go to the last visited session other than this one, focus the terminal. Twice toggles. Closed tabs are skipped. Also a palette action.
- Existing keys unchanged (tab still jumps groups inside the palette).

Changes:
- New `internal/app/recent.go`: `m.recent []string` (cap 20), `noteVisit()` called from `Update`'s defer (`model.go:347-353`) when `m.shell.focus == BlockTerminal`, no float, and the selected tab is a session (not forum/board/notes); `previousSession() tea.Cmd` using `SelectTab` + `Focus(BlockTerminal)`.
- `appstate.go:13-33`: `Recent []string`; load in `New` (`model.go:303`), save in `noteVisit` with the load-merge-save pattern of `saveReads` (`noteread.go`).
- `palette.go`: new group `paletteRecent` (`:40-50`, `group()` `:83`, `paletteSection` cycles it); build it in `paletteResults` (`:204`); state words and word-AND in `paletteSessions` (`:372`); preview line in `paletteBox` (`:859`), `paletteRows` less 2.
- `keys.go`: `PrevSession = "previous-session"`, `on("tab", "previous session", PrevSession)` in GroupSession.

Tests: empty query lists recent first without current; enter goes there; browsing column 2 adds nothing; toggle; closed tab skipped; persisted across a new window; "waiting" finds waiting sessions; click on a recent row.

Out: frecency, search of forum/record lines (that's `/`, unchanged).

## F2. Peek

```
      ╭ Release · Plugins ─────────────── read only ╮
      │ ● needs you 2m                              │
      │ Include the new plugin?                     │
      │ ─────────────────────────────────────────── │
      │ ✓ Package built                             │
      │ ✓ Compatibility checks                      │
      │ Include the GitHub plugin?                  │
      ╰─────────────────────────────────────────────╯
 ⏎ open   j/k next   esc close
```

- Space on a session row (column 2) or a waiting row (Everything) opens it; `⏎` goes there (`goToWaitingTab`/`SelectTab`), `j/k` and arrows move to the next session in the same list, `esc`/`space` close. A click outside closes, a click inside does nothing.
- Space on a heading still folds.

Changes:
- New `internal/app/snapshot.go`: cache `map[tab]{lines, at}`. Fetch with `protocol.TypeHistory{Plain:true}` in two asks: first `{From:0, Count:0}` to get `Total` and `From`, then `{From: From+Total-N, Count:N}` (`server/client.go:1599`, `term.HistoryPage` `term/term.go:538`; confirm in a server test that a tab the window isn't showing answers, and that a zero-count ask returns Total). Ids prefixed `snap-`; handle first in `historyReply` (`scroll.go:256`). Strip trailing blank lines, sanitise with `cleanWhole`, keep leading spaces. A `tea.Tick` every 2 s re-asks only for snapshots currently on screen and stops when none are.
- New `internal/app/peek.go`: `peekFloat` implementing `Float` (`floatslot.go:23`), `Rect = FloatMedium`, dims.
- `listblock.go:430` (`ListFold`): session row opens peek. `everything.go:316` (`Do`): `ListFold` on `evWaiting` opens peek.
- `listblock.go:282` and `everything.go` `Hints`: add `{Key:"space", Label:"peek"}`.

Tests: space opens with fed history lines; no `TypeFocus`/`TypeShow` sent; reads unchanged; j moves; enter goes; heading space folds; tick stops after close.

Out: styled colour, scrolling inside peek.

## F3. Overview (global float tab)

```
╭ Global › Overview ──────────────────────────────────────────────────────────╮
│1 ✳ Main harness │ [All]  Waiting  Working  Done                     1 / 2   │
│2 🔔 Notifications│ ╭ Plugins · Release ────╮ ╭ Decisions · Text box ────╮   │
│3 ▦ Overview     │ │● needs you 2m          │ │● needs you 9m             │   │
│4 ◎ Catch up     │ │Include the new plugin? │ │Push the changes to main?  │   │
│                 │ │▰▰▰▱ 3 of 4            │ │                           │   │
│  SHELLS         │ │✓ Package built         │ │All six commits passed.    │   │
│ + New shell     │ │feat/release   ctx 38%  │ │feat/editor                │   │
│                 │ ╰────────────────────────╯ ╰───────────────────────────╯   │
╰─────────────────┴────────────────────────────────────────────────────────────╯
 ⏎ open   space peek   h j k l move   f filter   pgdn more   esc close
```

- `^b w` or "Session overview" in the palette. Same key again closes. Tab remembered like the others.
- Cards: every session of every project (no harness/forum/board/notes). Order on open: current, waiting (longest first), recent (F1), the rest; frozen until closed or filter changed so a card never moves under the pointer.
- Card: project · name (current marked `▎`), state line, ask or Now, plan bar, up to 4 last terminal lines (F2 cache, visible cards only), branch and context %.
- Two columns, three from 120 columns of page width, one under 60. Rows of cards to fit; pgup/pgdn page. `f`/`F` cycles the filter, or click it. Arrows too. Click selects a card, click on the selected card opens it, wheel pages. Narrow float column unchanged.

Changes:
- New `internal/app/overview.go`: `overviewPage` implementing `FloatPage` (+ `Shown`); state on `Model`. Reuses `stateLine`, `accountOf`, `planBar`, `contextPercent` (`sessionlines.go`), snapshot.go, `frameBox` for cards (highlight = focused border).
- `floatscope.go:85-92`: add `{Name:"overview", Mark:"▦", Title:"Overview", Key:keys.Overview, Page:overviewPage{}}` after Notifications.
- `keys.go`: `Overview = "overview"`, `on("w","overview",Overview)` GroupGlobal. `keypress.go`: `ToggleScope(GlobalFloat,"overview")`.
- Guideline 12: ctrl+shift+n/p keeps moving float tabs; cards use hjkl.

Tests: layout golden at 80 and 160 columns; filters; order frozen across a tabs update; enter goes to the right project; no focus/resize messages; snapshots asked only for visible cards.

Out: live streaming previews, drag, per-project filter (palette covers it).

## F4. Catch me up (global float tab)

```
 Start with Release. 2 waiting.

 WAITING FOR YOU · 2
  ● Release · Plugins        Include the new plugin?          2m
  ● Text box · Decisions     Push the changes to main?        9m
 FINISHED SINCE YOU LOOKED · 1
  ✓ Session history · InOut  Restored the last active tab    12m
 IN PROGRESS · 2
  ◌ Command palette · InOut  Running keyboard tests           7m
                                                 ⏎ open  space peek  t timeline
```

- `^b y`, palette "Catch me up". j/k/arrows, `⏎` or click goes there, `space` peeks, `t` opens its timeline, `c` opens that project's Changes, `esc` closes.
- Waiting: `waitingSessions()` (all). Finished: state done with `Since*1000 > reads.Visited[tab]`. In progress: working. Line text: NeedsYou/Look, else `accountOf().Now`, else Summary, else "No summary yet". A record older than the last prompt says "At 14:02:" (`nowLabel`).
- Headline: "Start with <longest waiting>. N waiting." else "Nothing blocking your agents."
- Opening it writes nothing to `reads`.

Changes: new `internal/app/catchup.go` (`catchupPage` FloatPage, `rowList` cursor as `notifications.go` does); `floatscope.go` entry `{Name:"catchup", Mark:"◎", Title:"Catch up", Key: keys.CatchUp}`; `keys.go` `CatchUp = "catch-up"`, `on("y","catch me up",CatchUp)` GroupGlobal; `keypress.go`. `t` needs `openActivity` to take a tab id (`activity.go:35`).

Tests: sectioning and order; a visited finished session is absent; `reads` identical before/after; empty state; click row.

Out: LLM-written recap, forum posts (Notifications has them), persistence.

## F5. Changes and Timeline

```
│1 ✳ Project harness│ / Filter by file, session or branch          14 edits   │
│2 ✎ Notes          │ Command palette · feat/palette                   15:04  │
│3 # Forum          │  ▾ internal/app/palette.go                  +2 −1       │
│4 ☐ Board          │     42 − tabs := m.sessions()                           │
│5 ± Changes        │     42 + tabs := m.recentSessions()                     │
│                   │     43 + tabs = omitCurrent(tabs, m.active)             │
│  SHELLS           │  ▸ internal/app/palette_test.go             +1 −1       │
│                   │ Mouse support · feat/drag                        14:50  │
│                   │  ▸ internal/app/shellmouse.go   new file    +31         │
│                   │ CHANGED IN THE CHECKOUT, NOT RECORDED                   │
│                   │  M go.sum                                               │
 ⏎ expand   s split   / filter   t timeline   o session   r refresh   esc close
```

- Informational only. Per project. Grouped by session (newest edit first) with its branch. `⏎`/click expands one patch in place; `j/k` move (and scroll a tall patch), `s` unified/split (split only when page ≥ 90 wide), `/` filter (file, session, branch), `t` timeline, `o` go to session, `r` refresh. Filter, expanded edit and split are kept per project while the window lives.
- Recorded tools: `Edit`, `MultiEdit` (one entry per edit), `Write` (shown as "written · previous content unknown", `+` lines only), including subagents' edits (`<project>/<session>/subagents/agent-*.jsonl`, marked "· subagent").
- Patch: common leading/trailing lines shown as context (max 3), not as −/+. Counts from the differing lines; a clipped excerpt shows `+n…`.
- Last section: `git status --porcelain` of each distinct repo among the project's tabs, minus recorded paths. No attribution. Omitted when git fails.
- Timeline (`^b Y`, unchanged float): in detail, `←/→` (h/l) step to the previous/next event and show "12 / 40"; `c` on an edit opens Changes with that edit expanded.
- At the top level (no project float) Changes opens the same page in a float of its own, as today.

Changes:
- `internal/activity/activity.go`: add `ReadEdits(ctx, root, session)`: same bounded reading, keeps only edits (so the 200-event cap counts edits), text cap 16 KiB (`excerpt` `:215` takes a limit), parses `input.edits[]` and `input.content` (`block` struct `:91-99`), globs subagent files and doesn't skip `IsSidechain` for them (`:126`). `Read` keeps behaviour and also marks `Write`/`MultiEdit` as Edited. Redaction stays.
- New `internal/app/changes.go`: `changesPage` (FloatPage) with the loading/cancel code moved from `activityFloat.load` (`activity.go:73`); `patch.go` for diff lines, shared with `activityFloat.lines` (`:276`). Git status in the load command via `exec.CommandContext` with a 2 s timeout, `-C repo --no-optional-locks status --porcelain`.
- `floatscope.go:79-84`: add `{Name:"changes", Mark:"±", Title:"Changes", Key:keys.Changes, Page:changesPage{}}` after Board.
- `keypress.go:399`: Changes → `ToggleScope(ProjectFloat,"changes")`, or the standalone float when `projectHere()==""`. `listblock.go` `open` (`:521`) `lrChanges` goes the same way.
- `palette.go` `paletteProjectActions`: add "Open <p>'s changes" (`SelectProject`, then open).
- `activity.go`: keys `left/right`, `c`; README lines 263-268.

Tests: activity parse of MultiEdit, Write, failed result, subagent file, clipped text; grouping, expand, filter by branch, split at 80 vs 160; switching project keeps each state and leaves the other untouched; top level still works; two sessions on one checkout stay separate; existing `^b V` toggle closes.

Out: Bash-made edits beyond the status list, closed tabs' sessions, review state, applying or reverting.

## F6. Session block and column 2

```
╭ SESSION ──────────────────────────╮
│ Command palette · builder         │
│ ◌ working 7m · Bash               │
│ Show recent sessions first.       │
│ Now: testing arrow keys           │
│ Plan ▰▰▰▱ 3 of 4                  │
│  ✓ Rank recent tabs               │
│  ✓ Group matches                  │
│  ◌ Verify focus                   │
│ Context 38%                       │
╰───────────────────────────────────╯

 InOut                         <- bold
 Harness: …
 ◌2 ●1
                               <- blank
 ✳ Project harness
 ✎ Notes …
                               <- blank
 SESSIONS 4             + new  <- "+ new" clickable
```

- Block lists plan steps (done, active, blocked with its note, todo) when they fit; they give way first, before notes. Window of steps centres on the active one, "+n more". Block grows within its existing max.
- Blank row between summary, places and SESSIONS in the project and top-level views, dropped when the rows don't fit (no scroll is added by spacing).
- Headings (SESSIONS, Everything's groups) are muted bold; the heading's key becomes `^t +new` and a click on that text opens a new shell (click elsewhere still folds).

Changes: `sessionlines.go:499-505` (plan rows from `t.Record.Plan`, reuse `planStep` from `recordfloat.go:396-420`), give-way order in `build` (`:~575`); `listrows.go:131-190` blank `lrText` rows (not selectable; `foldRows` and cursor unaffected) and drop them in `rows()` when over height; `listblock.go:553` `Mouse` heading right-hand hit test like `decisionAt`; `listdraw.go` heading bold.

Tests: update col2 goldens; steps fit/overflow; spacers gone at short heights; click `+new` vs heading.

Out: progress meters in list rows.

## F7. Review and return, mouse

- `goToNeedsYou` remembers where it started (first hop only). While that's set and A is elsewhere the bottom bar shows `^b G back to <name>`; `^b G`, clicking it, or palette "Back to where I was" goes there and clears it. It also clears if A goes back by any other way.
- Dragging a session: the project (or Top level) row under the pointer is highlighted, and the bar says "Move <session> to <project>". Release elsewhere does nothing (today's behaviour).
- Clicking the waiting count `● n waiting` in the bar goes to the next waiting one (today only the named-session prompt jumps).

Changes: `toast.go:312` `goToNeedsYou` (set `m.reviewFrom`), `model.go` defer clears it on arrival; `keys.go` `Return = "go-back"`, `on("G","back",Return)`; `hints.go` `barHints`; `strip.go` `barCounts` (mark the count span as jump); `shellmouse.go:173` `dragTo` records hover row, `projects.go:139` `View` and `col1strip.go` draw it with `theme.Highlight`, cleared on release.

Tests: hop A→B→C returns to A; hint appears/disappears; drag highlight follows and clears; count click.

Out: hover effects, right-click menus.

## F8. Floating spaces

```
╭ Global │ [InOut] › Notes ───────────────────────────────── × ╮
│1 ✳ Project harness  ^⇧s │                                   │
│2 ✎ Notes            ^⇧e │                                   │
│3 # Forum            ^b f│                                   │
│4 ☐ Board            ^b B│                                   │
│5 ± Changes          ^b V│                                   │
│                         │                                   │
│  SHELLS                 │                                   │
│6 ⌗ zsh                  │                                   │
│ + New shell             │                                   │
╰──────────────────────────────────────────────────────────────╯
```

- Top edge names both scopes, the open one bold in accent; click the other to swap (`OpenScope`). `×` at the top right closes. Keys unchanged (`ctrl+\`, `ctrl+|`, key of the showing tab, esc rules).
- At top level or an archived project only "Global" shows. A count on a scope that has something waiting (`Global ●1`).
- Tab column: one blank row under the title; marks in their state colour (already).
- Plugin tabs (Decisions) stay after the permanent ones.

Changes: `floatscopeview.go:88` `title`, `:106` `View` (pass the `×` as `right` to `frameBox`), `Mouse` `:~125` hit-tests row 0 (`e.WinY == rect.Y`); `floatslot.go` must pass border presses to the float (check `floatMouse`). Update float goldens and `floats_look_test.go`.

Tests: click swaps scope and lands on its last tab; × closes and restores focus; 80-column truncation keeps ×.

Out: new frame size, horizontal tab bar.

## F9. Polish: motion, theme, layout

- Working mark animates in column 2, column 1 and Overview: frames `◜ ◝ ◞ ◟` at 200 ms. Only while motion is on and a working mark is on screen; otherwise `◌` and no tick. Same 1-cell width.
- Palette actions "Toggle motion" (writes `motion` on/off), "Toggle light and dark" (writes `theme`), "Change layout" (cycles `layout` full/compact; "Zoom" is Focus). All three also rows on the settings page.
- Light theme covers every token, plus `focusBorder` and `planColour`, which move into `theme.Theme` (`Focus`, `Plan`).
- Compact: column 1 drawn as the 10-wide strip at any width ≥ 120.

Changes: `motion.go:117-133` (`moving` for spinner, separate 200 ms tick so the 16 ms one isn't used), `listrows.go`/`col1rows.go` mark drawing through one `m.workingMark()`; `theme/theme.go` `Light()`; `block.go:22`, `sessionlines.go:611`, `dim.go:17` use `m.theme`; `settings/settings.go:40-130,134` `Theme`, `Layout` with validation and defaults; `settingspage.go`; `applysettings.go`; `model.go:310`; `layout/layout.go:89` `ShellFor(cols, rows, zoom, compact)`. Plugins get new colours only at their next start (note it on the settings row).

Tests: no tick with motion off or nothing working; frame advances; `Light()` has no nil token; unknown theme falls back; compact layout at 160 columns; settings written without disturbing other keys.

Out: fonts, icon sets, density, following the OS theme.

## F10. Session decisions key

`^b i` "Session decisions": `m.dockEnter()`; with no strip, a notice "No decisions for this session". `keys.go` `on("i","decisions",SessionDecisions)` GroupSession, `keypress.go`. Do after the Decisions agent has landed. Out: anything inside the strip.

---

## Task order

One at a time, commit each. Nearly all touch `keys.go`, `keypress.go`, `README.md`.

| # | Task | Main files | Shares with |
|---|---|---|---|
| 1 | F1 palette + previous session | recent.go, palette.go, appstate.go, model.go | 5 (palette.go) |
| 2 | F2 snapshot + peek | snapshot.go, peek.go, scroll.go, listblock.go, everything.go | 3, 4, 6 |
| 3 | F3 Overview | overview.go, floatscope.go | 4, 5 (floatscope.go) |
| 4 | F4 Catch me up | catchup.go, floatscope.go, activity.go | 3, 5 |
| 5 | F5 Changes + Timeline | activity/, changes.go, patch.go, activity.go, floatscope.go, palette.go, listblock.go | 1, 3, 4 |
| 6 | F6 session block + column 2 | sessionlines.go, listrows.go, listdraw.go, listblock.go | 2, 9 |
| 7 | F7 return + mouse | toast.go, hints.go, strip.go, shellmouse.go, projects.go | Decisions agent |
| 8 | F8 floating spaces | floatscopeview.go, floatslot.go | 3-5 goldens |
| 9 | F9 motion, theme, layout | theme/, settings/, layout/, motion.go, listrows.go | 6 |
| 10 | F10 decisions key | keys.go, keypress.go | wait for Decisions agent |

After 10: run the review's "Validation before shipping" items 1, 3 and 5 in a real Warp run (agents, shell, mouse-tracking editor, both floats; keyboard only, mouse only, vim off, motion off, hints off, 80/100/130/160 columns), then update README.
