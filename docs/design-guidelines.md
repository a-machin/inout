# InOut design guidelines

The rules InOut's window follows, so that something new behaves like what's already there. Check a change against the list at the end before calling it done.

## Where things live

1. **Everything belongs to one of four levels: global, a repo, a project, or a session.** Work out which before anything else, because it decides where the thing shows, which float it's in, which group its key is under and who can see it.

| Level | Examples | In the main area | In a float |
|---|---|---|---|
| Global | main harness, decisions, notifications, global shells | the main harness, from its row in column 1 | the global float, `ctrl+\|` |
| Repo | the repo's main agent and its board | the repo's heading in column 1, and its row under REPO in column 2, in every project of the repo | the last permanent tabs of the project float |
| Project | the project's harness, forum, notes, project shells (and the board, for a project in no repo) | its row in column 2 | the project float, `ctrl+\` |
| Session | Claude or shell session, its summary, its side view | its row in column 2 | not in a float |

   **The project comes before the single session.** What's set for a project is on screen, and looks like a button. What changes only one session is a step further in, such as a `tab` away in what the button opens. A session that differs from its project says so where the project's is shown, as the project's would be wrong for it.
2. **There are two floats, and they're the same thing with different contents.** Same frame, same size, tabs down the left side, permanent tabs first and then shells. Only one is open at a time: opening the other swaps it. Each one opens on the tab it was last on, but the global one never on Settings by itself: they have their own key, and one visit would otherwise put them where the main harness was all day.
3. **A permanent tab is always there.** It can't be closed, it keeps its place, and it has its own key.
4. **A thing is one thing, however you look at it.** The forum in the project float and the forum in the main area are the same tab, at the same point, with the same half-typed text. Never build a second version for the other place.
5. **A project's things never show in the global float.** Going to another project's harness takes the user to that project and shows it there. A repo's main agent is the exception: it belongs to every project of its repo, so its row, next and previous take the user to it from any of them and column 2 stays on the project the user was in. A project's settings are the other: they show in Settings, in the global float, under the project's name, so that there is one place for settings and what a project has of its own is beside what it would have without.
6. **Content goes in a float or the session panel.** The session panel is where a session's terminal shows. A page that isn't a session, such as Changes, fills that panel and no more: the columns and the bars stay, and next and previous go on from the session under it. A page that takes work to fill gets a key and a palette row, not a row in column 2, so stepping past never opens it. Overview and Catch me up are the only pages over the whole window between the two bars, and no other page is added there unless the maintainer agrees to it first. Only these go anywhere else:
   - the columns, for lists to pick from and the Session block
   - the side view, beside a session (in a split it stays hidden until the user goes to it, then covers the session panel)
   - the bottom bar and toasts, for hints, counts and notices
   - the top bar, for buttons that open something from anywhere
   - small pop-ups, for picking or answering one thing, such as the palette, a rename, a move or a yes/no, and for looking a key up in help

   A float here is the project's or the global one (rule 2), or a view of one session, such as its timeline or record. Anything else to stay and read is a tab in a float or a page in the session panel.

## Size and frames

7. **A float never looks like a full screen app.** The window shows on all four sides, clearly enough to see where you are. Narrow windows can shrink the margin, because the content has to fit.
8. **Every float uses the one frame and the one size rule.** A plugin's content goes inside that frame and doesn't draw its own.

## Keys

9. **Going somewhere and bringing something over are different.** A project's keys (harness, notes, forum, board) go there, in the main area, and the same key again goes back to where the user was. With the project float open, they change its tab instead. The global keys (main harness, decisions, notifications) bring the global float over what the user is doing, on that tab. If the float is already open on another tab, the key changes tab.
10. **The key that opens a float, or the tab it's showing, closes it.** esc closes it too, unless the tab is running a program that uses esc itself, such as Claude or a shell. Then esc goes to the program.
11. **Everything that opens can be closed from the keyboard**, whether it was opened by a key or a click. Closing puts the keys back where they were. A click outside an open box only closes it. It never reaches what's behind, which the pointer doesn't light while the box is open. Changes is a page with the columns in use beside it, so a click there still counts.
12. **Next and previous move through what you can see, in the order it's drawn**, skipping only headings that open nothing, folded groups and a row that would start something (a repo's offer of a main agent). `ctrl+shift+n/p` is the list you're in: column 2, or the open float's tabs. With cmd as well, it's column 1: All projects, the main harness, Top level and each project, a repo's heading being its own project.
13. **The same letter means the same thing at every level.** `x` closes, `n`/`p` is next and previous, `\` and `|` are the two floats, and space is the main harness.
14. **`x` asks first** when closing would end something running or lose something. The question names it.
15. **Every direct key has a prefix key too**, or a mode after the prefix that does the same, as `Z` does for moving a pane's edge. A terminal or macOS can take a direct key before InOut sees it, and the prefix always arrives.

## Showing keys

16. **A key that acts on what's selected shows in the bottom bar and nowhere else.** Nothing inside a block or on its border repeats it.
17. **A key that opens something from anywhere shows beside that thing**, such as the harness's on its row and each permanent tab's on its tab. The most used are buttons in the top bar, which show their key too, and the bottom bar doesn't say again what the top bar has. What waits on the user is at the bottom right. The rows under REPO show none.
18. **The prefix menu lists every key, grouped by level**: Global, Project, Session, then View, Split and plugins. The repo has no group or keys of its own yet. The main harness is under Global and the project's harness is under Project. A key that works but isn't in the menu is a fault.
19. **Two things with the same name always say which they are** when they can show together: "Main harness", "Project harness" and "<repo> main agent". In a repo's home the two are one agent, so it shows once, under REPO. A repo's own project is called what the repo is, in every list.
20. **The project float lists what column 2 does, in the same order.** Change one and the other follows.
21. **Nothing starts a Claude but the user asking for it.** A row that offers to waits for enter or a click, and moving onto it does nothing.

## Names and values

Somebody who has never used InOut should know from a row in Settings, help or the palette what it is and what changing it does.

- **A name says what happens**, in words from outside InOut: "Update tab to the newest InOut", not "Reload tab". Changing one keeps the old name in `oldLabels` (`internal/keys/keys.go`) or in the setting's `Find`, so it still finds the row. Names in settings.json and action names never change.
- **Harness and float are names.** A description that uses one says what it is: the harness is the Claude that looks after a project, or all of them, and a float is a pop-up shell.
- **Call the lists the projects list and the sessions list**, never column 1 and column 2, which only this file and the code use. A session is one running Claude or shell. Say tab only for what takes any kind of tab.
- **A value is never "none" or "-".** Say what there isn't ("no key") or what happens ("never"), short enough to be whole at 160 columns.
- `TestNamesMakeSenseToSomebodyNew`, `TestEverySettingIsInPlainWords` and `TestNoValueIsNone` hold these.

## Headings

22. **A repo's heading in column 1 is its own project, not a label over it.** It's bold and in the repo's colour, and the project isn't listed again underneath. In any other list the project comes first in its repo and looks different from the others.
23. **A heading that opens something folds only from its arrow, or `space`.** Enter and a click anywhere else open it. The arrow lights by itself under the pointer. A heading with nothing to open folds from anywhere on it.
24. **Folding never hides what waits on the user, or the way in to the repo's main agent.** A folded heading's marks add up everything inside. Unfolded, they're its own.

## What agents can do

25. **Agents can add and the user stays in charge.** An agent can put notes in its session's summary, open a side view or add a card. It never takes the keys, moves the user, or covers what the user is typing in.
26. **What an agent adds is marked as the agent's and the user can clear it.**
27. **The project comes before the session.** The sessions list leads with the project's summary, and the Session block is a line or two until the user opens it. What a project's summary says is counted from its board, forum, decisions and sessions, never one session's account of itself. With one agent open the two are about the same work, so the project's says it, from that agent's plan, and the block leaves it out.
    **Summaries say what the user can't already see.** The branch, the last prompt and links have their own places, so the Session block leaves them out. One exception: with no summary yet (and nothing it says it's doing now), the block shows the last prompt in quotes, so there is something to know the session by.

## Themes

28. **Draw in the theme's colours by what they mean, never a colour of your own.** `theme.Theme` has a name for each use. A colour that isn't the theme's, such as a repo's, is made to read on `Theme.Hardest` as it's drawn.
29. **The needs-you colour is used for nothing else.** It's purple in `dark`, and a theme can choose another. What's active, needs you, working, done and gone wrong can be told from each other in every theme InOut comes with.
30. **A state never relies on its colour alone.** The symbols stay: `●` needs you, `◌` working, `✓` done.
31. **Words have at least 4.5:1 contrast with everything they're drawn on**, in every theme InOut comes with. New words on a new background go in `rows` or `drawnOn` in `internal/theme/make.go`, which the tests go by.
32. **A theme sets colours only.** No sizes, symbols or keys.
33. **A theme is worked out once, when it changes, and never while drawing.** Anything kept already drawn is dropped in `dropDrawn`.
34. **What changes the look of the window leaves enough of it in view to judge by**, and doesn't dim it. Looking changes nothing for anyone else: only keeping it writes a file.

## Split panes

35. **Panes divide the session panel and nothing else.** Floats, Overview, Catch me up and the columns don't split, and a pane is never a place of its own: it's an ordinary tab that others are showing beside. A page that fills the session panel, such as Changes, covers the whole split.
36. **One pane has the keys, and only it is lit.** Typing, paste, the cursor and the decisions box belong to it. Every other pane is live but never sent a key the user presses. The wheel is the one thing that goes by the pointer.
37. **On screen and having the keys are different.** Ask which one a feature means. A forum post can wake a session that's only on screen. A pop-up, an offer or a flag's line waits until the keys get there, and until then the pane's title shows the mark its row does.
38. **Moving the keys never resizes a program.** Whatever shows for the pane with the keys, such as the decisions box, keeps its room when they move to another pane. Sizes change when the user changes the layout, zooms, opens that box or resizes the window, and when a pane goes. Going to another pane from one that fills the panel shows them all again, so that counts as a change of layout.
39. **Going to a tab shows its split, as it was left.** Taking a tab out, or closing the window, never ends a session or loses the rest of the split. When panes can't all show, the border says how many are hidden. Every pane has the button that takes it out, `▯ ▯ unsplit`, at the right end of its title. It's never a `×`, which closes things, and in a narrow title the word goes first and the boxes never do.
40. **With no split, nothing shows that panes exist** but their keys in the menus, and the drop area while a tab is dragged. Something new for panes changes nothing for someone who never splits. A direct key for panes is InOut's only while the keys are in a split, and the program's everywhere else, including in a terminal that may send another key as it.

## Before calling a change done

- Which level is it, and is it in that level's float and that level's group in the prefix menu?
- Is it in a float, the session panel or one of the other places in rule 6?
- Can the user open it, move in it and close it with the keyboard alone, and with the mouse alone?
- Does it have a prefix key, and is it in help and [keys.md](keys.md)?
- Are its hints only in the bottom bar?
- Is there one of it, or did a second version appear?
- Does it look right in `dark` and `light`, and does a state show without its colour?
- Does anything an agent or plugin does here take the user's keys?
- Does it work in a pane: at 42 columns by 8 rows, without the keys, and with the decisions box under the split?
