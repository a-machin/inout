# 1F Floats: harnesses, decisions big picture, notes, floating space, plugin panels

This is the design for workstream 1F of the InOut redesign. Everything that isn't the open session floats over it by one set of rules: the two harnesses (ctrl+space, ctrl+shift+s), the decisions big picture (ctrl+b D), notes (ctrl+shift+e), the floating space (ctrl+\) and every plugin surface (popovers, panels, plain spaces). It builds on 0A's float slot (forum p12) and is written against the boards S01, S03, S06, S08, S13 and W4.

Running without A: every call here is Claude's call, recorded in the decisions pane (d247, d250, d253, d255, d264) and the forum (p46, contract p47).

## Why

Today these surfaces are a mix: the harness drops down Quake-style over one tab, the floating space belongs to each tab, plugin panels dock on the right, popovers sit wherever, notes open nvim in a tab's floating space. The redesign has no side pane and no tab bar, so all of them become floats with the same rules: one at a time, opening one closes the open one, esc or its own key closes it, and keys go back where they were.

## Goals

- Main harness (ctrl+space) and project harness (ctrl+shift+s) as floats over nearly the whole window, with S01/S03's title line, keys and swap.
- InOut opens on the main harness when nothing is waiting (S01).
- ctrl+b D opens the decisions big picture as a large float. On redesign before the plugin branch is merged, that's the existing decisions panel shown large; with the plugin branch, it's S06.
- Notes (ctrl+shift+e) as W4 panel 2, at the terminal area's size (main, p22).
- Floating space (ctrl+\) as W4 panel 3: terminal-area size, no dimming, shared under ⌂ Top level.
- Plugin popovers and panels as floats (d216).
- Goldens prove every float and the one-float rule.

## Non-goals

- Help, palette (1H), record float (1E), toast and notifications list (1G), move picker (1D). They use the same slot; 1F doesn't build them.
- Drawing ◌ / ✓ / time on the ✳ Harness rows (1C, 1D) or on ⌂ Top level for the floating space (1C).
- Deleting the old dock, drop-down and floating-space code paths. 3J deletes what's left; I replace the routes.
- Merging the plugin branch (A does).
- The decisions dashboard (`decisions dashboard`). It stays as it is; g in the overlay stops opening it (it opens the board). Left for A to decide whether it's still reachable another way.

## Anti-goals

- Anything that lets keys reach the terminal or a block under a float.
- A float that hides column 1 other than the harnesses (W4: "leave column 1 visible").
- Changing the ctrl+shift+d overlay's look or place (S08: unchanged, top centre of the terminal area).

## What 0A gives me (p12)

`Float`, `TabFloat`, `OpenFloat`, `OpenFloatOver`, `CloseFloat`, `OpenFloatNow`, `FloatMedium`, `FloatLarge`, `FloatHarness`, press-outside-closes, and key order (float `Key`, then esc closes, then window direct keys and prefix, so a float's own key closes it). 0A's spec says today's drop-down, floating space and popovers keep working until 1F moves them onto `Float`; that's this work. Built in 0A's Task 6, not yet on rd-shell at the time of writing, so the plan starts after rd-shell merges into redesign.

## Approaches

### The big picture (d247)

1. **A new popover in the plugin, from the overlay's code (picked).** Plugin branch `rd-bigpicture` adds a `decisions.board` popover (width 200, height 60, so InOut caps it to large) running `bin/decisions board`. prefix D binds to it instead of the panel; g in the overlay opens it with `space/open` instead of opening the dashboard as a tab. The board reuses the overlay's rows and actions across every project.
2. Reshape the dashboard: it's a history and audit browser (pieces of work by week, flow trees, a record view, arrows only, no by-kind view). S06 is a to-do list, much closer to the overlay. Dropped.
3. InOut draws it: InOut only gets decoration strings from the plugin today, so this needs a new feed of every decision plus send/open routed back, against d216's no protocol change. Dropped.

### Sizes (d250)

1. **Popovers keep their own size, capped to large; panels medium, decisions panel large (picked).** No manifest change.
2. A `size` manifest key. Outside my files, and the plugin on main doesn't set it, so ctrl+b D wouldn't be large on redesign. Dropped.

### Notes (d255)

1. **Keep it a notes-plugin space, with a new small editor program (picked).** The server already runs plugin spaces with an owner tab and passes `INOUT_SPACE_DIR` (the owner's folder). Owning it by the project's harness gives one per project and a folder that is the project folder (`paths.ProjectDir`, the main agent's cwd, harnesscalls.go:381).
2. Keep nvim. No tabs, esc can't close it, not saved as you type. Dropped.
3. The window draws an editor. No text box library in the repo; the editor would have to run inside the window's update loop. Dropped.

### Floating space (d264)

1. **Shells owned by the top-level harness (picked).** `TypeNew{FloatOf: topHarness}` already makes and reuses them; no server change.
2. Keep one per tab. Against W4. Dropped.

## The design

### Float types (all in my own new files)

| Float | File | Rect | Dims | Closes on | Tab it shows |
|---|---|---|---|---|---|
| Main harness | harnessfloat.go | `FloatHarness(window)` | yes | ctrl+space, ctrl+b S, esc esc when idle, ctrl+shift+h (then focus column 2), click outside | top harness tab |
| Project harness | harnessfloat.go | `FloatHarness(window)` | yes | ctrl+shift+s, ctrl+b space, as above | project's main agent tab |
| Floating space | floatspace.go | terminal area (`m.term` rect, no margin) | no | ctrl+\, prefix \ (esc goes to the shell) | top harness's shell/pin space tabs |
| Notes | spacefloat.go (kind space, notes) | terminal area | yes | ctrl+shift+e, prefix e, esc | `notes/notes.notes` space of the project's harness |
| Plugin popover | spacefloat.go | asked size capped to `FloatLarge(term)`, top centre of term | yes | its command's key again, esc (sent to the program first, see below) | the popover's space tab |
| Plugin panel | spacefloat.go | `FloatMedium(term)`; `decisions/decisions` `FloatLarge(term)` | yes | its key again, esc | the panel tab |
| Plain plugin space (notes.record when 1E falls back to the dossier) | spacefloat.go | terminal area | yes | its key again, esc | the space tab |

All of these are `TabFloat`s: the window sizes the tab to `Inner` (the rect less the border and title row) and sends pastes and the wheel to it. Keys the float's `Key` takes go to the tab (`sendKey`), exactly as the terminal does today.

**Which keys a float keeps.** A `TabFloat` takes every key and sends it to its tab, except: its own key(s) and the window's direct keys and prefix (returned false so the slot runs them, which closes it or opens another float), and ctrl+shift+h/j/k/l (handled per float, below).
- esc: the harnesses send esc to Claude and close on esc esc within 400ms when Claude is idle (today's rule, `harnessKey`) (d253). The floating space sends esc to the shell (it's a shell; W4 lists only ^\ hide). Every plugin surface (popover, panel, plain space) follows decided.md's "From Decisions revamp": esc goes to the program, which hides itself (the decisions overlay calls `space/hide`, the old pane calls `panel/focus {focused:false}`), and the float closes when the tab hides. If the space is still shown 250ms after an esc (a program that ignores esc, such as tally's peek), the window hides it itself, the same way `space/hide` does. The window never hides first, because the overlay's own `space/hide` would then fail on an already-hidden popover (docs/plugins.md:437). The program keeps running either way, so a half-typed answer is still there next time. A click outside hides it straight away. Notes are the one plugin space whose esc the window takes: the notes float returns false on esc, the slot closes it and `Closed` hides the tab (my own editor doesn't need esc).
- When any float closes, focus goes back to the block it was opened from, and when that's the terminal, to the same tab (0A's slot does this; my floats don't move focus themselves except ctrl+shift+h from a harness).
- ctrl+shift+h from a harness closes it and focuses column 2 (S01, S03). Every other float swallows ctrl+shift+h/j/k/l and sends them to its program, since a `Key` that returns false hands the key to the window's direct keys (0A spec line 291), and W4 says other floats take every key until closed.

**Title line.** The float frame is drawn by me (0A gives the rect). Border blue (`--focus`), radius as the other boxes, title on the top border:
- Main harness: left `✳ Harness`, right `keys go to the harness · ^space close`.
- Project harness: left `<Project name> › ✳ Harness`, right `keys go to the harness · ^⇧s close`.
- Floating space: left `Floating space · <shell name>`, right `^\ hide`; when it holds more than one shell or pin, a row of their names under the title as today's space row, current one highlighted.
- Notes: left `Notes · <Project name>` (`Notes · ⌂ Top level` at the top level); the editor draws its own `project | mine` tabs and `saved · ^⇧e or esc close` footer.
- Popovers keep drawing themselves with today's frame (`popoverBox`), so the ctrl+shift+d overlay doesn't change.
- Panels: left `<panel title>`, right `<key> close`.

### Harnesses

- `ToggleHarness(project)`: ctrl+space calls it with "" (main), ctrl+shift+s with the selected project.
  - Same harness already open: close.
  - The other harness open: open this one (the slot closes the other), so ctrl+space swaps from the project harness to the main one, and ctrl+shift+s the other way.
  - ctrl+shift+s at the top level or with Everything picked: `Selection().Project` is the highlighted project (j/k in column 1 switches the screen, so the highlight is the selection); with none, the bottom bar says "No project highlighted. Pick one in column 1 for its harness." This follows the brief and S03, over 0A's stub table (0A spec line 381 falls back to the main harness); my `ToggleHarness` replaces that stub.
  - A project with no main agent: the main harness, and the bottom bar says "<Project> has no harness yet, so this is the main one."
- Opening sends today's `TypeHarness{ID, Project}` and waits for `harnessArrived` to name the tab, as `toggleHarness` does now (harness.go:68-126), so the fresh-start rule (`openHarness` :79, Claude restarted after `FreshAfterMinutes` idle) keeps working. The float is opened when the tab is known.
- Hidden, the harness tab keeps running as any server tab (d253). ◌ and time on its rows are 1C's/1D's from 0B's facts.
- `OpenHarness(project)` is the open-only form for rows (1C, 1D) and the new-project flow (1C).
- Startup (S01 "How you get here"): after the first `tabs` message, if nothing is waiting, open the main harness float; if something is, open that session as today. One-shot, in model.go's startup lines (posted first, p48). With no harness tab yet (S13's empty InOut), S13 draws the harness in the terminal area, not a float: the empty state stays 1C's/0A's; startup does nothing extra there.

### Floating space

- ctrl+\ / prefix \ toggles it. New shells are owned by the top harness tab (`m.topHarnessID()`, the tab with role `harness` at the top level). First open sends `TypeNew{Kind:"shell", FloatOf: top}`; later opens reuse. If there's no top harness tab yet, the window first sends `TypeHarness{}` (which makes it, as ctrl+space does) and asks for the shell when it arrives.
- Shown tabs: every shell and pin space tab (`FloatOf != "" && Space == ""`) whatever its owner, oldest first. Shells made over ordinary tabs before the redesign show here too, so none are left running out of reach. `ctrl+t` inside it (today's "another" key) adds one; today's space-row keys keep working.
- `FloatingSpaceTabs()` is exported for 1C/1D's ◌.
- Pins (`OpenPin`) go to the same owner.

### Notes

- New action `notes` (ctrl+shift+e, prefix e), registered by 0A or 1H (p47). The window sends `TypeNew{FloatOf: <project's main agent, else top harness>, Space: "notes.notes"}` and opens a `spaceFloat` when the tab arrives.
- I remove `ctrl+shift+e` and `prefix e` from internal/builtin/notes/inout-plugin.toml and point `notes.notes`'s command at a new `notes2` program (name in the plan). The old `edit` program stays for anything else that calls it.
- The program (new package `internal/notesview`, run like `forumview`):
  - Which project: it reads `INOUT_SPACE_OWNER` (the owner tab) and asks the server for the tab list over the existing client protocol (the same `tabs` message the window gets), so it knows the owner's `ProjectID` and the project's name. It doesn't use the owner's folder, since a main agent started with a cwd lives in a repo worktree (harnesscalls.go:379-382) and Claude can `cd`.
  - Two tabs: `project` edits `paths.ProjectDir(id)/notes.md` (`paths.Harness()/notes.md` at the top level, the main harness's folder), which Claudes can read; `mine` edits `<StateDir>/notes/<project id, or "top">.md`. tab switches.
  - These are new files. Today's per-tab notes (`<repo>/.nvim/fterm/notes/<id>`, the `notes_path` MCP tool, the prefix O picker, prefix E) stay as they are, reachable through the picker; W4's notes are per project and those are per tab, so they're a different thing.
  - Plain text editing: typing, backspace, delete, enter, arrows, home/end, page up/down, word wrap on display. Saves 300ms after the last change and on exit; the footer says `saved` or `saving`.
  - Reads the file again when it changes on disk and you haven't typed since (a Claude may append to the project notes).
- It keeps running while hidden, so reopening is instant and nothing is lost.

### Plugin popovers, panels and plain spaces

- A popover space tab that arrives for the open tab (today's `popover` handling, float.go:749) opens a `spaceFloat` through `OpenFloat`, or `OpenFloatOver` when `RunCommandOver` asked for it (1E: record, then d, then back).
- A panel (`togglePanel`, dock.go) no longer shows "Plugin panels open as floats with 1F": it asks the server for the panel tab as today and opens it as a `spaceFloat` of kind panel. The panel's own key toggles it.
- The float closes when its tab hides (`space/hide`) or closes; `Closed` hides the space tab (`hidePopover`, keeps it running) as today.
- Plugin calls keep working (decided.md, "From Decisions revamp"): `space/open` opens the space as a float, `space/hide` and `space/close` close the float, and `panel/focus {focused:false}` from a panel tab (the old docked pane's esc) closes the panel float. `panel/focus {focused:true}` opens it. Focus reports (DECSET 1004) go to the float's tab when it opens and when it closes, as they did for the docked pane and popovers. `tabs/list`, `tab/*` aren't touched.
- Running a plugin command whose space is already the open float closes it (own key closes), so ctrl+b D closes the big picture.

### The plugin branch (`rd-bigpicture`, decisions plugin repo)

- `[[spaces]] id = "decisions.board", kind = "popover", width = 200, height = 60, command = ["bin/decisions", "board"]`; `[[commands]] decisions.board`; `prefix D` moves from `decisions.pane` to `decisions.board`. `[[panels]] decisions` stays declared, unbound.
- `bin/decisions board` (new, in pane/): title `DECISIONS · every project · <n> need you · <n> Claude's call` with `⏎ open · s send · o go to · esc` at the right; left: NEED YOU then CLAUDE'S CALLS SINCE YOU LOOKED across every project (glyph, id, title, `<project> · <key>` right-aligned); right (about a quarter of the width): BY PROJECT (◆n ○n) or BY KIND (◐ changes outcome, ⇡ leaves machine, ○ easy to undo, ✕ hard to undo), tab switches; footer `j/k move · tab by project / by kind` and `ctrl+b D close`. j/k and arrows move, enter opens the decision (as the overlay does), s sends that session's ready answers, o goes to the session and hides the board, esc hides. Built from the overlay's model and rows.
- The docked pane's `p` (dock the panel) is removed: there's nothing to dock to. Its esc already calls `panel/focus {focused:false}`, which now closes the panel float.
- g in the overlay opens `decisions.board` with `space/open` (hiding the overlay) instead of `openDashboard`.
- `go test ./...` in the plugin worktree.

### What changes in today's code

- harness.go: `toggleHarness` becomes the opener for `harnessFloat`; `harnessRect`/`harnessBox` go (the rect is `FloatHarness`, the frame is mine). `harnessKey`'s esc-esc rule moves into the float's `Key`.
- float.go: `floatRect` becomes the terminal area; `floatBox` draws inside the float; `toggleFloat` owns by the top harness; `popoverRect` caps to `FloatLarge(term)`. The old body-layer drawing of the floating space and popovers (view.go) moves to the slot.
- dock.go: `togglePanel` opens a panel float.
- keypress.go/keys.go: only what 0A/1H register for me; I don't edit keys.go.
- model.go: startup lines only.

## Tests

- Unit: `ToggleHarness` (open, close, swap both ways, top level with and without a highlighted project, project with no main agent), floating space owner and reuse, notes owner (project harness, top harness at the top level), popover rect capping (100x30 stays, 200x60 becomes large, tally 40x8 stays) and placement, panel size (medium, decisions large), one-float rule (open notes with the harness up closes the harness; `RunCommandOver` returns to the opener), keys under a float never reach the PTY, ctrl+shift+h from a harness focuses column 2, esc esc rule.
- notesview: editing, tab switch, save after change, external change reload, exit save.
- Goldens (200x50 and the existing 120x30 where they fit): `float-harness-main`, `float-harness-project`, `float-harness-swap`, `float-notes`, `float-space`, `float-panel` (a test plugin panel, medium), `float-popover-large`, `float-one-at-a-time` (opened harness then notes: only notes drawn).
- Plugin repo: board model tests (rows across projects, tab switch, keys) and the manifest binding.

## Real run (evidence/1F/)

seed-demo throwaway at 200x50, plugins built into the throwaway (the decisions plugin from rd-bigpicture for S06, and from main for the fallback). Captures: `S01-harness`, `S01-startup`, `S03-harness`, `S03-swap`, `S06-bigpicture`, `S06-fallback-panel`, `S08-overlay`, `S13-empty`, `W4-notes`, `W4-notes-top`, `W4-floatspace`, `W4-one-float`. Every key in S01/S03/S06/S14's floats rows and W4's table tried, listed in `evidence/1F/README.md`.

## Open questions

- Whether 0A's key order lets a float take ctrl+shift+h before the window's focus keys run (the harnesses need it). If not, I ask 0A or 1H in the forum.
- Whether the main agent's live folder is always the project folder (it is when started by `openSession`, harnesscalls.go:442). If a project's main agent was started elsewhere, notes land in that folder; the plan checks this and falls back to `paths.ProjectDir` by passing the project id in the space's environment only if a server change is cheap (0B).
- The decisions dashboard: settled by 1L (p108, d44): it becomes a `decisions.dashboard` popover (200x60, so large here), opened by g on the board. From 15 Dec 1L owns the plugin branch rd-bigpicture; 1F makes no more commits there.
