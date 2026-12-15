# 1G Attention: the toast and the notifications list

This is the design for workstream 1G of the InOut redesign. The one line: when something needs you, you're told without losing your place, and everything InOut has told you is one key away.

Boards: S07 (the toast, purple rows) and W2 (the list). Settled already: decided.md "Notifications (1G)" and the S07 line under "From the canvas". Calls I made are d233, d235, d236, d241 and d242 in the decisions pane, posted as forum p29.

## What A gets

- 5J1 asks for permission while you type in 5K1. A two-line toast shows in the terminal's top-right: `● 5J1 Esc back to Claude · needs you` / `Allow Bash(make test)?   ^⇧g go`. Your keys still go to 5K1, focus stays on the terminal and column 2's highlight stays on 5K1. Only 5J1's row turns purple (1C and 1D draw that).
- After 4 seconds the toast dims out over about half a second and goes. With Motion off it just goes.
- ctrl+shift+g while it shows takes you to 5J1 (column 1, column 2 and the terminal switch, focus on the terminal). A click on the toast does the same.
- ctrl+b N (or Enter or a click on the 🔔 row, which 1C draws and which calls the same action) shows the list in the terminal's top-right. It doesn't dim and never takes keys: you keep typing. NEEDS YOU is pinned on top, then SINCE YOU LOOKED. Unread rows bold, read rows dim, all of today's rows stay until local midnight.
- A click on a row goes there and hides the list. ctrl+shift+g goes to the top unread NEEDS YOU row, else the session waiting longest. ctrl+b N again hides it, and it hides itself whenever the open session changes.
- The macOS notification still fires away from InOut, as today.

## Goals, non-goals

Goals: S07's toast and W2's list on 0A's overlay slot; neither ever moves focus or column 2's selection; read state that matches "since you looked"; goldens and a real run.

Non-goals: drawing the 🔔 row or the purple rows (1C, 1D); new keys (both actions already exist: `keys.GoToNeedsYou` ctrl+shift+g and prefix g, `keys.Notifications` prefix N); server changes; clicking the macOS notification to land on the session (d241: osascript can't carry a click action; listed in evidence as not built).

Anti-goals: anything that takes keys from the terminal, dims, or moves the highlight; a count that stays high for things A has already looked at.

## Approaches

1. **Two 0A overlays, list rows built by a pure function (chosen).** The toast and the list each implement 0A's `Overlay` (Name, Rect, View, Mouse). Which rows the list shows, their order and their read state come from one function over history, tabs, projects, read state and the clock, so it can be tested without drawing.
2. Keep today's `modeNotifications` page and only restyle it. Rejected: a mode takes keys, which S07, W2 and decided.md rule out.
3. A float for the list. Rejected: floats take every key and opening one closes the open float; decided.md says the list is an overlay.

## The toast

- **When:** the kinds that toast today (needs you, flagged, finished, plugin toasts) from the same triggers (`toastChanges` on `tabs`, `TypeToast`, `TypeNote`). One at a time; a newer one replaces it. Forum posts and started sessions never toast. Not for the session you're on (as today). The focused-tab look line (`TypeNote`) keeps its 6 seconds.
- **Where:** 0A's terminal rect, top-right inside the border: one column in from the right border, first row under the title border. Width `min(48, term.W-4)`, at least 14; height 4 (border plus two lines).
- **Look (S07):** raised background, thin border, a one-column bar on the left in the kind's colour (purple for ● ✦ ◆, the finished green for ✓, accent for plugins). Line 1: glyph, session key, title, then `· needs you` / `· flagged` / `· finished` / plugin name; glyph and kind word in the kind's colour. Line 2: the message, dim, cut with `…`, and `^⇧g go` right-aligned.
- **Fade (d242):** at 4s a 150ms tick steps a phase 1, 2, 3: phase 1 the message and title go muted, phase 2 everything goes to the dim grey, phase 3 it's gone. With `settings.Motion` resolving to off, it goes at 4s.
- **Mouse:** a press on it goes to its session (below) and clears it. Wheel over it does nothing.
- **While the list shows**, the toast isn't drawn (they'd share a corner, and the list carries it).

## The list

**Overlay** named `notifications`, terminal top-right like the toast, width `min(56, term.W-4)`, height its content capped at `term.H-2`. Border title `NOTIFICATIONS · 24 new` (bold) with `click to go` on the right; footer `^⇧g go to top · ^b N hide`. Empty: `Nothing today`.

**Rows (W2 panel 2)**, each `<glyph> <session> <what> · <project>` with a time on the right:

- `NEEDS YOU`: one row per waiting session in `waitingOrder` (oldest first): needs-you state or flagged. Text is the tab's `NeedsYou` text (`● 5J1 wants to run make test`), or for a flag `✦ R1 flagged you: <look>`. Time relative (`2m`, `1h`). Bold if its newest history entry is unread, leaving out forum posts, which carry the poster's session but aren't it asking again. When the row is too narrow the question is cut so the project keeps at least 10 columns (all of it if shorter), as a key like `R1` repeats across projects.
- `SINCE YOU LOOKED`: every history entry since local midnight, newest first, clock time (`10:58`), less the needs-you and flag entries of sessions pinned above.
- Unread forum entries of one project fold into one row (`# 3 forum posts · Decisions revamp`) at the newest one's time; read ones fold the same way into a dim row.
- Symbols (d236): ● needs_you, ✦ look, ✓ done, ◌ started, # forum, ◆ plugin entries from the decisions plugin; stopped, offer, InOut's own and other plugins get a neutral `·`. Purple only on ● ✦ ◆.
- Wheel over the list scrolls it when it's taller than fits. It shows from the top each time.

**Read state (d235).** An entry is read when any of these hold:
- it's at or before `notesSeen`. This no longer moves when the list hides (today it does, and that would mark everything read): it's set once, on first launch to the start time as today, and an existing saved value is kept. Since rows stop at midnight, it only matters on the first day;
- it has a session and you've been to that session since it arrived (the window keeps `notesVisited map[tab]int64`, set whenever the open session changes, and the open session always counts as visited now);
- it's a forum entry and it isn't among the newest `ProjectInfo.ForumNew` forum entries of its project (0B keeps forum-seen per user);
- it has no session, or its session (after mapping a float to its parent) has closed, and the list has been shown with it in it (`notesShown`); a closed session's entry stays bold for the showing it first appears in.

`notesVisited` and `notesShown` are saved in app.json beside `notesSeen`; a visit older than yesterday's midnight is dropped on save once its session has closed, so a question you've looked at stays read for as long as it's waiting. An entry that arrives for the open session (or its float), pushed or in a history reply, records and saves a visit there and then, so it's read in other windows and after a restart too. app.json is shared between windows, so saving re-reads the file and keeps the later time for each session (and the later `notesShown`), and a window re-reads it when it shows the list. A session open in another window counts as visited through that window's save.

Sessions and floats: as the toast does today, an entry whose tab is a float (`FloatOf`) is treated as its parent session, for reading, pinning and going. An entry from a harness tab goes by opening that harness's float (1F's open call) rather than `SelectTab`. The count (`m.notesUnread()`, used by the title and 1C's 🔔 row) is the number of unread rows the list would show.

**Going.** A row goes to its session: `m.SelectTab(id)` then `m.Focus(BlockTerminal)`, the list hides. That's 0A's call that switches column 1, column 2 and the terminal; going marks it visited so its rows go dim and the count drops. A forum row goes to its project's forum, without opening or marking read any of the project's sessions on the way (1D's forum row action; until 1D merges, today's forum opener). A row whose session has closed says `That session has closed` in the bottom bar and stays; a row with no session does nothing.

**ctrl+shift+g** (`goToNeedsYou`): toast showing (including fading) → its session; else list showing → the top unread NEEDS YOU row, else the session waiting longest; else the session waiting longest, as today.

**Hiding.** ctrl+b N toggles. The list hides when `Selection().Tab` changes, by any route. It doesn't close floats and floats don't close it.

## What goes away

`modeNotifications`, `notifyList`, `notifyKey`, `notifyClick`, `notesBox` and the old top-centre `toastBox` placement. Their tests are replaced by the ones below. `notesUnseenCount` (top bar, off screen since 0A) is replaced by `notesUnread`.

## Files

| File | What |
|---|---|
| `internal/app/toast.go` | toast state, triggers (kept), fade ticks, `toastOverlay` |
| `internal/app/notifications.go` | history merging (kept), `notesOverlay`, show/hide/toggle, going |
| `internal/app/notelist.go` (new) | `noteRows(...)`: pure row building, folding, symbols |
| `internal/app/noteread.go` (new) | read state, visited tracking, save/load |
| `internal/app/appstate.go` | two new saved fields (only these lines) |
| `model.go`, `keypress.go`, `mouse.go`, `view.go`, `topbar.go` | only the lines that route today's toast tick, the fade tick, the selection-change hook (hide the list, record a visit) and remove `modeNotifications`'s branches. Asked of main in the forum, since these are outside 1G's files |
| goldens | `toast-200x50`, `toast-120x30` (terminal alone), `notifications-200x50` (unread and read rows, both headings) |

## Contracts used

- 0A (p12): `Overlay`, `ShowOverlay`, `HideOverlay`, `Selection`, `SelectTab`, `Focus`, `FocusedBlock`, the terminal rect passed to `Rect`. Not in code on rd-shell yet; built after main says rd-shell is merged into redesign.
- 0B (p7): `NotifyForum`, `NotifyStarted`, `ProjectInfo.ForumNew`, seed-demo's switch to needs-you. `Notification.Project` (p31) is a contract (main, p42): 0B adds it if it fits, otherwise I add exactly those lines (the field, and the server filling it in `record`) after rd-facts merges, and list it in my status. Rows are grouped by `Project`, falling back to the poster tab's `ProjectID` only for entries written before the field existed.
- rd-facts must be merged into redesign before the forum, started and ForumNew parts are built. The rest builds on rd-shell alone.
- Offered to 1C (p29): the 🔔 row calls `keys.Notifications` and shows `m.notesUnread()`.

## Tests

- A toast and the list never change `FocusedBlock()` or `Selection()`, and keys typed while either shows reach the terminal.
- Toast shows top-right for 4s, fades in three steps, Motion off goes at once; newer replaces; not for the open session; forum/started don't toast.
- Clicking the toast goes there; ctrl+shift+g prefers the toast, then the list's top unread NEEDS YOU row, then the oldest waiting.
- Rows: pinning, order, symbols, forum folding, midnight cut-off, read by visit, by floor, by ForumNew, tabless by shown.
- Going marks read and drops the count; the list hides on going, on ctrl+b N and when the open session changes some other way; it doesn't close a float.
- Goldens above.

## Left to the builder

Exact colours from today's theme for the kind bars; how relative times round; cut lengths.
