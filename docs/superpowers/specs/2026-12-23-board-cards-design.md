# Open a card, and edit it without losing anything

This document outlines how the board goes from a list of titles to cards that can be opened, read and edited properly. It follows the brief `board.md` in InOut's project folder, which is the approval for it.

## What the user sees

**Open a card.** Enter or a click on a card opens it over the board, in the same tab: the title, its column, who's on it, where it came from, and the whole of its notes laid out to read. Esc goes back to the same place on the board.

```
 b4  Restart keeps every tab                                              esc ×
  TODO   IN PROGRESS   DONE    ◌ main is on it, working
 Garden app · added by you 2d ago · moved 5h ago · edited 3h ago
────────────────────────────────────────────────────────────────────────────────
 WHAT HAPPENS NOW
 A tab whose program was lost comes back empty.
```

- A click on another column moves the card there. The keys that worked on the board work here too: `H`/`L` move it, `m` to another project, `s` sends it to the main agent, `t` takes it, `d` deletes it, `e` edits it.
- Left and right open the card before and after in that column, so a column can be read through without going back.

**Edit it.** `e` opens the title and the notes as one page. Enter in the title saves, in the notes it's a new line. `tab` goes between them, and so do up and down at the edge. A click puts the cursor there.

**Nothing typed is lost.**

| What happens | What the board does |
|---|---|
| Esc in an edit | Saves it |
| Esc in a new card | Keeps it as a draft. `a` goes on with it |
| The tab, InOut or the Mac stops | What was typed is on disk within half a second, and the card says `✎`. `e` (or `a` for a new card) goes on with it |
| An agent adds to the notes meanwhile | Both are kept: its lines go under the user's |
| An agent rewrites the same notes meanwhile | Its version is put under the user's in the editor, to keep what's wanted of each |
| The card is deleted meanwhile | What was typed becomes a new card's |
| The card is moved to another project meanwhile | What was typed goes with it |
| There are several drafts of new cards | All are kept. The foot says how many, and `a` goes on with the first |
| An add isn't answered in time | It stays in the editor, and saving again adds it only if it isn't on the board |
| `ctrl+c` | Asks, then throws it away. The only thing that does |

**At a glance.** A card with notes has `≡` after its age. One in progress whose agent is working now has `◌` before its name, and `●` when that agent needs the user, as column 1 has them. What's under the pointer lights up.

## What others do

| Product | Taken | Left out |
|---|---|---|
| [Linear's peek](https://linear.app/docs/peek) | Looking at an issue without losing the list, and the same key to leave | Opening it at the side: a tab at 80 columns has no room for both |
| [Trello's badges](https://community.atlassian.com/t5/Trello-questions/What-Shows-on-the-Front-of-Trello-Cards/qaq-p/2797087) | A small mark for "there's a description", not the text itself | Every other badge. People ask for ways to hide them |
| [GitHub Projects](https://docs.github.com/en/get-started/accessibility/keyboard-shortcuts) | One key opens the selected card | A separate mode for moving cards |
| [kanban-tui](https://docs.rs/crate/kanban-tui/latest/source/README.md) and [taskell](https://hackage.haskell.org/package/taskell) | Enter for the detail and `e` to edit, and taskell's sign for a description | Tabs inside a card, and going to an outside editor for the notes |

Also left out: priorities, labels, due dates, estimates and comments.

## How it works

| Part | What it does |
|---|---|
| `internal/reader` | The page something opens on. The forum uses it for a post, so the two feel the same. |
| `internal/boardview/page.go` | A card on that page, and what its keys and clicks do. |
| `internal/boardview/edit.go` | The editor: two of the window's own text boxes. The notes editor was looked at first. It's made for two files that save as they're typed, and half a title shouldn't reach an agent, so the box fits better. |
| `internal/boardview/drafts.go` | What's typed, one file a card in `board-drafts` in the state folder. |
| `board-update` | Takes `was`, the title and notes the edit started from, and refuses when the card has others by then. |
| `board-lanes` | Says which of the keys on cards in progress are working or need the user. |
| `internal/board` | Reads `board.json` again only when the file has changed. The view leaves a read that says the same as the last, and draws again only for something that shows. |

`board.json` is unchanged.
