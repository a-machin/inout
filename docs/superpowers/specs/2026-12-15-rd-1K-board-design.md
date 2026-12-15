# 1K Project board: design

This is the design for the project board: every InOut project gets a board of cards in three columns (todo, in progress, done) that A and the project's Claude sessions both keep, and A can hand any card to the project's main agent. A asked for it on 15 Dec; it isn't on the canvas, so the look borrows from S04 (the forum) and the rest of the redesign.

A's words, nearly as said: a todo list for each InOut project, living like the forum does. A kanban-style board where A adds ideas, tasks and so on. Agents can add to it and search it. A card can be sent to the main agent to act on. For now a simple three-column list. InOut gives Claude instructions on keeping the cards up to date.

It works when, in a real run: A adds a card from the board, a Claude session adds one and moves its own card with MCP tools, `/` finds a card by a word in it, and sending a card to the main agent puts a prompt in the main agent's tab and moves the card to in progress.

## Non-goals

- No board at the top level (only projects have one).
- No labels, due dates, priorities or more columns.
- No toast or purple when a card changes. Nothing on the board needs A, so nothing on it is purple.
- The board's cards in 1H's global `/` search. Separate work and not in scope.

## Approaches

**Where the board lives.**

1. A program in a per-project tab, the way the forum is (`inout board <project>`, a tab of kind `board`, opened by nobody, one per project). Copies the forum's shape end to end: server holds the file, the program polls it over the socket, the window only opens the tab. Picked.
2. A window-drawn view (a 0A float or block drawn by `internal/app`). It would get clicks and drag for free, but it puts a lot of new drawing in the window that 0A, 1D and 1F are all changing today, and the board would be the only project view that isn't a tab. Not picked.
3. Inside the forum program as a second page. Fewer tabs, but it tangles two things 1D is restyling and makes the column 2 row open half of a program. Not picked.

**How cards are stored.**

1. One `board.json` per project, written whole with `store.WriteFile` (temp file then rename) under a lock in the server, which is the only writer, as with the forum. Picked: cards change in place (moved, edited, deleted), which a whole file handles plainly, and a crash leaves either the old file or the new one.
2. An append-only log of changes (`board.jsonl`, add/move/edit lines replayed on read), like the forum. Gives a history for free, but every read replays it and a delete is a tombstone line. Not picked; nothing asks for the history.

**Where the store's code goes.** The brief allows `internal/work`. I've put it in a new package, `internal/board`, so it can be built and tested now without touching 0B's packages, and so the program (`internal/boardview`) and the server share it without the program importing all of `work`. Claude's call.

## A card

```go
// internal/board
type Card struct {
	ID     string `json:"id"`              // "b1", "b2", ... per project, never reused
	Title  string `json:"title"`           // one line
	Notes  string `json:"notes,omitempty"` // a few lines
	Column string `json:"column"`          // "todo", "doing", "done"
	By     From   `json:"by"`              // who added it: {Tab, Key, Title}; A is Key "A", no Tab
	On     string `json:"on,omitempty"`    // key of who's on it ("1C1", "main", "A"), "" nobody
	Added  int64  `json:"added"`           // unix s
	Moved  int64  `json:"moved"`           // last column change, unix s (= Added at first)
	Edited int64  `json:"edited,omitempty"`
}
```

`From` is the same shape as the forum's (`tab`, `key`, `title`), declared in `internal/board` so the package doesn't import `work`. `Name()` follows the forum's rule: "A" only for A's own.

The file is `{"next": 13, "cards": [...]}`, so a deleted card's id is never given out again and the forum and prompts can name `b12` safely.

## The store

```go
func Open(projectDir string) (*Board, error)          // board.json; missing file = empty board
func (b *Board) Add(c Card, now time.Time) (Card, error) // id, Added, Moved; column defaults to todo
func (b *Board) Update(id string, ch Change, now time.Time) (Card, error)
func (b *Board) Delete(id string) error
func (b *Board) List(search, column string) ([]Card, error)
func (b *Board) Counts() (todo, doing, done int)
type Change struct { Column, Title, Notes, On *string }  // nil = leave as is
```

- Title is required and is cut to one line (new lines become spaces), at most 200 characters. Notes at most 2000.
- Column must be todo, doing or done. Anything else is refused, as the forum refuses an unknown kind.
- Moving to todo clears On. Moving to doing with nobody on it puts the mover on it (the server passes the caller's key).
- `List` gives cards in column order (todo, doing, done), and within a column: todo and doing oldest added first (a queue), done newest moved first, so the latest finished work stays at the top and old done cards sink.
- Search matches a word, case ignored, in the id, title, notes, `By` key and `On`. Several words must all match.
- A mutex per Board. The server keeps one `*Board` per project, as it does `*Forum`, so two sessions adding at once both land.

## Done cards

Done cards are never dropped or archived. The done column shows newest first and scrolls, so old ones are out of view without being lost. A can delete. Claude's call; a "clear done" key can come later if the column gets long.

## The server and protocol (after rd-facts merges)

Ops, as `TypeCall`s like the forum's, caller = the calling tab:

| Op | Args | Who | Does |
|---|---|---|---|
| `board-add` | title, notes, column | any tab in a project; the board tab adds as A | adds, answers the card |
| `board-list` | search, column | any tab in a project | the cards |
| `board-update` | id, column, title, notes, take | any tab in a project; board tab as A | answers the card |
| `board-delete` | id | the board tab only | removes it |
| `board-send` | id | the board tab only | sends the card to the main agent (below) |

After any change the server resends `tabs`, so the counts on the row follow.

```diff
 // internal/protocol/protocol.go
+TypeBoard = "board" // window -> server, Message{Project}: go to that project's board tab, opening it if needed
 type ProjectInfo struct {
 	...
+	BoardTodo  int `json:"boardTodo,omitempty"`
+	BoardDoing int `json:"boardDoing,omitempty"`
 }
```

The board tab: `Kind "board"`, name "Board", `[bin, "board", project]`, opened by nobody in the project folder with the theme colours in its env (as `asForum`). One per project (`ensureBoardTab`). Unlike the forum it isn't opened on the first card; it opens when A goes to it. Everywhere the server treats the forum tab specially, the board tab gets the same: restored and reloaded as the board program rather than a shell (`restore.go`, `reload.go`), kept off the recently closed list (`closed.go`), and refused when a session tries to move it to another project (`harnesscalls.go`). All of those are in `internal/server`, which the brief lets me change for the board.

## The MCP tools

Shaped like `forum_post` / `forum_read`:

```go
boardAddArgs struct {
	Title  string `json:"title" jsonschema:"one line saying what it is"`
	Notes  string `json:"notes,omitempty" jsonschema:"a few lines of detail"`
	Column string `json:"column,omitempty" jsonschema:"todo (default), doing or done"`
}
boardListArgs struct {
	Search string `json:"search,omitempty" jsonschema:"only cards with all these words in them"`
	Column string `json:"column,omitempty" jsonschema:"todo, doing or done"`
}
boardUpdateArgs struct {
	ID     string `json:"id" jsonschema:"the card's id, such as b12"`
	Column string `json:"column,omitempty" jsonschema:"move it to todo, doing or done"`
	Title  string `json:"title,omitempty" jsonschema:"a new title"`
	Notes  string `json:"notes,omitempty" jsonschema:"new notes, in place of the old ones: include what should stay"`
	Take   bool   `json:"take,omitempty" jsonschema:"put yourself on it"`
}
```

- `board_add`: "Adds a card to this project's board, for an idea or task that isn't being done now, and gives its id."
- `board_list`: "This project's board cards, by column: all of them, those with a search word, or one column. On a big board, give a column or a search word."
- `board_update`: "Moves, edits or takes a card on this project's board."

Agents can't delete; A can, from the board. All three go into `plugin.BuiltinTools` so a plugin can't take the names.

The paragraph added to `instructions.go`, after the forum's:

> In a project, the board (board_add, board_list, board_update) holds cards in todo, doing and done. Add a card for an idea or task you found but aren't doing now, or something the user wants later. When you start one, move it to doing; when it's finished and checked, move it to done. Never move a card the user added (its "by" key is A) to done unless you did the work.

## Sending a card to the main agent

`s` on a card in the board. The server finds the project's main agent (`mainOf(project)`, the live tab with key `main`) and:

The prompt is only ever typed while main's Claude has finished its turn. Enter typed while it works could approve a permission prompt: its state goes back to working when one of its subagents finishes a tool, even with a prompt still up, and a prompt can show a moment before Claude reports it. Each refusal leaves the card where it is and has its own status line on the board:

- No tab with key `main` in the project: "No main agent is running in this project, so nothing was sent."
- The tab is there but Claude isn't running in it (exited, suspended, or the tab is a shell): "The main agent isn't running Claude right now, so nothing was sent." Typing into a shell and pressing enter would run the card as commands.
- Claude needs you (a prompt is up): "The main agent is waiting on you, so nothing was sent." Text and enter into a permission prompt could answer it.
- Claude has started (or been resumed, or come back after a reboot) and hasn't had a prompt since: "The main agent hasn't had a prompt since it started, so nothing was sent. Type to it first." A startup question could be up. A Claude A has just cleared with `/clear` counts as finished only if InOut's server saw it finish first: it stopped with nothing running in the background, and since then has had no prompt and nothing from a subagent. Otherwise work from before the clear could still be going and ask for permission at any moment, so it gets this refusal too. That includes a turn A interrupted, and any clear after a server restart until main has had a turn.
- A has cleared it within the last second: the card waits, the status line says "The main agent has just been cleared. It gets b12 in a moment.", and it goes when the second is up, because Claude may not be reading input yet. So does a card that was already waiting when A cleared it.
- A has half-typed something in its prompt (the forum's wake already tracks this as a draft, `internal/server/forum.go`): "You've started typing to the main agent, so nothing was sent." Otherwise enter would send A's half-message with the card.
- Claude is working: the card waits, and the status line says "The main agent is working. It gets b12 when it stops." The card stays in its column, its muted line reads "to main when it stops", and it's sent when main's turn ends, by the same checks. If A has half-typed something by then, it waits for the next time main stops. One card is sent each time main stops, the one that has waited longest first, and before any forum post that would wake main.
- Claude has finished: the prompt is typed into the main agent's tab with enter. The card moves to doing with On "main".

A waiting card stops waiting if it's deleted, moved to another column, or someone else goes on it. Editing it doesn't stop it: main gets the new text. Waiting cards are kept in the server's memory only. After a server restart the card is still in its column, no longer marked as waiting, and A can send it again.

Whether Claude has the terminal is read from the kernel at that moment, not from the holder's cached answer, so a Claude just suspended with ctrl+z never has the card typed into its shell.

The prompt, with the card's id so main can move it:

```
A sent you card b12 from the project board. It's now in doing, with you on it.

<title>
<notes, if any>

Act on it, and move it to done with board_update id b12 when it's finished and checked.
```

## The board program (`internal/boardview`)

A Bubble Tea program, as `internal/forumview`, polling `board-list` every second through a `Server` interface (faked in tests).

Look (at 120x30, purple nowhere):

```
 TODO 3                      IN PROGRESS 1                DONE 5
 ─────────────────────────── ──────────────────────────── ───────────────────────────
 b14 Retry on socket close   b9  Restyle forum header     b12 Board row contract
     A · 2h                      main · 10m                   1K1 · 3m
 b15 Tidy evidence README    
     1K1 · 5m                
 ─────────────────────────────────────────────────────────────────────────────────────
 a add · e edit · H/L move · s send to main · / search · d delete
```

- Three equal columns. Heading in muted with its count; the in-progress heading in the theme's working blue, done in its done green, todo in text.
- A card is its id (muted) and title (text), wrapped to the column, then a muted line: who's on it if anyone, else who added it, and how long since it last moved.
- The selected card has the theme's `selected` background. Only one column scrolls at a time, following the cursor.
- Bottom: a rule in the border colour, then the status line if any, else the hints line, else while typing the text box (`internal/textbox`).

Keys while the board has focus (the terminal block; the window's ctrl+shift+h/j/k/l still leaves, as for any program):

| Key | Does |
|---|---|
| j/k, down/up | next / previous card in the column |
| h/l, left/right | column left / right |
| g g / G | first / last card |
| a or n | new card in the current column: a text box, first line the title, the rest notes (shift+enter, alt+enter, ctrl+j for a new line), enter adds, esc cancels |
| e or enter | edit the card in the same box |
| H/L (shift+h/l) | move the card one column left / right |
| t | take it (A on it) / leave it; the status line says "You're on b2." or "You're off b2." |
| s | send to the main agent |
| / | search: a one-line box; cards that don't match fade out of every column as you type; enter keeps the filter and returns to the cards, esc clears it |
| d | delete; asks "delete b12? y/n" on the status line |

## Mouse

Main settled this (forum p103): the window passes mouse presses, motion and releases to a tab's program whenever the program has turned on mouse tracking, as terminal multiplexers do; shift+drag still starts the window's copy selection. 0A takes that if it fits, otherwise I add exactly that in `internal/app/mouse.go` / `selection.go` after rd-shell merges.

The board turns on mouse tracking (cell motion), so:

- A click on a card selects it (and its column). A click on a column's empty space selects that column.
- A double click on a card edits it.
- Pressing on a card and releasing over another column moves it there (drag). It's cheap once the program has the presses and releases, so it's in. While dragging, the target column's heading is drawn in the `selected` background.
- A click on a hint in the bottom line runs it (`a add`, `/ search`...).
- The wheel scrolls the column under the pointer.

## Column 2's Board row (1D draws it)

Under `# Forum`: `☐ Board` on the left; on the right `3 · 1` (todo · in progress) when there are any, `–` when the board has no cards in todo or doing. Never purple. Enter, a click, or j/k landing on it goes to the project's board tab: `SelectTab(board tab)` if there is one (the tab with `Kind == "board"` and that project), else send `TypeBoard{Project}`. r, m and x do nothing on it. The board tab is left out of the session list and out of tab numbers (`barorder.Rows`), as the forum is.

```diff
 // internal/app/listblock.go (1D)
-const ( rowText listRowKind = iota; rowHarness; rowForum; rowHeading; rowSession; rowNote )
+const ( rowText listRowKind = iota; rowHarness; rowForum; rowBoard; rowHeading; rowSession; rowNote )
 // project order: name, harness lines, counts, ✳ Harness, # Forum, ☐ Board, SESSIONS n, sessions
+// rowBoard: Left "☐ Board", Right fmt.Sprintf("%d · %d", BoardTodo, BoardDoing) or "–" when both 0, Tab = the board tab id or ""
```

## Keys from 1H

None. The board opens from its row; there's no window key for it. A palette action "Board" could come later.

## Who changes what

Now (new files only): `internal/board`, `internal/boardview`, `cmd/inout/main.go`'s `case "board"`.

After rd-facts and rd-shell merge, only the lines the board needs: `internal/protocol` (TypeBoard, two ProjectInfo fields), `internal/server` (a new `board.go` with the ops, board tab and send; the op registration; `projectInfos` counts; the `TypeBoard` case in `client.go`), `internal/mcp/server.go` (three tools), `internal/mcp/instructions.go` (one paragraph), `internal/plugin/catalogue.go` (three names), `internal/barorder` and `internal/app/bartree.go` (the Kind "forum" lines also cover "board", main's p103), and, if 0A doesn't take it, passing mouse events to programs that track the mouse in `internal/app/mouse.go`/`selection.go` (p103).

## Tests

- Store: add, ids continue after reopen and after a delete, move and who's on it, edit, delete, search (words, case, id), ordering, counts, concurrent adds from two goroutines keep every card, a missing file is an empty board, and a file that can't be read is an error and is never written over.
- Server: each op, the board tab only for delete and send, send with no main agent, with main needing you, and the typed prompt (a `cat > file` tab as main, as the forum's wake tests do), counts in `projectInfos`.
- MCP: the three tools reach the server with the right op and args (the fake socket in `server_test.go`).
- Program: keys and goldens for the board with cards in all three columns, empty, searching, adding, the delete question and a status line.

## Order of work

The program and the store are built now on rd-board from `redesign`. The protocol, server and MCP pieces wait until main says rd-facts and rd-shell are merged into `redesign`; then I merge `redesign` into rd-board and build against 0B's `ProjectInfo`. 1D adds `rowBoard` in its own file from the contract above; I don't edit `listblock.go`.

## Open Questions

- None open. Main gave me the `barorder` and `bartree.go` forum lines to cover the board too (p103).
