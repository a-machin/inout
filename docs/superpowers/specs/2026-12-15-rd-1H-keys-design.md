# 1H Keys, help, palette, prefix and search

This is the design for workstream 1H of the InOut redesign. The line it serves: you can find any key and jump anywhere by name. Help lists keys by block, the palette groups projects, sessions and actions across InOut, the prefix popup shows the new prefix keys, and / searches everything.

Boards: S09 (palette), S10 (help), S14 (prefix), W3 panel 4 (search), the Keys page. It builds on 0A's block contract (forum p12) and 0B's facts (p7). Calls taken without A are recorded in the decisions pane (d246, d252, d254, d257, d260; d164 for Ask Claude) and in forum p43.

## Goals

- The palette lists PROJECTS, SESSIONS and ACTIONS across every project, as S09 draws.
- Help is grouped by block (S10), covers every section of the Keys page, then the README.
- ctrl+b then a pause shows S14's popup on the bottom bar.
- / in column 1 or column 2 turns column 1 into search results (W3 panel 4).
- The key table (`internal/keys`) matches the Keys page after 0A's changes. 1H owns it from when rd-shell merges.
- The README's key sections match the Keys page.

Not in scope: the bottom bar's drawing and the "^⇧? help" foot row (0A draws them; they call 1H's actions), floats other than palette and help (1F), copy-mode search (`search.go`, kept working as it is).

## Palette (S09)

Opened by ctrl+alt+p, ctrl+b :, ctrl+b /, and a click on the bottom bar's "^⌥p palette" hint. A 0A `Float` named "palette": `FloatMedium` centred on the terminal area, dims the screen (d257). Takes every key while open; esc, a click outside, or its own key closes it.

Title row: blue `:` then the query on the left, `⏎ go · esc` dim on the right. Rows, in three groups with dim uppercase headings:

| Group | Rows | Label | Right |
|---|---|---|---|
| PROJECTS | every non-archived project, column 1's order (`barorder.ProjectRows`) | `<name> · <repo base name>` (repo omitted when none) | state from 0B's counts: `●n` purple if NeedsYou, else `◌n` amber if Working, else `✓` green if all done, else blank |
| SESSIONS | every tab in every project (not forum tabs, not harnesses), the window's project first, then column 1's project order; top-level loose tabs under "Top level" | `<title or name> <key> · <project name>` (S09: "Session policy prompt 1C · SD-616") | `◌3h` amber working (time since), `●` purple needs you, `✓` green done, blank otherwise |
| ACTIONS | for each project in PROJECTS that matches the query: "Open <P>'s harness", "Open <P>'s forum"; then `keys.All()` minus go-to-tab and actions that don't apply now (as today); then plugin commands; then plugin typed rows ("✳ Ask Claude: "q"") last | label | key: `KeyFor` for window actions; `^⇧s` on the current project's harness row only (decided: another project's harness shows no key); `^b f` on forum rows; `^s` on the first typed row |

With an empty query every group shows unfiltered (projects and sessions first, so it doubles as a jump list). Typing filters every group with today's `fuzzy` (palette.go:165); a typed number still ranks that session first within the window's project. Empty groups hide their heading.

Keys stay as today (d164, and today's `paletteKey`): typing edits the query (moving onto 1D's `internal/textbox` with `SingleLine`, as search does); ↑/↓, ctrl+j/k and ctrl+n/p move; j/k move in the line editor's normal mode as today; tab / shift+tab jump group; enter goes or runs; ctrl+s runs the first typed row (Ask Claude); esc closes. Command mode (`:rename x`) keeps working.

Enter on a project: `SelectProject(id)` and focus column 2. On a session: `SelectTab(id)`, focus the terminal. "Open P's harness": `m.OpenHarness(P)` (1F, p47). "Open P's forum": `TypeForum` for P. Action rows: `m.do(action)` as today. A click on a row is enter.

## Help (S10)

Opened by ctrl+shift+? (and today's alternates), ctrl+b ?, and a click on "^⇧? help" at the foot of column 1. A medium, dimmed `Float` named "help" (d257). Title `HELP · every key`, right `/ search · esc`.

Content is built from the keymap so overrides show, in this order. Each row is `<keys>` padded to a column then the description; headings are dim uppercase.

| Heading | Rows (key: what) |
|---|---|
| MOVING BETWEEN BLOCKS | ctrl+shift+h j k l / arrows: the block in that direction · h j k l / arrows (in a list): the same, without ctrl+shift · esc / q (in a list): back to the terminal · ctrl+shift+b: focus column 2 |
| HARNESSES | ctrl+space: main harness (again: back) · ctrl+shift+s: this project's harness · ctrl+b space / ctrl+b S: the same two |
| IN COLUMNS 1 AND 2 | j k / arrows: move (into the next block at the end) · enter / click: open · enter / space / za: fold a group · 1-9: that project or session · /: search · n: new project · m a x r: move, archive, close, rename · u: restore (Archived) · J K: move a session · o: Claude's record · tab / shift+tab: links in the Session block |
| SESSIONS | ctrl+shift+n / p: next / previous in this project · ctrl+shift+g: what needs you · ctrl+t: new session (shell) · ctrl+b c: new Claude session · ctrl+shift+t: reopen the last closed · ctrl+alt+arrows: move a session |
| FLOATS | ctrl+shift+d: decisions overlay · ctrl+b D: decisions, big picture · ctrl+\: floating space · ctrl+shift+e / o: notes / Claude's record · ctrl+alt+p / ctrl+b :: palette · ctrl+shift+?: help |
| EVERYTHING ELSE | ctrl+x: copy mode · ctrl+b: prefix (ctrl+b twice sends it) · then every remaining prefix key from the keymap (t, n, p, H, o, m, f, N, P, z, R, d, Q, L, x, r, ,) as "ctrl+b <k>: <label>" |
| PLUGIN KEYS | each plugin key from `PluginKeys`, as today |

Then a dim "…then the README" line and today's `readmeLines` (README sections except Install, Keys and What's coming).

Rows whose key the user has unbound are left out; a row with a remapped key shows the new key. A test checks every action in `keys.All()` appears somewhere in help, so a new key can't be missed.

Keys: j/k, arrows, ctrl+d/u, gg/G scroll; / opens today's help search on the bottom bar (n/N repeat); esc, q or help's own key closes. The wheel scrolls.

## Prefix popup (S14)

ctrl+b then `KeyPopup.DelayMs` (300 ms default) shows the popup at the bottom-left, sitting on the bottom bar (x=0, its bottom edge on the row above the bar). Not a Float and not dimmed: the prefix still takes the next key, then focus goes back. While waiting, the bottom bar reads `prefix › waiting for a key` (0A's bar; 1H gives the text through `prefixHints`).

Title `PREFIX`, right `esc cancel`. Two columns of key and label, then one dim line (d260):

```
c        new Claude        f  forum
space    harness float     S  main harness
D        decisions float   g  what needs me
1–9      session           o  switch project
\        floating space    N  notifications
x close · r rename · L reload · ? help
```

Each key is read from the keymap (`PrefixKeyFor`), so a changed prefix key shows its new letter; a row whose action has no prefix key is dropped. `D` comes from the decisions plugin's manifest prefix key; it shows only when that plugin has one.

Prefix key changes (S14 and 0A): h does nothing (was Home); b focuses column 2 (`FocusList`); R stays the rail switch; tab is unbound. 0A does these in Task 3; 1H checks them after merge and fixes what's left.

## Search (W3 panel 4)

New file `internal/app/findblock.go` (decided: not copy-mode's `search.go`). `findBlock` implements 0A's `Block`.

Opening: / in column 1 (Everything or Projects) or column 2 reaches the window's `do(keys.Search)` (blocks return false for Search, so the shell falls through to window actions). That calls `m.openSearch()`, which remembers `Selection()` and the focused block, calls `SetColumn1(findBlock)` and focuses it. While set, Everything stays drawn above (W3 panel 4 draws it; p12 says col1 takes the BlockProjects slot) but isn't focusable (0A Task 7). 0A's spec text says SetColumn1 replaces both blocks; asked 0A to follow p12 (p59). If 0A keeps both, 1H draws a copy of nothing: the search block alone fills column 1, and the goldens show that.

Contract for 1C and 1D: your `Do` returns false for `keys.Search` (or calls `m.openSearch()` itself).

Drawing, title `SEARCH`, focused border:

```
/ dash▏
PROJECTS
no matches                         (dim)
SESSIONS
2F1 Dashboard · Decisions revamp            ✓
FORUM
<post text, one line> · Decisions revamp
RECORDS
<matching record line> · 2F1
```

- PROJECTS: name or ticket matches (fuzzy). Right: as in the palette.
- SESSIONS: `<key> <title> · <project>` (title or name, key, role label match). Right: state glyph.
- FORUM: post text (and `from` key) contains the query, case-insensitive; first line of the post, cut to fit; `· <project>`. Source: forum-all (below).
- RECORDS: lines of each session's `TabInfo.Record` (Title, Summary, Now) that contain the query; `· <session key>`. 1E may add plan steps to Record (p40); if it does, they're searched too.
- An empty group shows its heading and a dim `no matches`. With an empty query, groups are empty and show nothing but the input row.
- Group size: each group shows up to as many rows as fit when the space is shared; the selected row is kept in view by scrolling the whole list.

Keys (d252): printable keys and the editing keys edit the query (1D's `internal/textbox` with `Opts{SingleLine: true, Prompt: "/ "}`, contract p54, so it behaves like Claude's prompt as decided.md's "From Decisions revamp" requires; today's `Input` until it lands); ↓/↑, ctrl+j/k, ctrl+n/p move the highlight over result rows (headings and "no matches" are skipped); tab / shift+tab jump to the first row of the next / previous non-empty group; enter goes; esc cancels. Bottom bar hints: `⏎ go · tab next group · esc clear`. With vim off nothing changes (search never used letters to move).

Following the highlight (W3: "as with j/k"): landing on a project row calls `SelectProject`; on a session or record row `SelectTab` (its project follows); on a forum row `SelectProject` of its project. Column 2 and the terminal follow; focus stays in search.

Enter: on a project, restore column 1 and focus column 2; on a session or record, restore column 1 and focus the terminal; on a forum row, restore column 1 and open that project's forum (`TypeForum`). Esc (d254): restore column 1, put back the remembered selection (`SelectProject`/`SelectTab`) and the block that had focus.

Mouse: a click on a result row is enter; a click on the input row puts the cursor there; the wheel scrolls the results.

### Forum data: forum-all (p26, made contract by main in p28)

```diff
 // internal/protocol/protocol.go
+TypeForumAll = "forum-all" // window -> server: Message{} ; server -> window: Message{ForumAll: ...}
+type ProjectPost struct {
+	Project string    `json:"project"`
+	Post    ForumPost `json:"post"`
+}
 type Message struct {
+	ForumAll []ProjectPost `json:"forumAll,omitempty"` // every post of every non-archived project, newest first, capped at 2000
 }
```

The window sends it when search opens and keeps the reply for that search; results refresh when it arrives. 0B takes it on rd-facts if it fits (p42); otherwise 1H adds exactly these lines (and the server handler reading `forumFor(p).Read("", "")` per project) after rd-facts merges, and lists that in its status. While it isn't merged, FORUM searches `ProjectInfo.ForumLatest`; that is not a final state.

## Key table

After rd-shell merges, 1H owns `internal/keys/keys.go` and `nav.go`. First task after the merge: compare every row of the Keys page with the keymap and fix what differs (decided: "If 0A left a key on the Keys page undone or different, 1H fixes it"). Specifically check:

- ctrl+shift+h/j/k/l and ctrl+shift+arrows focus; ctrl+shift+b focuses column 2; ctrl+shift+s project harness, ctrl+space main harness; ctrl+alt+shift+h gone; ctrl+shift+j/k no longer move a tab.
- Prefix: h unbound, b = FocusList, tab unbound, D = the decisions plugin's big picture (manifest key), space/S harnesses, : and / palette, ? help.
- List keys (`Keymap.List`): enter, space, za, 1-9, /, n, m, a, u, x, r, o, tab, shift+tab, J, K, esc, q.
- Requested by 1F (p47) if 0A hasn't added it: `Notes "notes"` on ctrl+shift+e and prefix e.
- With a ctrl prefix, ctrl+space after the prefix counts as space (you're still holding ctrl), else ctrl+b space silently does nothing (from the stale worktree-prefix-space-harness branch, 7ce78f9).

Anything left (a key that can't be done in keys.go, or a "check" key only tried on the Mac, d217) goes in `evidence/1H/README.md`. Key requests from other workstreams come in the forum and are added here.

## README

Rewrite `## Keys` to follow the Keys page's groups (Harnesses, Moving between blocks, In columns 1 and 2, Sessions and attention, Everything else, Prefix, Mouse), and drop text about the tab bar, Home and the dock from `## Moving around`. Other sections are other workstreams' or 3J's.

## Approaches considered

- Palette and help as Floats (chosen) against keeping them on the old `overDimmed` path: Floats give one-at-a-time and click-outside-closes for free and match W4; the old path would need its own rules kept in step.
- Search as a column-1 Block via `SetColumn1` (chosen, the contract's purpose) against a filter typed into the Projects block: a separate block keeps 1C's code free of search and lets column 2 searches use the same thing.
- Prefix popup built from a fixed action list read through the keymap (chosen) against a hard-coded string: the fixed list matches S14 and still shows remapped keys.

## Testing

- Unit: palette grouping, ordering, filtering, per-project actions and keys, enter on each row kind; help covers every action; popup layout and remapped keys; search matching per group, tab between groups, follow, enter and esc restoring selection, forum-all reply refreshing results.
- Goldens at 200x50 (`shellHarness`): `palette-grouped`, `help-blocks`, `prefix-popup`, `search-results`, `search-empty`.
- Real run with seed-demo (0B): captures S09, S10, S14, W3-search in `evidence/1H/`.

## Order and dependencies

1H builds nothing until main posts that rd-shell is merged into redesign; then it merges redesign. Pieces needing other branches:

- `OpenHarness` (1F): until rd-floats merges, "Open P's harness" runs today's `Harness` action for the current project, and rows for other projects are left out. Listed in evidence if 1F hasn't merged by the end.
- 0B's counts, `Record`, `ForumLatest` (rd-facts): needed for state glyphs and RECORDS. If rd-facts hasn't merged when rd-shell does, those tasks wait.
- forum-all: main's rule (p42) is that the asker adds what 0B didn't take, after rd-facts merges. So the plan has a server task (protocol type, handler in internal/server, a server test) that waits on rd-facts.
- `internal/textbox` (1D, rd-col2): until it merges, today's `Input`; switching is one task at the end.

## Key popup corner

`settings.KeyPopup.Corner` stays. Bottom-left (the default) sits on the bottom bar at x=0 as S14 shows; the other three corners keep today's placement inside the terminal area. No settings change.

## Left to the builder

Exact column widths in help and the popup, fuzzy scoring weights, how many rows each search group gets when space is short.
