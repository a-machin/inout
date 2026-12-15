# 1D Column 2 and the forum: design

This is the design for column 2 of the InOut redesign (the 37-column list between column 1 and the terminal) and the forum view. Brief: `briefs/1D-col2.md` in the project folder. It builds on 0A's block contract (forum post p12) and 0B's facts contract (p7), and nothing here is built until both are merged into `redesign`.

The one line: column 2 tells you where the project you're in is up to, or with Everything picked what's waiting, working and finished everywhere, and its forum is a row you open like a session.

Running without A, so every call below is Claude's call, recorded in the decisions pane (group "InOut redesign build") and posted to the forum.

## Goals and non-goals

Goals: S01, S02, S04, S05, S11 and S13's column 2 and the forum view match their boards in a real run; W1 panel 2 (empty project) and W3 panel 3 (rename, move picker) work; the keys and mouse in the brief work.

Files outside the brief, each agreed: `internal/app/appstate.go` (one field, `everythingSeen`, beside `notesSeen`; it's the window's own saved state and column 2 needs it) and the `space-open` lines in `internal/server` and `internal/protocol` (p36). They're listed in the final status.

Not here: column 1 (1C), the Session block and the close question's drawing (1E), float sizes other than the move picker (1F), the narrow strip (2I), search (1H), toasts (1G), dropping a dragged row on column 1 (1C implements `DropTarget`; 1D only starts the drag).

Anti-goals: a second store of forum posts in the window; server changes made from this branch (they're asked for, not made).

## What column 2 draws

All in `internal/app/listblock.go` (0A's stub, now 1D's), with rows built by one function so 2I can draw the same rows narrower:

```go
type listRowKind int
const ( rowText listRowKind = iota; rowHarness; rowForum; rowBoard; rowHeading; rowSession; rowNote )
type listRow struct {
	Kind   listRowKind
	Tab    string // session / forum / harness tab id; "" for text and headings
	Group  string // heading id for folding: "sessions", "waiting", "working", "finished"
	Num    int    // 1-9 when numbered, else 0
	Depth  int    // nesting under a parent session
	Symbol string // ◌ ● ✦ ✓ ✳ # or ""
	Left   string // the text
	Right  string // time, context %, badges, key hint
	Dim, Purple, Bold, Selectable bool
}
func (b *listBlock) rows(m *Model) []listRow
```

### Project view (S02, S05)

Title `PROJECT` / `⏎ open` (0A). Rows:

```
Decisions revamp                     bold, repo colour
Harness: 9 of 12 workstreams done.   two lines at most, wrapped, … when cut
Now: esc back to Claude (5J1)...
◌3 ●1 ◆2                             counts, zero counts left out
✳ Harness                   ^⇧s ◌4m
# Forum · 5K1: text box     3 new
SESSIONS 10                 ^t new
1 1A1 Sending you can see  ◌7m 41%
...
  4H1 Integration                ✓   10th row and on: no number
```

- Counts come from `ProjectInfo` (`Working` ◌, `NeedsYou` ●, `Flagged` ✦, done ✓) and ◆ from the decisions plugin's badges on the project's tabs (sum of `TabBadges`' numbers). S02 shows ✓ when nothing else is going; so ✓ shows only when nothing is working or waiting.
- Session rows: `<n> <key> <title>` left; right is badge (`TabBadges`, as the plugin draws it), then the state symbol with time for working (`◌7m`), then context % when known. ● and ✦ purple; ✓ rows dim. Nested sessions (Depth) indent two cells per level under their parent (S11 note).
- Order and numbers: `barorder.Rows` as 0A changed it (needs-you and working first, then done, tree order within). 1-9 on the first nine, so they match ctrl+b 1-9 and plugins' `order`.
- Nesting (Claude's call, d269): the order wins. Depth is rebased so sessions under the main agent (not a row) count as top level, and a row is indented only when its parent is the row above it or an indented ancestor above it; otherwise it draws at depth 0. A working child of a done parent therefore isn't indented. `barorder` isn't changed.
- The open session's row has a repo-colour `▎` in its first cell; the cursor row has the selected background when column 2 has focus.

**Harness lines (point 2).** Claude's call: from the harness tab (`ProjectInfo.Main`):
- with a record: `Harness: <Record.Now>`, else `Harness: <Record.Summary>`, wrapped to two lines.
- with no record or an empty one: `Harness: <state>`, where state is `working 4m`, `waiting on you`, or `idle, last spoke 11:42` (`Since` as local time), the same wording the Everything view uses.
- no harness tab: `No harness running.`
- an empty project with no record (W1 panel 2): `No plan yet` dim, as the board draws it.

**Forum row.** `# Forum · <latest>` where latest is `ForumLatest.From`'s key (first word) and text, or the kind when there's no text; right side `<n> new` when `ForumNew > 0`, `–` when the forum has no posts. The forum tab may not exist yet; Enter on the row sends `TypeForum` (which opens it), and j/k onto it selects the tab if it exists, otherwise sends `TypeForum` too.

**Harness row.** `✳ Harness` left; right `^⇧s` dim then `◌4m` / `●` / `✓`, drawn from the harness tab's state (decided.md: 1D draws column 2's harness row state). Enter or a click calls 1F's `OpenHarness(project)` (p47).

**Empty project (W1 panel 2).** Harness and Forum rows, `SESSIONS 0`, then `Nothing yet. The harness starts the first ones.` dim, wrapped.

### Everything view (S01)

Title `EVERYTHING` / `⏎ open`. Rows: `Everything` bold; `13 projects in 4 repos.` (not archived; distinct `ProjectInfo.Repo`, "" counts as No repo); `Harness: ...` from the top-level harness (`Role=="harness"`, `ProjectID==""`), same wording as above; the counts summed over all tabs (◆ from all badges); then three foldable groups:

- `WAITING ON YOU`: tabs with `State=="needs_you"`, `NeedsYou` or `Look` set.
- `WORKING`: `State=="working"`.
- `FINISHED SINCE YOU LOOKED`: `State=="done"` and `Since` later than the last time this list was shown.

Each row `<symbol> <key> <title> · <project name>` with time on the right (minutes/hours for waiting and working, `HH:MM` for finished). Order within a group: `Created` (started order). Forum and board tabs are left out. A project's main agent is listed like a session in all three groups, as `main · <project name>` (S01: `◌ main · ADR-117`, `✓ main · General`): in a one-session project it does all the work, so leaving it out would hide that. Enter on it opens that project's harness float. The top harness has its own line above, so it gets a row only while it's waiting on A, as `● Harness · Top level`. The counts cover every tab, harnesses included, as column 1's do. Headings with no rows are left out. No numbers (1-9 do nothing here, as there's no numbering contract for Everything).

"Since you looked": the window keeps `everythingSeen` (unix ms) in `appState` next to `notesSeen`, saved the same way. It's set to now when the Everything view stops being shown (scope moves to a project, or the window quits while it shows), so while you're looking nothing vanishes. First launch counts as never looked (0).

**No projects (S13).** `Everything`, `No projects yet.`, then the wrapped sentence from the board. The sentence shows only when nothing is waiting, working or finished; with top-level sessions and no projects, the counts and groups show as usual. Title `EVERYTHING ⏎ open` (decided.md).

### Top level

Title `TOP LEVEL`. Rows: the loose tabs as session rows, numbered from `barorder.Rows`, then one unnumbered `\ Floating space` row with `◌` when any of 1F's `FloatingSpaceTabs()` is working (p46/p47); enter on it opens the floating space (today's action). No summary, Harness or Forum rows (decided.md).

### Scrolling (S11)

The block scrolls so the cursor row stays in view; the summary rows scroll with it (simplest; the board's scrolled state shows them on screen at 50 rows, which this keeps). When rows don't fit, the `SESSIONS 10` heading already carries the count, and a one-cell bar on the block's right inside edge (`┃` on a `│` track, dim) shows where the view is. Wheel scrolls without moving the cursor or focus.

### Folding

Enter, space and za on a heading (`SESSIONS`, `WAITING ON YOU`, `WORKING`, `FINISHED...`) fold it: `▸` before the heading when folded, rows hidden. Fold state is per heading per scope, kept in the block for the window's life.

## Keys and mouse (column 2 focused)

| Key | Does |
|---|---|
| j/k, arrows (0A's `ListDown/Up`) | move the cursor over selectable rows; landing on a session or the forum calls `SelectTab` (the screen follows); on the Harness row or headings nothing opens |
| j past the last row | `Do` returns false; 0A moves focus to the Session block (none with Everything picked: it stops) |
| gg / G | top / bottom |
| enter, click | heading: fold. Harness row: harness float. Session/forum: `SelectTab` and focus the terminal. Everything row: `SelectTab` (scope stays Everything) and focus the terminal |
| space, za | fold the heading the cursor is on; on a row, nothing |
| 1-9 (`GoToTab`) | the nth numbered row |
| h / left | focus column 1 (0A) |
| esc, q | focus the terminal (0A) |
| x | close (below) |
| r | rename in place (below) |
| m | move picker (below) |
| ^t | the heading's `^t new` hint calls 0A's new-tab action; not a column 2 key |
| drag a session row | `StartDrag(Drag{From: BlockList, Tab})`; column 1 drops (1C) |
| wheel | scroll |

`Focused(from)` puts the cursor on the open session's row (or the forum row when the forum is shown), else the first session row, else the Harness row.

Hints (bottom bar): `j/k switch · ⏎ open · r rename · m move · x close · esc back`, cut to fit by the shell.

## Close (point 3)

Claude's call (d261), agreed with 1E (p37): x calls 1E's `AskClose(m, tab)` in every case. It closes done or stopped tabs at once, asks in the Session block when that shows, and falls back to today's confirm popup itself when it doesn't (Everything picked, narrow). Focus returns to column 2 after y or n; 1E selects the next row after closing the open session.

```go
// sessionblock.go (1E)
func (s *sessionBlock) AskClose(m *Model, tab string) tea.Cmd
```

Until rd-session merges, `AskClose` doesn't exist on this branch. The x task is built last; if 1E hasn't merged by then, x calls today's `closeTab` path through one function in listblock.go (`listClose`), and switching it to `AskClose` is a one-line change made once 1E merges (or by 3J). No edit to 1E's file.

## Rename (W3 panel 3)

r on a session row turns it into an edit field in place (dashed look: reversed background, `▏` cursor), prefilled with the tab's title (key kept out of the field). The block's `Key` takes every key while editing: enter sends `TypeRename{Tab, Name}`, esc cancels, other keys edit. Hints while editing: `⏎ save · esc cancel`. Not on the Harness or Forum rows (the server would allow it; the canvas never shows it).

## Move picker (point 4)

Claude's call: a `Float` in `internal/app/movepicker.go`, opened with `OpenFloat`, `Dims() false`, placed beside the row: x just right of column 2, y at the row (clamped to the window), about 32x14. Rows: `Move <key> <title>…`, a filter line `/ <typed>▏`, projects grouped under repo headings (`ProjectInfo.Repo` basename, "No repo" for ""), filtered by substring on name as you type, the current project and archived ones left out, `+ New project…` last. `⌂ Top level` comes first, above the groups, unless the session is already there (W3 doesn't draw it, but today's picker has it and it's the only way to take a session out of a project by key). The filter takes plain letters, so the arrows, ctrl+j/k and ctrl+n/p move the highlight; enter moves, esc cancels. Enter on a project sends `TypeMoveTab{Tab, Project}`. Enter on `+ New project…` asks for a name in the same float (the filter text is the default), sends `TypeNewProject{Name}`, and on the next `tabs` message with a project of that name sends `TypeMoveTab` to it. The old `projectpicker.go` stays for 3J to delete. 1F gets told (forum note) that the picker uses the float slot, medium-less, at its own rect.

The forum and harness tabs aren't movable (server refuses); m on those rows does nothing.

## The forum view (point 1)

Claude's call: the forum stays a program in a tab (`inout forum <project>`, internal/forumview), shown in the terminal area when its row is selected. The window doesn't get the posts (only `ForumLatest`), and pulling posts into the window would need a server change and a second forum reader, for no gain the boards show. 0A already drops it from the bar order and treats it as a tab you `SelectTab`.

What changes in internal/forumview, to follow S04 (decided.md: S04 wins over W4):

```
10:12 main  decision → all
  Text box uses the palette's line editor; no second vim implementation.
10:40 5K1  question → 5K1  → d201
  Does the box swallow esc while a send is pending?
────────────────────────────────────────────────────────────
> type to post · tab kind (note) · @1B to say who it affects
```

- Header: time (`HH:MM` today, `Mon 14` + time before today) dim, the poster's key in accent (`From.Key`, or the title's first word, `you` → as stored), then kind and `→ <affects>` plain; `→ all` when the post has none. A decision link `→ d201` at the end of the header, dim.
- Text wrapped under it, indented two cells. Oldest first, following the bottom (as today).
- Rule line, then the composer: `> type to post · tab kind (note) · @1B to say who it affects` when idle; typing starts a post (today), tab changes the kind (today), enter posts (today).
- Decision links: Claude's call, no post field. A post links a decision when its text mentions one (`d` and digits, as a word, `d201`); the first mention is shown as `→ d201`. When not writing, up and down move a cursor over posts (the selected one's header reversed). Letters always start a post, j and k included, as the composer says "type to post"; enter on a post with a link calls the server's new `space-open` tab call.
- `space-open` (main's decision p36: 1D adds it, after rd-facts merges, touching only these lines, and lists them in its status):

```diff
 // internal/server/calls.go: a call a tab's program makes
+"space-open" {plugin string, space string, arg string?}
+// the server tells the window showing the calling tab to open that space as a float,
+// the same path as TypeNew{FloatOf, Space}; arg is passed to the space when the plugin takes one
 // internal/forumview/run.go
+func (c socketServer) OpenSpace(plugin, space, arg string) error
```

  Whether the decisions plugin's overlay can open at one decision is checked while building; if it can't, it opens as it is and the evidence says "doesn't jump to the decision" (no plugin change).
- "3 new" reset: the window sends `TypeForumSeen{Project}` when the forum tab becomes the shown tab, and again whenever `ForumNew` goes above 0 while it's shown.
- ctrl+b f, ctrl+shift+n/p keep working (0A, unchanged).

The forum tab is no longer pinned (there's no bar); `pinned()` in bartree.go stays for 3J to delete with the bar.

## The shared text box

decided.md ("From Decisions revamp") makes 1D own the one text box every window-drawn field uses, behaving like Claude's prompt and the decisions plugin's box. Contract posted as p54. It's a package, `internal/textbox`, because the forum composer runs in the `inout forum` program and can't import internal/app. It wraps bubbles v2.2.2's textarea (new dependency; same Bubble Tea version as InOut) with the plugin's keymap (plugin pane/field.go:51) and the plugin's image handling ([Image #N], sent as [Image #N: <path>]).

Used here by: the rename field and the move picker's filter (SingleLine), the forum composer (multi-line, images saved under the project folder's `images/`). 1C and 1H use it too, so it's the first task built.

## Contracts

- text box (p54), for 1C and 1H.
- 2I (`affects: ["2I"]`): the `listRow` model above and `(*listBlock).rows`.
- 1E: `AskClose` above.
- `space-open` above (1D's, per p36).

## Approaches considered

1. **Column 2 as one block with a row model (chosen).** One `rows()` builds every view's rows; `View`, keys, mouse and 2I all read it. Pro: one place for order, numbering and selection; goldens per state are cheap. Con: the row struct carries fields only some rows use.
2. **A block per view** (project, Everything, top level as separate `Block`s swapped by scope). Pro: each is small. Con: 0A gives column 2 one slot (`list *listBlock`); swapping means three cursors to keep in step with selection, and 2I would have three shapes to draw.
3. **Forum drawn by the window** instead of a program in a tab. Pro: decision links could open the overlay directly. Con: needs every post in the window (a server change), a second reader beside forumview, and reworks ctrl+b f and 0A's tab-based selection. Not worth it for one key.

## Tests

Goldens (internal/app/testdata, 120x30 where the column fits, and 200x50 for S01/S05/S11): everything (S01), project (S05), project unfocused (S02), scrolled (S11), empty project (W1 p2), no projects (S13), top level, rename editing, move picker open. forumview goldens updated for S04 and one with a decision link. Unit tests: rows order and numbering, finished-since-you-looked, harness lines in each case, fold, j past end, rename/move messages sent, forum-seen sending.

## Left to the builder

- Exact colours: use the theme names 0A's shell and 1C use for dim, accent, purple, amber, green (the canvas hex values are in the research notes); don't add new theme colours.
- How the floating space appears at the top level, from what `barorder.Rows` gives.
- Where the time words come from: reuse the Home page's helpers (home.go:1130) if they fit.
