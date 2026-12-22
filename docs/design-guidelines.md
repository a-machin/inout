# InOut design guidelines

The rules InOut's window follows, so that something new behaves like what's already there. They come from A's notes after first trying the redesign (16 Dec 2026). Where an older spec or canvas board says otherwise, this page is right. Check a change against the list at the end before calling it done.

## Where things live

1. **Everything belongs to one of three levels: global, a project, or a session.** Work out which before anything else, because it decides where the thing shows, which float it's in, which group its key is under and who can see it.

| Level | Examples | In the main area | In a float |
|---|---|---|---|
| Global | main harness, decisions, notifications, global shells | the main harness, from its row in column 1 | the global float, `ctrl+\|` |
| Project | the project's harness, forum, board, notes, project shells | its row in column 2 | the project float, `ctrl+\` |
| Session | Claude or shell session, its summary, its side view | its row in column 2 | not in a float |

2. **There are two floats, and they're the same thing with different contents.** Same frame, same size, tabs down the left side, permanent tabs first and then shells. Only one is open at a time: opening the other swaps it. Each one opens on the tab it was last on.
3. **A permanent tab is always there.** It can't be closed, it keeps its place, and it has its own key.
4. **A thing is one thing, however you look at it.** The forum in the project float and the forum in the main area are the same tab, at the same point, with the same half-typed text. Never build a second version for the other place.
5. **A project's things never show in the global float.** Going to another project's harness takes A to that project and shows it there.
6. **Content goes in a float or the session panel.** The session panel is where a session's terminal shows. A page that isn't a session, such as Changes, fills that panel and no more: the columns and the bottom bar stay, and next and previous still step through it. Nothing is a page over the whole window. Only these go anywhere else:
   - the columns, for lists to pick from and the Session block
   - the side view, beside a session
   - the bottom bar and toasts, for hints, counts and notices
   - small pop-ups, for picking or answering one thing, such as the palette, a rename, a move or a yes/no, and for looking a key up in help

   A float here is the project's or the global one (rule 2), or a view of one session, such as its timeline or record. Anything else to stay and read is a tab in a float or a page in the session panel.

## Size and frames

7. **A float never looks like a full screen app.** The window shows on all four sides, clearly enough to see where you are. Narrow windows can shrink the margin, because the content has to fit.
8. **Every float uses the one frame and the one size rule.** A plugin's content goes inside that frame and doesn't draw its own.

## Keys

9. **Going somewhere and bringing something over are different.** A project's keys (harness, notes, forum, board) go there, in the main area, and the same key again goes back to where A was. With the project float open, they change its tab instead. The global keys (main harness, decisions, notifications) bring the global float over what A is doing, on that tab. If the float is already open on another tab, the key changes tab.
10. **The key that opens a float, or the tab it's showing, closes it.** esc closes it too, unless the tab is running a program that uses esc itself, such as Claude or a shell. Then esc goes to the program.
11. **Everything that opens can be closed from the keyboard**, whether it was opened by a key or a click. Closing puts the keys back where they were.
12. **Next and previous move through what you can see, in the order it's drawn**, skipping only headings and folded groups. `ctrl+shift+n/p` is the list you're in: column 2, or the open float's tabs. With cmd as well, it's column 1: Everything, the main harness, Top level and each project.
13. **The same letter means the same thing at every level.** `x` closes, `n`/`p` is next and previous, `\` and `|` are the two floats, and space is the main harness.
14. **`x` asks first** when closing would end something running or lose something. The question names it.
15. **Every direct key has a prefix key too.** A terminal or macOS can take a direct key before InOut sees it, and the prefix always arrives.

## Showing keys

16. **A key that acts on what's selected shows in the bottom bar and nowhere else.** Nothing inside a block or on its border repeats it.
17. **A key that opens something from anywhere shows beside that thing**, such as the harness's on its row and each permanent tab's on its tab.
18. **The prefix menu lists every key, grouped by level**: Global, Project, Session, then View and plugins. The main harness is under Global and the project's harness is under Project. A key that works but isn't in the menu is a fault.
19. **Two things with the same name always say which they are** when they can show together: "Main harness" and "Project harness".

## What agents can do

20. **Agents can add and A stays in charge.** An agent can put notes in its session's summary, open a side view or add a card. It never takes the keys, moves A, or covers what A is typing in.
21. **What an agent adds is marked as the agent's and A can clear it.**
22. **Summaries say what A can't already see.** The branch, the last prompt and links have their own places, so the Session block leaves them out. One exception: with no summary yet (and nothing it says it's doing now), the block shows the last prompt in quotes, so there is something to know the session by.

## Before calling a change done

- Which level is it, and is it in that level's float and that level's group in the prefix menu?
- Is it in a float, the session panel or one of the other places in rule 6?
- Can A open it, move in it and close it with the keyboard alone, and with the mouse alone?
- Does it have a prefix key, and is it in help and the README?
- Are its hints only in the bottom bar?
- Is there one of it, or did a second version appear?
- Does anything an agent or plugin does here take A's keys?
