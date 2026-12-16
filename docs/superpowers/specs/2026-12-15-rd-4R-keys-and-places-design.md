# Keys and moving around (4R): design

This document covers round two's changes to InOut's keys: stepping through every tab and project, one prefix menu with every key in it, and hints in the bottom bar only. It comes from A's notes of 16 Dec (numbers 1, 2, 3, 5, 6, 8, 13, 14 and 16) and follows `docs/design-guidelines.md`. A is away, so the calls here are Claude's and are in the decisions pane for A to overrule.

Line references are to `rd-integration` at 73bdbf9.

## What A gets

- `ctrl+shift+n` and `ctrl+shift+p` go through everything in column 2: the project's harness, forum, board, notes, then its sessions, and round again.
- `cmd+ctrl+shift+n` and `p` go through column 1: Everything, the main harness, Top level, then each project. Prefix `J` and `K` do the same.
- `ctrl+shift+s`, `ctrl+shift+e` and prefix `S`, `e`, `f` and `B` go to the project's harness, notes, forum and board in the main area. The same key again goes back.
- Another project's harness takes A to that project and shows it there.
- Prefix `space` is the main harness.
- The prefix menu shows every key that works after the prefix, under Global, Project, Session, View and Plugins.
- `cmd+k` opens the palette, as well as `ctrl+alt+p`.
- Hints for what's selected are only in the bottom bar.

Not in scope: the two floats (4Q), what's in the Session block (4S), side views (4T), decisions and notifications in the global float (5U).

## Approaches

**Going to a fixed row.** (a) Show the tab in the main area as any session is, with `SelectTab`. (b) Give the main area its own view for fixed rows. I picked (a). A harness, forum and board are already ordinary tabs, and `inout goto` already shows a harness there, so only client code has to change. With (b) there would be two versions of the same thing, which guideline 4 rules out.

**A forum, board or notes that isn't open yet.** (a) Ask for it and keep the current tab on screen until it's there. (b) Open all three whenever A enters a project. (c) Show "Opening the forum..." in between. I picked (a): nothing flashes, and (b) runs three more programs for every project A passes through. The highlight in column 2 moves at once, so the key press is seen to work. I'll measure the wait in the real run. If it's over 150 ms, the fixed tabs get opened in the background once A has been in a project for a second.

**Hints for the forum, board and notes.** They're programs in a tab, so the bar can't know what they're doing. (a) Fixed hints by kind of tab. (b) The program tells InOut its hints when they change. I picked (b), because with (a) the bar would offer `a add` while A is typing a card.

## Going to places (`places.go`, new)

`GoToFixed(project, which string) tea.Cmd`, where `which` is "harness", "forum", "board" or "notes":

| Project | which | What happens |
|---|---|---|
| set | any | Column 2 lists that project, the main area shows the tab, the terminal has the keys, an open float closes |
| "" | harness | The main harness in the main area. Column 1 marks its row, column 2 lists Top level |
| "" | notes | Top level's notes |
| "" | forum, board | Stays put: "The top level has no forum" (or board) |

- A tab that's already open shows at once. Otherwise InOut asks the server for it with `Stay`, so the answer has the tab's id and the window doesn't move. InOut goes there only if A hasn't gone elsewhere since.
- The main harness is always asked for (`TypeHarness`), as the server may start it fresh after it's been idle.
- A project with no harness stays put: "<project> has no harness". Today that opens the main one instead.

**The same key again goes back.** The window keeps a list of the places A left by one of these keys: scope, project, tab and which block had the keys.

- `S` from a session goes to the harness, and `S` again to the session.
- `S` then `f` then `f` goes back to the harness, and `S` then goes back to the session.
- `S`, `f`, `S` goes to the harness, not further in, so two keys never go back and forth forever.
- The list is emptied when A goes anywhere another way.
- With nothing to go back to (A stepped onto the harness), the key goes to the session that project last had open, else its first. With no sessions it stays put.
- A place that has closed since is skipped.

**Harness rows.** Enter, a click and a number on any harness row show it in the main area, and so does moving onto it with j/k, as for any other row. Keys and toasts for the main harness still bring the float, which is 4Q's. So a row goes there, and the main harness's key brings it over.

| Opens a harness today | Now |
|---|---|
| ctrl+shift+s, prefix | `GoToFixed(project, "harness")`, or back |
| Column 2's row, column 1's row and number 1, the rail, Everything's rows | `GoToFixed` |
| Palette "Open X's harness" | `GoToFixed`. "Open X's board" and "notes" are added beside forum |
| A project just made | `GoToFixed` (today a float opens over the same tab) |
| Toast, ctrl+shift+g, notification for a project's harness | Already the main area |
| ctrl+space, start-up, toast for the main harness | Left to 4Q |

**Closing.** Close, rename and move on a fixed tab do nothing but say so ("The forum is always there"). Today prefix `x` would offer to end the harness.

## Stepping

**Column 2.** Next and previous use the rows column 2 draws, top to bottom, less headings, what's folded, and the global float's row at Top level (it opens a float, so there's nothing to show). They wrap.

- The place to step from is the open tab, or the fixed row being waited for, so pressing next twice quickly doesn't stop at the forum.
- A harness row with no tab is stepped over.
- With Everything picked it steps through Everything's lists, as that's what's drawn.
- `barorder.Rows` stays as it is, for numbers 1-9, plugins and the server. The walk list is separate (`listBlock.stops`).

**Column 1.** `NextPlace` and `PrevPlace` use the rows column 1 draws, less headings, what's folded and Archived: Everything, main harness, Top level, each project. They wrap. A project inside a folded repo is stepped from as if at that repo's heading. Focus stays in the block it was in, so A can step and go on typing. An open float closes.

## Keys

- `TopHarness` is prefix `space`, `Harness` is prefix `S`. Direct keys don't change.
- New: `NextPlace` (`ctrl+shift+super+n`, `J`), `PrevPlace` (`ctrl+shift+super+p`, `K`), `Board` (`B`), prefix `u` for reopen, `R` for the record, and arrows for moving between blocks. `SideView` (`v`) and `ClearAgentNotes` (`X`) are written by 4T and 4S.
- `Palette` gains `super+k` after `ctrl+alt+p`, so the palette and help show `ctrl+alt+p` first and `cmd+k` beside it.
- Modifiers in settings and manifests work in any order: names are put in the decoder's order (ctrl, alt, shift, meta, hyper, super) before they're compared. `cmd` is accepted for `super`.
- `shortKey` draws super as `⌘`.

## The prefix menu

One table in `internal/keys` has every prefix key, its group and a short label of at most 16 characters. Both the menu and the keymap are built from it, so neither can have a key the other lacks. `Keymap.Menu()` returns the groups.

```
 GLOBAL                  SESSION                  VIEW
 space  main harness     n p    next, previous    b      column 2
 |      global float     1-9    go to session     arrows focus a block
 N      notifications    t      new shell         [      copy mode
 D      decisions        c      new Claude        z      zoom
 g      what needs me    x      close
 : /    palette          r      rename            PLUGINS
 J K    step projects    m      move to project   T      reset the count
 o      switch project   < >    move up, down
 ?      help             L      reload
 ,      settings         H      closed tabs
 d      detach           u      reopen closed
 Q      quit             R      record
                         v      side view
 PROJECT                 X      clear notes
 S      project harness  P      pins
 f      forum            l      links
 B      board            C      Claude's summary
 e      notes            E      add a note
 \      project float    a      ask a question
 O      all notes        A      asks

 ctrl+b again, or a direct key, goes to the program
```

- The groups fill columns in order, and the menu is as short as the width allows. So they sit side by side at 200x50, and share columns at 100x30.
- When even that doesn't fit, rows are cut from the end and the last line says `? has every key`.
- A plugin's key goes in the group its manifest names (`Global`, `Project`, `Session`, `View`). A built-in's goes in Session if it names none, and anyone else's in Plugins. The old names `Tabs` and `Claude` still load, and mean Session for a built-in.
- The decisions plugin's `D` needs `group = "Global"` in its manifest, which is 5U's. Until then it shows under Plugins.

## Hints

**The bar covers every state.** Pins, closed tabs, the project picker, plugin lists, plugin questions, settings and yes/no questions show the wrong hints today (whatever had focus before). Each gets its own. Every hint can be clicked, including in those pop-ups and in floats.

```go
type Hint struct {
	Key, Label string
	Action     keys.Action // run as today
	Press      string      // or: the key to press, as if A typed it
}
```

**What goes first when there isn't room:** plugin badges, then the app's name, then hints from the right, except the last one, which is always the way out (`esc`). So each block lists its hints with the most useful first and `esc` last. Today the line is cut at the right, which loses `esc` first. The hand-shortened lists in `listblock.go` go.

**What comes out of the blocks:** everything marked "remove" in the research table, including the titles' `⏎ open` and `n new`. `n`, and `x` in the Session block, are added to the bar, as it lacks them. 4Q, 4S and 5U take out the ones in their own files.

**What stays:** a key beside the thing it opens from anywhere (the harness rows, Forum, Board and Notes rows, `^⇧g what needs you`, the decisions and notifications rows, `^t new`), the help key at column 1's foot, and the choices of an offered file or a plugin's question, as there the keys are the content. Each is read from the keymap, never typed in.

**Programs in a tab.** The forum and board views send their hints with a new call, `tab-hints`, when they change. The server puts them in `TabInfo.Hints` and the bar shows them while that tab has the keys, in the main area or a float. A click sends the key to the program. 4Q can use the same call for the notes view.

```go
type TabHint struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Press string `json:"press,omitempty"` // the key a click sends, "" for none
}
```

In the main area they come before the terminal's own hints (prefix, palette, help).

## Tests

- Every key in `Keymap.PrefixKeys()`, with every built-in plugin on, is in the menu. A key added without a menu entry fails it.
- No block or pop-up draws a hint of the selected row: for every block, pop-up and float of ours, none of the hints the bar shows for it appears in what it draws.
- The menu fits 100x30 and 200x50 with every built-in on (goldens).
- A step through a whole project, with the forum, board and notes not open yet, and through column 1 with a folded repo.
- The going-back cases listed above.
- Modifiers in any order, for settings and manifests.
- A forum draft and a half-typed card survive going from the project float to the main area and back (needs 4Q).

## Evidence

Captures at 200x50 and 100x30 of the menu, with main's old menu beside it, and a capture per step of a project and of column 1. `cmd` keys are tried as the bytes a terminal sends, since tmux can't press cmd. What iTerm and Warp really send is for A to check, with the steps in the README.
