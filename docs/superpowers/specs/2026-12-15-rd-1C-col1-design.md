# 1C Everything and projects (column 1) - design

This document describes how column 1 of the InOut redesign is built: the Everything block on top and the Projects block under it. It's written against 0A's block contract (forum p12) and 0B's facts contract (forum p7), with the restore/rename shape main accepted (p23, p25, p42). A was not available; every open point below is Claude's call, recorded in the decisions pane and the forum.

The line: column 1 shows what needs you across every project and every project under its repo, and moving through it switches the whole screen.

## What it looks like

At 200x50, column 1 is 32 wide (30 inside the border) and 48 high, with 0A's foot row (`^⇧? help   InOut 0.4.1`) under it. S01, drawn at 30 columns inside:

```
EVERYTHING  ^⇧g what needs you
All projects       ◌9 ●1 ✦1 ◆3
● 5J1 Esc back · Decisions  2m
✦ R1 release.sh · paas-code 9m
◆ 3 decisions              ^⇧d
🔔 24 new notifications   ^b N

PROJECTS                 n new
1 ✳ Harness           ^space ✓
⌂ Top level                 ◌1
▾ inout                     ●1
  2 InOut                   ◌1
  3 Decisions revamp     ◌3 ●1
  ...
▾ No repo                   ✦1
  General                    ✓
  paas-code-dev catch-up    ✦1
▸ Archived (3)
```

Colours (theme names, so a theme change reaches every block at once):

| What | Colour |
|---|---|
| ● ✦ ◆ and their counts | `theme.NeedsYou`, which 1C changes to #c79bff in internal/theme/theme.go once rd-shell merges, everywhere at once (main, p51) |
| `^⇧g` in the title | `theme.Accent` (stays as it is, p51) |
| ◌n | `theme.Working` |
| ✓ | the done colour column 2 uses (`theme.Running` today; builder checks) |
| Numbers, times, key hints, 🔔, No repo heading, Archived, archived rows, ? | `theme.Muted` |
| Repo heading | bold, in the repo's colour (from any tab whose `Repo` equals the project's `Repo`; muted when no tab has one) |
| Open project row | a `▎` in the repo colour in the first column (the board's 2px left border) |
| Highlighted row in the focused block | `theme.Selected` background |

## Approaches

1. **A new row model in column 1's own files (chosen).** One pure function builds column 1's rows from `m.projects`, `m.allTabs` and the fold state; both blocks draw from it, and 2I's strip draws from the same rows. Cursors are kept by row id, so a tabs broadcast that adds or removes rows doesn't move you.
2. **Reuse Home's `homeRepoRows`.** It already groups by repo and folds, but it puts a project under every repo its tabs are in, probes git itself and keeps its state in `homePage`. 0B now gives one `Repo` per project, so most of it would be worked around rather than reused.
3. **Grow the tab bar's tree (`bartree.go`).** That tree is tabs under projects; column 1 has no tab rows at all. Rejected.

What's reused: `TypeMoveTab` for drag-and-drop (as Home sends it, home.go:867), `TypeNewProject` and `TypeArchiveProject` as they are, the `appState` save path for folds (as `Folded` is saved today), `filepath.Base` for repo names (as palette.go's `repoName`), and `m.repoColour`. Nothing else from home.go or bartree.go; 3J deletes those later.

## The row model (contract for 2I)

```go
// col1rows.go
type col1Kind int
const (
	col1Harness col1Kind = iota // "1 ✳ Harness ^space ✓"
	col1Top                     // "⌂ Top level"
	col1Repo                    // "▾ inout ●1"; ID "repo:" + path, "repo:" for No repo
	col1Project                 // a live project
	col1Archived                // "▸ Archived (3)"; ID "archived"
	col1ArchivedProject         // dim, indented
	col1Edit                    // the inline new-project, rename or archive row
	col1Empty                   // S13's message lines
)
type col1Counts struct{ Working, NeedsYou, Flagged, Done int }
type col1Row struct {
	Kind    col1Kind
	ID      string      // project id, "repo:<path>", "archived", "harness", "top"
	Project string      // project id ("" for Top level and headings)
	Label   string      // name, repo base name, "Harness", "Top level"
	Num     int         // 1 Harness, 2-9 projects, 0 none
	Repo    string      // repo root path, "" No repo
	Colour  color.Color // repo colour, nil when unknown
	Indent  bool        // under a heading
	Folded  bool        // headings
	Unsure  bool        // trailing ?
	Counts  col1Counts  // project/top/harness: own; repo heading: sum of NeedsYou and Flagged only
	Open    bool        // the project the window is in (or Top level / Harness)
}
func (m *Model) col1Rows() []col1Row // folded groups' children left out
```

Posted as a `contract` with `affects: ["2I"]` when this spec is committed.

## The Everything block (`everything.go`)

Rows, top to bottom:

- **All projects**, with counts across every tab in `m.allTabs`: ◌ working, ● needs you (`State == "needs_you"`), ✦ flagged (`Look != ""`), and ◆n taken from the decisions plugin's topbar text (the first `◆<digits>` in it; left out when there isn't one). No counts at all when everything is zero (S13).
- **Waiting sessions**, longest first: every tab needing you or flagged, ordered by `Since` (needs you) or `LookAt` (flagged), oldest first. Each reads `<glyph> <key> <title> · <project>` truncated with `…`, and the age right-aligned (`2m`, `1h`, `3d`). Top-level tabs say `· Top level`. When none: one muted row, "Nothing waiting on you".
- **◆ row**: `◆ 3 decisions` (`◆ 1 decision` for one), the count being the ◆n parsed from the decisions plugin's `topbar` decoration text (`◆3 ◇2`), with `^⇧d` muted at the right. The plugin can't write S01's words itself, since InOut drops topbar text over 8 columns (1L, p113). Hidden when there's no decoration or ◆n is 0. Until 0A's `PluginTopbar` lands, it reads `m.topbar` filtered by `Plugin == "decisions"`.
- **🔔 row**: `🔔 <n> new notifications` with `^b N`, n from `m.notesUnread()` (1G, p29; today's `notesUnseenCount` until 1G merges). Hidden at 0.

The block's `Rows` is its row count plus the border, so it grows and shrinks with what's in it.

**Cap (point 1, Claude's call).** At most 5 waiting rows, and fewer if that would leave the Projects block under 8 rows inside. With more waiting than shown, the last shown row becomes `+ 4 more` (muted, `^⇧g` at the right); Enter on it picks Everything, whose column 2 list shows them all. Five because S11 shows two, and past five the block starts pushing the projects off a 50-row window.

Keys (block `Do`):

| Action | On | Does |
|---|---|---|
| ListDown / ListUp | any row | moves the highlight; on All projects calls `SelectEverything()` (the screen follows); other rows only highlight. At the last row, returns false so the shell moves to Projects. |
| ListOpen (Enter), click | All projects | `SelectEverything()` and focus column 2 |
| | a waiting row | goes there: `SelectProject(<its project>)`, then `SelectTab(id)`, then `Focus(BlockTerminal)`. Column 2 shows that session's project with it highlighted (Claude's call: you're about to act on it, so you see its project around it; column 2's own Everything lists keep Everything scope, which is 1D's). |
| | `+ n more` | `SelectEverything()` and focus column 2 |
| | ◆ | runs the decoration's own `Command` (`decisions.overlay` from 1L, p113), as clicking it in today's top bar does, which opens the plugin's ctrl+shift+d overlay |
| | 🔔 | `m.do(keys.Notifications)` (1G's list) |
| ListTop / ListBottom | | first / last row |

`Focused(from)`: from below (Projects, k at the top), the highlight goes to the last row; otherwise to All projects. When the window's scope is Everything, All projects shows as the open row.

## The Projects block (`projects.go`)

Rows from `col1Rows()`:

1. `1 ✳ Harness ^space` and the main harness's state at the right: ◌ working, ● needs you, ✓ done, nothing when idle. The main harness is the tab with `Role == "harness"` and no project.
2. `⌂ Top level` with its loose tabs' counts, plus the floating space's shells (`m.FloatingSpaceTabs()`, 1F p47: tabs whose FloatOf is the top harness and Space is empty), so it shows ◌ while something runs there (W4 panel 3). Muted with no counts when there are no loose tabs (S13).
3. Repo groups: heading `▾ <repo base name>` (`▸` when folded) with ●n ✦n summed from its projects, shown folded or not (S07). Projects under it, indented, numbered 2-9 in list order, then unnumbered. A project row shows its name, a muted ` ?` when `RepoUnsure`, and at the right ◌n (Working), ●n (NeedsYou), ✦n (Flagged), or ✓ when only `Done > 0`.
4. `▾ No repo` last of the repo groups, muted.
5. `▸ Archived (n)`, folded by default; open, its projects are muted and indented, with no counts.
6. With no live projects: S13's message, muted and wrapped: "No projects yet." then a blank line, then "Tell the harness what you're working on ("I want to do SD-901") and it makes one, or press **n** here."

**Order (point 2, Claude's call).** Repos in the order their first project appears in the server's project list (work.json order, so the order projects were made), No repo last; projects within a repo in that same order. This gives S01's order (inout, control-plane, factory-game-cyberpunk, No repo); alphabetical would put control-plane first, which S01 doesn't. Numbers come from `barorder.ProjectRows`, asked of 0A to group the same way (p44); they don't change when a repo folds.

**Top level (point 3, Claude's call).** It holds the loose tabs and the floating space, as column 2 shows them (decided.md). Landing on it calls `SelectProject("")`. It gets no number: the numbers are 1 for Harness and 2-9 for projects (S01), and Top level sits between them unnumbered.

**Scrolling (point 5, Claude's call).** The highlight is kept on screen with one row of margin. When the top visible row is inside a repo group (or Archived), that group's heading is drawn over the first line, so you always see which repo you're in (S11 note). The wheel scrolls without moving the highlight (Keys, Mouse). Harness and Top level scroll away like any row.

Keys (block `Key` first for the inline rows, then `Do`):

| Action | On | Does |
|---|---|---|
| ListDown / ListUp | | moves the highlight. Onto a project: `SelectProject(id)`, the whole screen follows. Onto Top level: `SelectProject("")`. Onto Harness, a heading or an archived project: highlight only (j/k never opens a float). At the top, false: the shell moves to Everything. At the bottom, it stays. |
| ListOpen (Enter), `l` | project, Top level | `Focus(BlockList)` |
| | Harness | `m.OpenHarness("")` (1F, p47) |
| | repo heading, Archived | fold or unfold |
| | archived project | nothing; the bottom bar says "u restore" |
| ListFold (space, za) | heading | fold or unfold; on a row, nothing |
| GoToTab(1) | | `m.OpenHarness("")`, the main harness float (S01) |
| GoToTab(2-9) | | highlights that project, unfolding its repo if folded, and `SelectProject` |
| ListTop / ListBottom | | first / last row |
| NewProject `n` | anywhere in the block | adds the edit row (below) |
| Archive `a` | live project | asks inline (below); elsewhere the bottom bar says "Only a project can be archived" |
| Restore `u` | archived project | sends `TypeRestoreProject{Project}`; elsewhere "u restores a project in Archived" |
| RenameTab `r` | live project | turns the row into an edit field (below) |
| MoveTab `m` | | `m.OpenMovePicker(<open session>, <row's screen y>)` (1D, p64), the same picker column 2 opens; with no open session, the bottom bar says so. The S02 board says "Move a tab here"; with j/k the open session is already in the highlighted project, so a move "here" means nothing. |
| Search `/` | | false, so the shell runs 1H's search (a stub until 1H merges) |

When a project with `RepoUnsure` is highlighted, the bottom bar says which folders it saw: `m.notice = "folders seen: inout, paas-code-dev"` (base names of `RepoSeen`), set on landing (W1 panel 3, d214).

`Focused(from)`: the highlight goes to the open project's row (Keys: "left again lands on column 1 with the current project highlighted"); from Everything (j at its end), to the first row.

### Inline rows (W1)

One edit row at a time; while it's up, the block's `Key` takes every key, and the bottom bar shows that row's own hints. The name field is 1D's shared text box, `textbox.New(textbox.Opts{SingleLine: true, Prompt: "New project: "})` from `internal/textbox` (1D, p54), so it edits like Claude's prompt; Enter submits, esc cancels (both come back with took=false).

- **n, new project.** The edit row `New project: ▏` appears as the last row under No repo, indented (where it will land; No repo's heading is added if there isn't one), and the highlight moves onto it. Bottom bar: `⏎ create · esc cancel`. Enter with a name sends `TypeNewProject{Name}`. The server makes it, starts its harness, broadcasts `tabs`, then moves the window to that harness's tab (client.go:674-683). The block keeps the typed name as pending. When the window lands on a tab that is the `Main` of a project that wasn't in the list before the create (matched by the pending name), the block highlights that project, calls `SelectProject(id)` (which lands on no session, since a new project's `LastTab` is empty and never the harness, so the terminal shows nothing) and `m.OpenHarness(id)` (1F, p47). That gives W1 panel 2 (the project open, its harness floating) with no server change. If nothing matches within 10 seconds, the pending name is dropped. Empty Enter or esc drops the row.
- **a, archive.** The project's row becomes `Archive <name>? y / n`. When it has running sessions (tabs in it with `State == "working"` or needing you), the bottom bar names them: `stops 5J1, 1A1 · y archive · n keep`, otherwise `y archive · n keep`. y sends `TypeArchiveProject{Project}` (the server closes its tabs, as today). n, esc or any other key keeps it.
- **r, rename.** The row becomes an edit field holding the name, cursor at the end. Enter sends `TypeRenameProject{Project, Name}` when it's changed and not empty; esc cancels. If the server refuses (name taken), its error arrives as today's `error` message in the bottom bar.

### Mouse

- A click on a row highlights it and does what Enter does, except on a project row, where it does what landing does (S02: "a click on a project does the same as landing on it with j/k"); a click on a heading's arrow or label folds it.
- Releasing a dragged session (0A's `Drag{From, Tab}`) over a project or Top level sends `TypeMoveTab{Tab, Project}` when the tab isn't already there (`DropTarget`). Over an archived project or a heading, nothing.
- The wheel scrolls the block (Projects only; Everything doesn't scroll).

### Folds

Folded repo ids and whether Archived is open are saved in `appState` (new fields `Col1Folded []string`, `ArchivedOpen bool`) the way `Folded` is saved today, so they survive a restart. 

## What column 1 asks of others

| From | What | State |
|---|---|---|
| 0A | Block, Selection, actions (ListX, GoToTab, NewProject, Archive, Restore, RenameTab, MoveTab, Search), Drag/DropTarget, `PluginTopbar`, foot row | contract p12; building |
| 0A | `ProjectRows` grouped by repo | asked p44; if not taken, 1C changes those lines after merge |
| 0B | `ProjectInfo.Repo/RepoUnsure/RepoSeen/Working/NeedsYou/Done/Flagged`, `LastTab` | contract p7 |
| 0B | `TypeRestoreProject`, `TypeRenameProject`, `Store.Restore`, `Store.Rename` | contract p23/p25; 0B or 1C adds them after rd-facts merges (p42) |
| 1F | `OpenHarness(project)`, `FloatingSpaceTabs()` | contract p47; until 1F merges, today's `toggleHarness` and loose tabs only |
| 1D | `internal/textbox` (SingleLine) | contract p54; main merges 1D's textbox commit into redesign early (p62), 1C merges redesign, then builds the inline rows |
| 1D | `OpenMovePicker(tab, y)` | contract p64; until 1D merges, m shows 1D's stub notice |
| 1G | `m.notesUnread()` | p29; `notesUnseenCount` until then |
| 1C itself | theme.NeedsYou to #c79bff | main, p51 |

## Goldens and tests

Goldens at 200x50 (the only size with column 1 until 2I), named `col1-*`: `col1-s01` (S01's column 1), `col1-folded` (folded repo with ●1), `col1-unsure` (? on a project, with the folders notice), `col1-archived-open`, `col1-new-row`, `col1-archive-question`, `col1-s13` (empty). Unit tests for the row model (order, numbering, folds, counts, purple climbing, ?), the cap, every key in the tables above, the inline rows, the drop and fold persistence.

## Not in this design

- A key to move a project to another repo (W1 panel 3: you tell a harness, by design).
- Archive suggestions after 14 days (W1 panel 4, "just a thought").
- The strip and rail drawings of column 1 (2I, from the row model above).

## Changed while building

- A click on a project does what enter does, so focus moves into column 2 as well (the Keys page: "a click on a row selects it and opens it (Enter)"). The Mouse section above said landing only, from S02's note; the Keys page wins for focus.
- Left from column 2 lands on the Everything block while Everything is picked, as that's where the row the screen is on is.
- ctrl+shift+k onto All projects only moves focus; k onto it switches the screen.
- a in column 2 asks about the project shown, on its row in column 1, and focus comes back after (the Keys page has a in columns 1 and 2).
- When the highlighted project goes, the highlight goes to the project the screen is on once the server has moved it, so the two always agree.
- A new project is noticed from the tabs message, not an OnSelect listener: acting inside a listener would tell the later ones about the moves in the wrong order. Its harness is a tab of it, so the terminal shows that rather than "Nothing open".
- A waiting project main agent is listed as "main · <project>", and the top harness as "Harness · Top level", as column 2 lists them (1D, p211, which replaced p175).
- theme.Working is the boards' amber, #e5b567 (it was a blue close to the focus border's), theme.Look is the same purple as NeedsYou, and repos are no longer handed a purple.
- SelectProject lands on the server's LastTab when this window hasn't been in the project yet.
- Top level counts every shell in the floating space, whichever tab it was opened over, as there's one floating space (1F, p77).
- A new project still opens if it comes within 30 seconds of asking, not 10: its harness can be slow to start. If another row is being typed in by then, it only appears in the list.
- x, J and K act on the open session, so in column 1 they work only from the row of the project it's in.
- After u the highlight goes to the next archived project, so several can be restored in a row.
