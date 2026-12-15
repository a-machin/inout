# 0A Shell and focus: design

This is the design for the first workstream of the InOut redesign. InOut's screen becomes two columns, a terminal and a bottom bar, and you can move focus between five blocks by keyboard and mouse. Everything else in the redesign draws inside what this builds, so this also fixes the shapes phase 1 builds against (the block contract).

Written without A (running on its own, as the project's `common.md` says). Every call below marked **Claude's call** is in the decisions pane under "InOut redesign build" and on the forum, and A can overrule it.

Sources: the brief (`briefs/0A-shell.md`), `decided.md` (including "Settled after the cold reads"), the Keys page, S01-S14, and three research passes over the code (findings with `file:line` folded in below).

## What A gets

```
┌ EVERYTHING ── ^⇧g what needs you ┐┌ PROJECT ──────────── ⏎ open ┐┌ inout › Decisions revamp › 5K1 Text box ─ keys go to the program ┐
│ All projects            ◌9 ●1   ││ Decisions revamp             ││                                                                  │
└──────────────────────────────────┘│ ✳ Harness              ^⇧s   ││  (the open session's terminal)                                    │
┌ PROJECTS ─────────────── n new ┐ │ # Forum                      ││                                                                  │
│ 1 ✳ Harness            ^space   ││ SESSIONS                     ││                                                                  │
│   ⌂ Top level              ◌1   ││ 1 1A1 Sending you can see  ◌ ││                                                                  │
│ 2 InOut                    ◌1   ││ 2 5K1 Text box             ◌ ││                                                                  │
│ 3 Decisions revamp     ◌3 ●1    │└──────────────────────────────┘│                                                                  │
│ ...                              │┌ SESSION ─────────────────────┐│                                                                  │
└──────────────────────────────────┘│ 5K1 Text box · builder       ││                                                                  │
 ^⇧? help              InOut Term   └──────────────────────────────┘│                                                                  │
 j/k move · h/l block · ⏎ open · esc back       tally 3             └──────────────────────────────────────────────────────────────────┘
```

- Column 1: the Everything block on top, the Projects block under it, a one-row foot (`^⇧? help` and the app's name).
- Column 2: the list block (the project you're in, the top level's loose tabs, or Everything's lists) with the Session block under it.
- The terminal on the right, full height, its title on its top border: `inout › Decisions revamp › 5K1 Text box`, with `keys go to the program` at the right when it has focus.
- The bottom bar, one row under the two columns (as every Screens board draws it, `.bot` inside `.left`), showing hints for the focused block, with plugin badges at its right.
- No tab bar, no top bar, no Home, no docked side pane.
- The focused block's border is blue (`#6cb6ff`, theme accent); the terminal keeps its repo colour when it isn't focused.

The lists in the columns are plain until 1C, 1D and 1E replace them: enough to switch project and session and to show focus moving.

## Approaches considered for the block contract

1. **An interface per block, plus named actions (chosen).** Each block is a Go type in its own file implementing `Block`. The shell holds one of each, draws their borders and titles, routes keys, mouse and wheel to them, and moves focus between them from a neighbour table. Keys resolve to named actions (`keys.Action`), and a block implements the actions it cares about. Phase 1 swaps a block's file, not a switch statement in `keypress.go`.
   - Pros: each phase 1 workstream owns one file and its own state, with no edits to `keypress.go`, `view.go` or `mouse.go`; column 1's swap (search results, the strip) is "put a different Block in the slot"; floats are the same shape again.
   - Cons: one more layer than today's `switch m.mode`; a block needs `*Model` to read tabs and projects, so the interface isn't pure.
2. **Functions on Model, switched on the focused block.** `m.focus` plus `switch m.focus { case focusProjects: m.projectsKey(k) }` in `keypress.go`, `view.go` and `mouse.go`, as modes work today.
   - Pros: no new types; matches today's style.
   - Cons: six workstreams editing the same three switches at once, which is what the plan's ownership table is trying to stop; swapping column 1's content needs another flag in every switch.
   - Not chosen: the merge pain lands exactly where phase 1 runs in parallel.
3. **A tree of generic widgets (a small layout engine).** Rejected without sketching further: nothing on the canvas needs nesting deeper than two columns of stacked blocks, and it's the most code to get wrong.

**Claude's call:** approach 1.

## The block contract (posted to the forum as a `contract`)

New file `internal/app/block.go`:

```go
// BlockID names the five places focus can be.
type BlockID int

const (
	BlockNone BlockID = iota
	BlockEverything // column 1, top
	BlockProjects   // column 1, under it (or column 1's swapped content)
	BlockList       // column 2: the project, the top level or Everything's lists
	BlockSession    // column 2, under the list
	BlockTerminal   // the open session
)

// Block is one of the blocks in the columns. The shell draws its border,
// its title on the top edge and the blue border when it has focus; the
// block draws what's inside.
type Block interface {
	// Title is the left and right text on the top border ("PROJECTS", "n new").
	Title(m *Model) (left, right string)
	// Rows is how tall the block wants to be, border included, in a
	// column w wide with avail rows free; 0 takes what's left.
	Rows(m *Model, w, avail int) int
	// View draws the inside, w×h cells.
	View(m *Model, w, h int, focused bool) string
	// Key gets every key first while the block has focus (a search field
	// takes everything); false lets the shell resolve it to an action.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	// Do runs a named action (list-down, list-open, rename...), n its count.
	// false means "not mine here": for list-down/list-up at the end of the
	// list, the shell moves focus to the block below/above.
	Do(m *Model, a keys.Action, n int) (bool, tea.Cmd)
	// Mouse gets a press, motion or release inside the block, X/Y relative
	// to its inside. The shell focuses the block on a press first, and
	// sends motion and release to the block the press went to.
	Mouse(m *Model, e BlockMouse) tea.Cmd
	// Wheel scrolls by delta rows (+ down) without moving focus.
	Wheel(m *Model, delta int)
	// Hints are the bottom bar's buttons while the block has focus.
	Hints(m *Model) []Hint
	// Focusable reports whether focus can land on it now.
	Focusable(m *Model) bool
	// Focused tells the block focus arrived, from (the block it came from)
	// so it can put its highlight where the Keys page says.
	Focused(m *Model, from BlockID)
}

type BlockMouse struct {
	X, Y       int            // inside the block, 0-based (may be outside it while dragging)
	WinX, WinY int            // in the window
	Kind       BlockMouseKind // MousePress, MouseMotion, MouseRelease
	Button     tea.MouseButton
	Mod        tea.KeyMod
}

// Dragging something from one block to another (a session onto a project,
// 1C): the block that got the press calls m.StartDrag once the mouse moves;
// on release over another block that implements DropTarget, the shell calls
// its Drop with X/Y inside it. A release anywhere else drops nothing.
type Drag struct {
	From BlockID
	Tab  string // the tab being dragged, "" for none
}
type DropTarget interface {
	Drop(m *Model, d Drag, x, y int) tea.Cmd
}
func (m *Model) StartDrag(d Drag)
// BlockAt is the block under window cell x, y and the cell inside it.
func (m *Model) BlockAt(x, y int) (id BlockID, ix, iy int)

// Hint is one bottom bar button: it shows Key and Label and runs Action,
// through the focused block's Do first, then the window's actions.
type Hint struct {
	Key, Label string
	Action     keys.Action
}
```

The terminal is not a `Block` value: it's the shell's own (the program gets the keys). It has `BlockTerminal` for focus and its own hints.

### Where each phase 1 workstream puts its state

`Model` gets one field, `shell shellState` (in `block.go`):

```go
type shellState struct {
	focus BlockID
	everything *everythingBlock // everything.go   -> 1C
	projects   *projectsBlock   // projects.go     -> 1C
	list       *listBlock       // listblock.go    -> 1D
	session    *sessionBlock    // sessionblock.go -> 1E
	col1       Block            // column 1's swapped content, nil for Everything + Projects (1H search, 2I strip)
	float      Float            // the one open float (1F, 1G)
	under      []Float          // floats to return to (the record-then-overlay exception)
	back       BlockID          // where focus goes when the last float closes
	lastTab    map[string]string // each project's last open session, by project id ("" top level)
	scope      Scope
	drag       BlockID          // the block a mouse press went to, until release
}
```

Each block type lives in its own file, which passes to its workstream with the merge. A workstream adds fields to its own struct and never to `Model` or `shellState`. Floats are their own types in their own files.

### Selection: how blocks learn and change where the window is

```go
type Scope int
const (
	ScopeProject Scope = iota // a project (or the top level, Project "")
	ScopeEverything           // Everything picked: column 2 shows Waiting / Working / Finished
)

type Selection struct {
	Scope   Scope
	Project string // the window's project, "" the top level
	Tab     string // the open session (the terminal), "" none
}

func (m *Model) Selection() Selection
// SelectProject switches the whole screen to project id ("" the top level),
// landing on the session that project last had open, else its first.
func (m *Model) SelectProject(id string) tea.Cmd
// SelectEverything picks the Everything block's view for column 2.
func (m *Model) SelectEverything() tea.Cmd
// SelectTab opens tab id in the terminal (the server moves the window
// into its project). Column 2's highlight follows.
func (m *Model) SelectTab(id string) tea.Cmd
// Focus moves focus to block b (calling its Focused).
func (m *Model) Focus(b BlockID)
func (m *Model) FocusedBlock() BlockID
```

Both column blocks keep their own cursor, because a highlight can sit on a row that opens nothing (a repo heading, ✳ Harness, the SESSIONS heading, Everything's group headings: j/k never opens a float). When the cursor lands on a project row (column 1) or a session or forum row (column 2), the block calls `SelectProject` or `SelectTab`, so the screen follows like tabs. `Focused(m, from)` puts the cursor back on the current project or open session when focus arrives.

`SelectTab` from Everything's lists keeps `Scope` at `ScopeEverything` (the window moves into that tab's project, as the server already does, but column 2 stays on Everything's lists). Only `SelectProject` sets `ScopeProject`. Column 1 shows the Everything block as current while the scope is Everything. The last open session per project is kept in the window (`lastTab`) until 0B's stored one lands; `SelectProject` reads 0B's when it exists. **Claude's call** (in memory now, 0B's later, one place to change).

Numbers. The window and the server both number tabs through `internal/barorder` (`Number`, used by the server at internal/server/calls.go:600-611), so changing `barorder` changes both with no server edit. Today `barorder.Rows` numbers the forum 1 and the main agent 2 in a project, and puts the projects among the top level's tabs. The boards number only column 2's session rows. **Claude's call:** `barorder.Rows` becomes column 2's rows:

- in a project: its tabs without the forum and the main agent (they're the # Forum and ✳ Harness rows, unnumbered), needs-you and working first, then done, each group in the server's tree order (decided.md, S11);
- at the top level: the loose tabs without the top-level harness (it's column 1's ✳ Harness row). No project rows.

`ctrl+shift+n/p` walk the same rows, and ctrl+b 1-9 and column 2's 1-9 use the same numbers. Column 1's numbers (✳ Harness 1, then projects) are column 1's own, from a new `barorder.ProjectRows`. The order plugins get (`barOrder`, internal/server/plugins.go:399) is server code: 0A asks 0B to make it the place in `barorder.Rows` (forum post).

### Named actions

Every key on the Keys page calls a named action. New ones in `internal/keys/keys.go`:

```go
// Window actions (direct keys, prefix keys, palette)
FocusLeft   Action = "focus-left"   // ctrl+shift+h, ctrl+shift+left
FocusDown   Action = "focus-down"   // ctrl+shift+j, ctrl+shift+down
FocusUp     Action = "focus-up"     // ctrl+shift+k, ctrl+shift+up
FocusRight  Action = "focus-right"  // ctrl+shift+l, ctrl+shift+right
FocusList   Action = "focus-list"   // ctrl+shift+b
// existing, rebound:
Harness     // ctrl+shift+s (was ctrl+shift+h); prefix space
TopHarness  // ctrl+space (was ctrl+alt+shift+h); prefix S
MoveTabEarlier / MoveTabLater // ctrl+alt+arrows only (ctrl+shift+k/j go to focus)

// List actions: keys inside a list block (keys.ListKeys), given to the
// focused block's Do
ListDown    Action = "list-down"    // j, down (count)
ListUp      Action = "list-up"      // k, up
ListTop     Action = "list-top"     // gg
ListBottom  Action = "list-bottom"  // G
ListOpen    Action = "list-open"    // enter (l is focus-right, below)
ListFold    Action = "list-fold"    // space, za (enter folds on a heading: the block decides)
ListNumber  // 1-9: GoToTab(n), the block decides project vs session
ListBack    Action = "list-back"    // esc, q: back to the terminal
Search      Action = "search"       // /           -> 1H
NewProject  Action = "new-project"  // n (column 1) -> 1C
MoveItem    = MoveTab               // m
Archive     Action = "archive"      // a           -> 1C
Restore     Action = "restore"      // u (Archived) -> 1C
CloseTab    // x (existing)
RenameTab   // r (existing; column 1 renames the project, 1C)
Record      Action = "record"       // o           -> 1E
NextLink    Action = "next-link"    // tab         -> 1E
PrevLink    Action = "prev-link"    // shift+tab   -> 1E
// J/K in lists: MoveTabLater / MoveTabEarlier (existing)
```

In a list, h/l (and ←/→) are the shell's focus-left/right unless the block's `Key` took them first; enter on a project row moves focus to column 2 (block's `Do(ListOpen)` calls `m.Focus(BlockList)`). With vim off only the arrows move (the shell asks `keys.Nav` with vim off, as today).

A stub action (a key whose real behaviour is phase 1's) shows "<what> isn't built yet (<key>)" as the bottom bar's notice, e.g. "Search isn't built yet (1H)". `evidence/0A/README.md` lists each with its workstream.

### Floats

```go
// Float is something over the screen that takes every key while it's up:
// harnesses, the decisions big picture, notes, plugin panels, the record.
type Float interface {
	Name() string
	// Rect is where it goes, given the window and the terminal area.
	Rect(m *Model, window, term Rect) Rect
	View(m *Model, w, h int) string
	// Key gets every key; false lets the window's direct keys and the
	// prefix run (so a float's own key closes it), and esc closes it.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	Mouse(m *Model, e BlockMouse) tea.Cmd
	Hints(m *Model) []Hint
	Dims() bool          // dim what's under it
	Closed(m *Model)     // told it's gone, whichever way
}

type Rect struct{ X, Y, W, H int }

// OpenFloat closes the open float (and any it was over) and puts f up,
// remembering the focused block to go back to.
func (m *Model) OpenFloat(f Float) tea.Cmd
// OpenFloatOver puts f over the open float; closing f goes back to it.
// The one use: d in Claude's record opens the decisions overlay.
func (m *Model) OpenFloatOver(f Float) tea.Cmd
// CloseFloat closes the top float: back to the one under it, else focus
// goes back where it was.
func (m *Model) CloseFloat() tea.Cmd
func (m *Model) OpenFloatNow() Float // nil when none

// Size helpers (decided.md, Floats)
func FloatMedium(term Rect) Rect        // about 100x30, centred, capped to term
func FloatLarge(term Rect) Rect         // term less 2 columns and 1 row each side
func FloatHarness(window Rect) Rect     // the window less a small margin, over the columns
```

A float that holds a tab (the harnesses) also implements:

```go
// TabFloat is a float showing a tab's terminal: the window tells the
// server to size that tab to Inner, and sends pastes and the wheel to it.
type TabFloat interface {
	Float
	Tab() string
	Inner(m *Model) Rect // the terminal's cells inside the float
}
```

A mouse press outside an open float closes it, then is handled as if no float were up (so a click on a column 2 row with a harness up closes the harness and goes to that row, decided.md). **Claude's call**, for every float.

One float at a time is enforced by there being one slot (`shell.float`) plus `under`, which only `OpenFloatOver` pushes onto. Today's harness drop-down, floating space, popovers, palette, help and the other modes keep working as they are; 1F, 1G and 1H move them onto `Float` as they rebuild them.

Key order with a float up: float's `Key` -> esc closes it -> the window's direct keys and prefix (so ctrl+space closes the harness float) -> nothing else (keys never reach a block or the terminal under a float).

### Overlays that never take keys

The toast and the notifications list sit over the terminal area, never take keys and don't close a float (decided.md, Notifications). They get their own slot:

```go
type Overlay interface {
	Name() string
	Rect(m *Model, window, term Rect) Rect
	View(m *Model, w, h int) string
	Mouse(m *Model, e BlockMouse) tea.Cmd // a click on it; keys never come
}
func (m *Model) ShowOverlay(o Overlay) // replaces one with the same Name
func (m *Model) HideOverlay(name string)
```

Overlays draw above floats. Today's toast and notifications keep drawing where they are until 1G moves them onto this.

### Column 1's content

```go
// SetColumn1 replaces column 1 (both blocks) with b, which takes the
// Projects slot for focus (BlockProjects); nil puts Everything and
// Projects back. 1H's search results; 2I's strip.
func (m *Model) SetColumn1(b Block)
```

### The bottom bar

- Hints: the open float's `Hints`, else the focused block's, else the terminal's (`^b prefix · ^⌥p palette · ^⇧? help`). In a list the default is `j/k move · h/l block · ⏎ open · esc back`. Clicking a hint runs its action (block `Do` first, then `m.do`) and never moves focus.
- Special states keep their text from today's `strip()`: reconnecting, copy mode, rename, prefix waiting, notice.
- Plugin badges at the right: plugin `strip` decorations of the open session (today's `stripText`) and every plugin `topbar` decoration except the decisions plugin's (d216).
- Accessors for phase 1:

```go
// PluginTopbar is plugin's topbar decoration text, "" when it has none.
// 1C reads the decisions plugin's ("◆3 ◇2") for the ◆ row.
func (m *Model) PluginTopbar(plugin string) string
// TabBadges is tab id's tab.badge decorations. 1D draws them on rows.
func (m *Model) TabBadges(id string) []protocol.Decoration
```

## Layout

`internal/layout/layout.go` gets:

```go
type Rect struct{ X, Y, W, H int }
type ShellMode int
const (
	ShellFull ShellMode = iota // both columns
	ShellTermOnly              // no columns (zoom, or too narrow until 2I)
	// 2I adds ShellStrip, ShellRail
)
type Shell struct {
	Mode       ShellMode
	Col1, Col2 Rect // the columns, above the bottom bar
	Foot       Rect // column 1's foot row
	Bar        Rect // the bottom bar
	Term       Rect // the terminal block, border included
}
// ShellFor lays out a window cols×rows.
func ShellFor(cols, rows int, zoom bool) Shell
```

Widths (**Claude's call**): the boards are 1240px wide with column 1 at 224px and column 2 at 256px, about 32 and 37 cells at the board's font. From 149 columns up (32+37+80) the terminal gets the rest: at 200 that's 131. Below that the two columns share `cols - 80` in the boards' proportion (224:256), with floors of 24 and 28, so the terminal never drops below 80 (decided.md): at 140, 28 and 32. Under 132 columns (24+28+80) there's no room for both columns, and until 2I builds the strip and the rail the window shows the terminal alone (`ShellTermOnly`), with the bottom bar full width under it. 2I replaces everything under 140.

Heights: the terminal is full height (`bodyRows()` becomes the terminal block's height; nothing reserves a strip row under the terminal any more). Column 1: Everything takes its `Rows`, the foot 1 row, Projects the rest. Column 2: Session takes its `Rows`, the list the rest. The bar is the last row under both columns.

`tabArea()`/`tabOrigin()` become the inside of the terminal block (inside its border), so everything placed against them today (harness, floats, popovers, popups, toasts, copy mode, selection; research list) lands over the terminal area with no change. Zoom (prefix z) hides the columns.

## The old tab bar, top bar, Home and dock

**Claude's call:** take them off the screen and out of key and mouse routing, leave their code. `barWidth()`, `topRows()`, `panelWidth()` return 0 and `homeShown()` false; nothing draws or routes to them; the keys that reached them go elsewhere (below). The code stays for 1C to reuse (`bartree.go`, `home.go`'s repo grouping) and 3J to delete.

Considered: deleting them now (big diff in files 1C wants to read, and ~100 tests to rewrite or drop for code nobody can reach); keeping them reachable behind a setting (two layouts to keep working through phase 1). Neither is worth it.

Tests that only exercise what's now off screen (tab bar mode, Home, top bar, docked panel, the rail goldens) are skipped through one helper, `offScreen(t, "tab bar")`, so 3J can find them all with one grep and delete them with the code. Tests of behaviour that still exists but whose keys or geometry moved are updated.

The docked plugin panel (prefix D, the decisions pane) can't dock any more. Until 1F, opening a panel shows "Plugin panels open as floats with 1F" in the bottom bar. Help always opens as its pop-up, not docked. Rail (prefix R) is a stub until 2I.

## Keys

**Claude's calls**, per the Keys page:

| Key | Today | Becomes |
|---|---|---|
| ctrl+shift+h / j / k / l, ctrl+shift+arrows | harness / move tab down / up / tally peek | focus left / down / up / right |
| ctrl+shift+b | tab bar | focus column 2 (list) |
| ctrl+shift+s | - | this project's harness (today's drop-down until 1F); at the top level, the project column 1's cursor is on, else the main harness |
| ctrl+space | - | the main harness (today's drop-down until 1F) |
| ctrl+alt+shift+h | top harness | dropped: the Keys page moves it to ctrl+space |
| ctrl+alt+arrows, J/K in lists | move tab | unchanged |
| prefix h (Home), prefix b (tab bar), prefix tab (focus panel) | Home / tab bar / panel | unbound: no prefix route for focus, no Home, no dock |
| ctrl+shift+o | notes plugin's record | unchanged here; 1E rebinds it to the record float |
| tally's ctrl+shift+l (peek) | tally | ctrl+alt+y (beside tally's ctrl+shift+y panel; not on the Keys page or in any manifest) |

Focus neighbours (a table 2I can change):

| From | left | down | up | right |
|---|---|---|---|---|
| Everything | - | Projects | - | List |
| Projects | - | - | Everything | List |
| List | Projects | Session | - | Terminal |
| Session | Projects | - | List | Terminal |
| Terminal | List | - | - | - |

A move to a block that isn't focusable goes to the next one that way, else does nothing. Going left from the terminal lands on column 2's highlighted row; left again lands on column 1 with the current project highlighted (each block's `Focused(m, from)` does the highlighting). From a harness float, ctrl+shift+h closes it and focuses column 2 (decided.md, Floats); today's drop-down does the same.

## Mouse

- Press inside a block: focus it, then the block's `Mouse` (a press on a row selects and opens it). Motion and release go to the block the press went to (`shell.drag`), so 1C can handle a drag onto a project.
- Press inside the terminal: focus the terminal, then today's terminal mouse handling (selection, program mouse).
- The wheel scrolls whichever block it's over, without moving focus; over the terminal, today's scrollback.
- A click on a bottom bar hint runs its action; focus stays.

## The plain lists (until 1C, 1D, 1E)

- Everything: "All projects" with the waiting count; enter or click picks Everything for column 2.
- Projects: `✳ Harness ^space`, `⌂ Top level`, then the open projects in the server's order (no repo grouping, no Archived: 1C), numbered 1-9. j/k switches the screen as it lands; enter moves focus to column 2. Enter on ✳ Harness opens the main harness.
- List, in a project: the project's name, `✳ Harness ^⇧s`, `# Forum`, `SESSIONS` then its tabs in bar order, numbered. j/k switches the open session. At the top level: the loose tabs. With Everything picked: Waiting / Working / Finished, every tab by state.
- Session: the open session's name, role and state. Titled "SESSION".

## Goldens and the real run

- 120x30 is under 132 columns, so existing goldens show the terminal alone with the bar under it. New goldens at 200x50 (and 140x40 for the narrowest full layout): the frame with focus on each of the five blocks, and the bottom bar per block. Existing goldens are rewritten for the new frame (their content is unchanged; the bar is gone and the columns are there).
- Real run through the runner at 200x50 with a fake claude, captures in `evidence/0A/`, as the brief lists.

## Constraints

- Files: only those the brief lists, plus new files under `internal/app`. Nothing in `internal/protocol` or `internal/server`.
- No push, no PR, no install. Commits on `rd-shell`.

## Left to phase 1

Repo grouping, counts and purple (1C); column 2's real rows and the forum (1D); the Session block's content (1E); every float (1F); toasts and notifications (1G); palette, help, prefix popup, search and the key table after merge (1H); under 140 columns (2I).
