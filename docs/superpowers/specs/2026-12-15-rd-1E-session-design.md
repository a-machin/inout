# 1E Session block and Claude's record

This is the design for the Session block (the block under column 2 that spells out the highlighted session) and the record float (Claude's own account of a session, opened with o or ctrl+shift+o). It is written against 0A's block contract (forum p12) and 0B's facts contract (p7), and builds only once both are merged into `redesign`.

The one line: you can tell what the highlighted session is for, what it's doing and how far through its plan it is without opening it, and from the block you can open its record, walk its links and close it.

Boards: S05 (the block), S11 (the block focused), W3 panels 1 and 2 (record float, close question). Calls made running without A are in the decisions pane, group "InOut redesign build": d238, d240, d243, d244 (close question placement), d245, d248, d262 (next row after closing).

## Goals

- S05's block, line for line, from real facts.
- S11's focus: tab/shift+tab walk links, enter opens the picked link or the session, o the record, k back to the list, esc the terminal, h column 1, l the terminal.
- W3 panel 1: the record float, with d opening the decisions overlay and closing it bringing the record back.
- W3 panel 2: x asks in place of the block's lines, done sessions close straight away, an open decision is named, the next session in the list opens after closing the open one.
- ctrl+shift+o opens the same float for the open session from anywhere.

Not goals: narrow windows (2I hides the block under about 140 columns; this design only needs `Rows`/`Focusable` to answer 0 and false when told), the decisions overlay itself (the plugin's), column 2's list (1D).

Anti-goal: a line that says something that isn't true. If a fact is missing, the line is left out, not filled with a guess.

## Approaches

Two real choices shaped this.

**Who draws the record float.**
1. The window draws it as a 0A `Float` from the facts already on the `tabs` message (chosen, d240). It can use 0A's float slot and return hook, the block and float never disagree, and goldens cover it. Cost: one line removed from the notes manifest.
2. The notes plugin draws it as a space. It would need the plan and links passed in, can't see the branch or decisions badge, and plugin popovers aren't Floats, so d-then-back to the record wouldn't work. Set aside.

**Which record it shows** (d238).
1. The decisions_session record, and when a session has none, today's notes dossier (chosen). Matches W3, keeps the dossier where it's the only thing there. prefix C still always opens the dossier.
2. o on the session record, ctrl+shift+o left on the dossier. W3 says ctrl+shift+o opens the same float as o, so no.
3. Session record only. A new session would show an empty float. No.

## The Session block (S05)

File `internal/app/sessionblock.go`, filling 0A's `sessionBlock` stub. Height stays 0A's 11 rows (9 inside). It describes `m.Selection().Tab`, the row column 2 highlights, which is the open session (decided.md, Records).

Lines for a Claude session with a record, top to bottom, each cut with `…` at the block width:

| # | Text | From | Colour |
|---|---|---|---|
| 1 | `5K1 Text box` + ` · builder` | TabInfo Key, Title, RoleLabel | bold fg, muted |
| 2 | `◌ working 2m · Edit pane/text.go` | State, Since, Tool | state colour |
| 3-4 | purpose, word-wrapped to two lines, `…` on the second if longer | Record.Summary | fg |
| 5 | `Now: wiring vim keys into the box` | Record.Now | `Now:` muted |
| 6 | `Plan ▰▰▰▱▱ 3 of 5` | Record.PlanDone/PlanTotal | `Plan` muted, bar cyan |
| 7 | `Branch dr-textbox` (`· 2 links` muted when the record has links) | Branch, Record.Links | `Branch` muted |
| 8 | `Context 38% · ◆ 1 decision` | ContextUsed/ContextWindow; decisions plugin `tab.badge` via `m.TabBadges` | `◆ 1 decision` purple |
| 9 | `o record · x close` | | muted |

State line by state: working `◌ working 2m` (amber), plus ` · <Tool>` when a tool is running; needs you `● needs you 5m` (purple); done `✓ finished 10:58` (green, W3 panel 4); flagged adds `✦` in purple before the state. Times as Home writes them today (`2m`, `1h 5m`).

Plan bar: one cell per top-level item up to 10, scaled to 10 cells above that. `Plan 0 of 0` is never shown: no plan, no line.

Decision text: the plugin's badge is `◆ 1`; the block writes `◆ 1 decision` / `◆ 3 decisions`. A `↗` badge (held answers only) shows as `↗ held` muted. No badge, no part.

Leaving lines out moves the lines below up; the hint stays on the last row.

**Other rows** (d243):

- Claude session, no record: lines 1, 2, then `Asked: <last prompt>` (two lines, from TabInfo.LastPrompt), Branch, Context. Hint `o notes · x close` (o opens the dossier).
- Shell or other program: `3 zsh · shell` (Key or number, Title), the folder (Repo, `~` for home), Branch. Hint `x close`.
- ✳ Harness row: the harness tab's facts as for a session, hint `⏎ open · o record`. No x (a harness isn't closed from here).
- # Forum row, and 1K's ☐ Board row (p90): muted `Pick a session to see it here`. Not focusable.
- Everything picked: no Session block (`Rows` 0, `Focusable` false), as decided.md says.

## Focus and keys (S11)

Reached by j past column 2's last row (0A's shell does this when the list's `Do(ListDown)` returns false) or a click. Focused: blue border and title (0A draws it).

| Key | Does |
|---|---|
| tab / shift+tab (`NextLink`/`PrevLink`, 0A's list actions in p12) | walk the links: branch first, then the record's links in order; wraps to "none picked" |
| enter (`ListOpen`) | open the picked link; with none picked, open the session (terminal focus) |
| o (`Record`) | the record float (or the dossier, d238) |
| x (`CloseTab`) | the close question |
| k / up (`ListUp`) | returns false, shell moves focus to the list |
| j / down | stays (nothing below) |
| h / l | 0A's shell: column 1 / terminal |
| esc / q | 0A's shell: terminal |

The picked link (d248) shows on line 7 in blue: `› PR open  2 of 3` (label, else kind, else host; plus state when the record has one). Unfocusing clears the pick.

Opening a link: http/https URLs go to the browser through a small helper in `internal/app/open.go` (`open` on macOS, `xdg-open` elsewhere, run in a `tea.Cmd`). The branch link opens the tab's folder (TabInfo.Repo) the same way. A `file://` URL or an absolute path (0B's `Kind "file"`) opens the same way if it exists on disk, so a file opens in its default app and a folder in Finder (my call). Anything else is refused with a bottom bar message.

Hints in the bottom bar while focused: `tab links · ⏎ open · o record · x close · k back to list · esc terminal` (S11's, plus x).

Mouse: a click focuses the block (0A). A click on line 7 opens that line's link (the picked one, else the branch). A click on `◆ 1 decision` opens the decisions overlay over that session (S08). A click on a hint runs it. The wheel does nothing (the block never scrolls).

Vim off: arrows already map to the same actions through 0A's keymap.

## Closing (W3 panel 2, contract with 1D in p37)

```go
func (s *sessionBlock) AskClose(m *Model, tab string) tea.Cmd
```

- Tab done, or its program isn't running: close now, no question.
- Session block showing that tab: the block's lines become the question and focus moves to the block, remembering where it came from.
- Session block not showing (Everything picked, narrow window): today's `m.ask` confirm.

The question:

```
Close 5K1 Text box?
It's working (2m). Claude stops;
its record stays.
y close · n keep
```

Second line by case: working `It's working (2m).`; needs you `It's waiting for you (5m).`; with an open decision (a `◆` badge) `It has 1 open decision.` added before `Claude stops;`; a shell `Its program stops.` with no record line. y closes, n or esc keeps; focus goes back where it was. The bottom bar shows `y close · n keep` while it's up.

Closing sends `TypeClose`. If it was the open session, the block first works out the next row from `barorder.Rows` (the row below, else the one above) and calls `m.SelectTab` on it after sending (d262).

x on the block and x on a column 2 row (1D) both call `AskClose`.

## The record float (W3 panel 1)

File `internal/app/recordfloat.go`, a 0A `Float`, `FloatMedium`, dims behind. Opened by o (block or column 2's `Record` action, which 1D routes to `m.OpenRecord(tab)`) and by ctrl+shift+o for the open session.

```go
func (m *Model) OpenRecord(tab string) tea.Cmd // session record float, else the notes dossier space
```

The dossier fallback runs the notes plugin's `notes.record` command through 1F's space float, as ctrl+shift+o does today. That command opens over the focused tab, so for a row that isn't the open session (the Harness row) the dossier is the open session's. Accepted and listed in the evidence, like the decisions overlay below; changing it needs a notes plugin argument, which isn't worth it for a fallback.

Layout (title bar is 0A's float border):

```
5K1 Text box · record                         o / esc close
PURPOSE
Answer box in the decisions pane, with vim keys.
NOW
wiring vim keys into the box
PLAN · 3 of 5
✓ 1 Box renders in the pane
✓ 2 Enter sends, esc cancels
✓ 3 Grows to 5 lines
◌ 4 Vim keys (now)
  5 Tests and handover
DECISIONS
◆ 1 waiting · d to answer
LINKS
branch dr-textbox                                       ⏎
PR  open                                                ⏎
STARTED 09:40 · last prompt 2m ago
```

- PURPOSE: Record.Summary as 0B gives it (cut to 200 characters by 0B), wrapped to the float width. NOW: Record.Now (W3 doesn't draw it; the block shows it, so the record does too).
- PLAN: Record.Plan steps (0B or me, below): `✓` done (green), `◌` active (amber) with ` (now)`, blank and dimmed todo. Without steps, just the heading with its count.
- DECISIONS: from the badge (d245): `◆ 1 waiting · d to answer`, or `None waiting`. The window doesn't list each decision; the plugin's overlay does.
- LINKS: branch, then the record's links, each with `⏎`; the picked one highlighted.
- STARTED: Created as `09:40` (with the date when not today) and `last prompt 2m ago` from PromptAt.
- Long records scroll with j/k, wheel, ctrl+d/ctrl+u.

Keys: tab/shift+tab walk links, enter opens the picked one, d opens the decisions overlay over this session, o / esc / ctrl+shift+o close. Hints: `tab links · ⏎ open · d decision · esc close`. A click on a link row opens it; on the decisions row opens the overlay.

**d, then back.** decided.md's one exception: closing the overlay returns to the record. 1F wraps every plugin popover as a Float and gives `RunCommandOver(plugin, command)` (p47), which runs the command and opens its space with 0A's `OpenFloatOver`. d calls `m.RunCommandOver("decisions", "decisions.overlay")`; closing the overlay brings the record back through 0A's float stack. The overlay opens over the open session (the plugin takes its owner from the focused tab), not on one decision: the plugin has no argument for that, decided.md allows it, and the evidence says so. A record opened from the Harness row while another session is open gets its overlay over the open session; the evidence lists that too.

**ctrl+shift+o.** The notes manifest's `ctrl+shift+o` binding goes (prefix C stays, d240). A window action `record-float` on ctrl+shift+o opens or closes the float for the open session; 0A registers it (p72); until 1E takes it, it runs notes.record.

## Data

From 0B (p7): `TabInfo.Branch`, `Tool`, `Created`, `Record *SessionRecord{Title, Summary, Now, PlanDone, PlanTotal, Links, UpdatedAt}`.

Asked of 0B (p40, a contract per main's p42), and added by me on `rd-session` after rd-facts merges if 0B doesn't take it, touching only those lines:

```diff
 type SessionRecord struct {
+	Plan []PlanStep `json:"plan,omitempty"` // top-level items, in order, at most 12, text <=80
 }
+type PlanStep struct { Text string `json:"text"`; Status string `json:"status,omitempty"` }
 type TabInfo struct {
+	PromptAt   int64  `json:"promptAt,omitempty"`
+	LastPrompt string `json:"lastPrompt,omitempty"`
 }
```

If 0B doesn't take it, I add it after rd-facts merges (main, p42): the struct lines in `protocol.go`, the plan-step fill in 0B's `internal/server/record.go`, and the two TabInfo fields where the server builds TabInfo from `claude.Session` (LastPrompt and its time already exist there). Nothing else of 0B's changes.

Keys: `Record` (o), `NextLink` (tab), `PrevLink` (shift+tab) are list actions 0A's contract (p12) adds; the block handles them in `Do`, so remapping and help know them. If they aren't in keys.go when rd-shell merges, I ask 1H (who owns keys.go from then) rather than catching raw keys.

Decision badge: `m.TabBadges(id)` (0A), filtered to plugin `decisions`, slot `tab.badge`.

## Tests

- Unit tests per line builder (state line per state, plan bar sizes, decision text, link labels, cuts and wraps).
- Model tests through the shell: j past the list's end focuses the block; tab/shift+tab/enter/o/x/y/n/k/esc; x on a done session closes without asking; close of the open session selects the next row; AskClose with the block hidden uses the confirm; d from the record opens the overlay and closing it reopens the record.
- Goldens at 200x50 (decided.md, Records): `session-s05` (block, record, working, decision), `session-s11-link` (focused, PR picked), `session-shell`, `session-norecord`, `session-close` (the question), `session-record-float`.
- Real run with seed-demo: captures S05, S11, W3-1, W3-2 in `evidence/1E/`.

## What's left to the builder

Exact column cuts, the date format past today, the wording of the refusal message for a link that isn't a URL, and what the block does while 1F's `RunCommandOver` isn't merged yet (o, d and the badge click then show 1F's stub message).

## Open questions

- p40 (0B): plan steps and last prompt. Main says it stands as a contract either way (p42).
- p41: answered. 0A registers ctrl+shift+o (p72); 1F answered the popover part (p47).
