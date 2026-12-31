# The board is the repo's, with a lane for each project

This document outlines how the board tab goes from one project's cards to every project in the repo. It follows the brief `repo-board.md` in InOut's project folder, which settles the design. What's below is how it's built, and the choices the brief left open.

## What the user sees

One board for the repo, with TODO, IN PROGRESS and DONE across the top and a lane for each project under them. The repo's home is first, then whichever project's cards changed last. With a single project it looks as it does today, with no lane heading.

```
TODO 3                     IN PROGRESS 1              DONE 9
────────────────────────── ────────────────────────── ──────────────────────────
▾ InOut  2 todo, 1 doing, 6 done ───────────────────────────────────────────────
b1 Board per repo          b2 Main agent per repo     b9 Restart keeps tabs
   you · 2h                   main · 5m                  1K1 · 1d
b5 Record why a tab closed                            +5 more
   you · 4h

▸ Decisions inside the session  1 todo, 3 done ─────────────────────────────────
▾ Weekly improvements  no cards ────────────────────────────────────────────────
```

- Up and down go through the lane headings and the cards of the column. Left and right stay in the lane, going to its heading when it has nothing in that column.
- On a heading, `a` adds to that project. `z` or enter folds it, `z` on a card folds the card's lane. A click on the arrow folds too, and so does a double click on the heading.
- `m` moves the card to another project: a numbered list comes up at the bottom, picked with up/down and enter or a number. Dragging a card to another lane does the same.
- A long DONE would push the next lane off the screen, so a lane shows as many done cards as its longest other column has, and at least 3, then "+5 more". `D` shows them all.
- `v` shows archived projects that still have unfinished cards. The foot says how many cards that is.
- A search looks in every lane, folded ones and hidden done cards included, and leaves out lanes with no match.

## How it works

| Part | What it does |
|---|---|
| `internal/board` | `Board.MoveTo` puts a card on another board: both locks held, the new card written before the old is removed. `Card.Was` says where it came from. `Lane` and `Lanes` are the repo's board as the server answers it. |
| `internal/server/repoboard.go` | Works out the lanes, resolves which board a card or project name means, and keeps `boards.json` (folded lanes, and each project's last known repo). |
| `board-lanes`, `board-fold`, `board-move` | New ops, for the board tab only. |
| `board-list`, `board-add`, `board-update` | Take `project`, and a card id as `b1` or `<project>/b1`. `board-list` takes `repo: true`. |
| `boardview` | Each column is one list with lane headings in it, laid out so a lane starts on the same line in all three. |

A bare id always means the caller's own project. `inout/b1` works for any live project of the same repo, and an agent is refused any other.

**One board tab per repo.** The window finds a board by its project, and this work stays out of `internal/app`, so the one tab moves to whichever project it is opened from. The view then selects that project's lane. If a repo has more than one board tab (from before this, or because a project joined the repo), the extras close when the tabs are back after a restart, and whenever a board is opened.

**The Board row's count is the repo's.** `BoardTodo` and `BoardDoing` add up the repo's open projects, the same on each. The column itself, with its REPO heading, is `repo-main-agent`'s.

**A project's repo is remembered.** The server guesses it from a project's open tabs, so a project with none open would drop off the board. The board keeps the last one that was chosen or that a Claude session worked in, for its own use only. A shell passing through a repo isn't enough. Setting the project's repo back to InOut's guess forgets it.

## Choices the brief left open

- Lanes hold their order until nothing has been pressed for a minute, so a lane doesn't jump away as the user adds a card to it.
- A moved card loses who was on it, unless that's the user: `1B1` in one project is someone else in another.
- An agent acting on another project's board is shown as `<its project>/<its key>`, for the same reason.
- Reopening the board from the same project leaves the selection where it was, as the board is one thing at one point (design guideline 4). Opening it from another project moves the selection to that project's lane.
- Two windows can't have the board open in two projects of one repo: there is one tab, so the second takes it over.
- Agents can't move a card between projects. They weren't given it in the brief.
