# The window

The lists, the overview, the floats and everything else you see, and how to get around.

## Moving around

The palette, copy mode and pop-ups take arrows, `pgup`, `pgdown`, `home`, `end`, Enter and Esc, as well as `ctrl+n` and `ctrl+p` for down and up (in the palette's query `home` and `end` move the cursor instead, and in the links list `ctrl+p` pins). The projects and sessions lists take the arrows (up and down move rows, left and right go to the block beside), `ctrl+n` and `ctrl+p`, `home` and `end` for the first and last row, Enter and Esc. Vim mode is on by default and adds `hjkl`, `gg` and `G` to those lists; to the palette, copy mode and pop-ups it adds `ctrl+u` and `ctrl+d`, `w`, `b`, `0`, `$`, counts like `3j`, `/` with `n` and `N`, and `:` for the palette as a command line. In those lists `1`-`9` jump to that number, so there are no counts. Turn off "Vim keys" in Settings to leave those letters for typing.

The mouse works outside the terminal too: click a project or session in the lists to go there, click a row in the palette or an offer's pop-up to pick it, and the wheel scrolls lists and help (see [Mouse](#mouse)).

Search. `/` in the projects or sessions list turns the projects list into a search. What you type is on its first row, with the results under it in four groups:

| Group | What it finds |
| --- | --- |
| PROJECTS | Projects whose name or ticket matches the letters you typed, in order but not necessarily together |
| SESSIONS | Sessions by name, title, key or role, matched the same way |
| FORUM | Forum posts, from every project, with what you typed in the text or in the key of whoever posted it |
| RECORDS | Lines of a session's Claude record (its title, summary, what it's doing now and its plan) with what you typed in them |

Archived projects, and what's in them, aren't searched. The screen follows the highlighted result: it moves to that session as you go down the list, or to the project for a project or a forum post. While you type it waits until you've stopped for a fifth of a second, so it doesn't open every session on the way to the one you want. A session's pop-ups wait until search closes. A group with more results than fit shows the first few and "+ n more", and a click on that shows the rest. The keys in search:

| Key | Action |
| --- | --- |
| `down` / `ctrl+n` / `ctrl+j` | Next result |
| `up` / `ctrl+p` / `ctrl+k` | Previous result |
| `tab` / `shift+tab` | The first result of the next / previous group (going round) |
| `enter` | Go to the highlighted result and close search: into what it opens for a project, the terminal for a session, the project's forum for a post (a click does the same) |
| `esc` | Close search and put the screen and focus back where they were when you pressed `/`, or the screen where you've gone since (a new shell opened with `ctrl+t`, for example) |

Everything else you type goes into the query, `j` and `k` included. Leaving search any other way, such as a key that moves to another block or a click in one, closes it and keeps you where the highlight had taken you.

The palette (`ctrl+alt+p` or `cmd+k`, or the prefix then `/`) opens as a float over the terminal. Before you type, the sessions you were on last come first (RECENT), then a few things you can do with what's open, each with its key: THIS SESSION has its changes, its timeline, split, rename and close, and on a shell, a project's harness or the top level it has what fits there. Type to search, and it lists matches in five groups: PROJECTS (go into one, and type in what it opens), SESSIONS of every project (open one), HISTORY (below), ACTIONS, each with its key beside it, and SETTINGS (below). A project's harness and forum are in ACTIONS as "Open <project>'s harness" and "Open <project>'s forum", its board as "Open <project>'s board", its notes as "Open <project>'s notes", its changes as "Open <project>'s changes" and its settings as "Open <project>'s project settings". A project or session shows its state at the right.

| Key | Action |
| --- | --- |
| `down` / `up`, `ctrl+n` / `ctrl+p`, `ctrl+j` / `ctrl+k` | Next / previous row |
| `pgdown` / `pgup` | Half a page down / up |
| `tab` / `shift+tab` | The first row of the next / previous group (going round) |
| `enter` | Go to, open or run the highlighted row |
| `alt+t` | Open tabs only; again for everything |
| `alt+s` | Closed sessions only, newest first when nothing is typed; again for everything |
| `ctrl+s` | Run the first row made from what you typed, when a plugin command has one |
| `esc` | Close the palette |

`home` and `end` move the cursor in the query, not the list. With vim on, `esc` puts the query in normal mode first, and `j`, `k`, `gg`, `G`, `ctrl+u` and `ctrl+d` then move the list; another `esc` closes it. Opened with `:`, the text after an action's name is its argument (`rename my tab`).

SETTINGS comes last, once you've typed three letters or a short whole word such as "ai": each setting with every word you typed in it, with what it is now at the right. "dark", "sound" and "ping" all find one, and so does "colour" or "color". `enter` on one that's on or off, or has a few choices, lists its choices with the one it has marked, and `enter` on another changes it. `esc` goes back to what you typed. Any other setting opens Settings on it, and so does "Ask closing questions automatically", as it uses some of your Claude plan and Settings has room to say how much. The settings of the project you're in are there too. "key", "keyboard" or "shortcut" offers "Change your shortcuts, in Settings" first.

HISTORY finds a session by what you and Claude said in it. Type "CloudFront certificate" and it lists each session with those words in one message, open or closed, with its project, when it was said and the line itself. A word can be in the session's name or project instead ("kitchen certificate"), and a closed tab is found by its name alone. The words as you typed them come first, then the newest. A pull request's link, or its number (`#51`, `example/shelf#51` or GitLab's `!12`), finds the sessions that have it among their links or on their screen. When none does, a pasted link has InOut read the conversations for it, the latest first and no further than the first that has it. The palette says it's looking, which can take a minute with a lot of them, and stops when you type something else or close it. If none has it, it says so. `enter` goes to the session if it's open. If it's closed, it opens again in its project with its conversation resumed, and so does a conversation its tab has left with `/clear`, in a tab of its own. It covers the Claude conversations that ran in InOut's tabs (not a float's shells once they've closed), for as long as Claude Code keeps their transcripts, and never tool output, but for a pull request's link.

What was said is kept in `search/` in the state folder, which only you can read, with keys, tokens and passwords taken out. The server adds what's new a minute after it starts and each time the palette opens. Reading everything the first time takes a while, and the palette says "still reading old sessions" until it's done. When a transcript goes, its words go too.

Help opens as a float over the terminal. It lists every direct key by group, then the keys after the prefix as the prefix menu has them, then these pages, without the parts on installing InOut and the tables of keys. `/` searches it, `n` and `N` go to the next and previous match, and `q`, `?`, `esc`, the key that opened it or a click outside closes it.

### Closed tabs

`ctrl+shift+t` reopens the tab that closed last, and says "No closed tabs" when there is none. The prefix then `H` lists the last 200 to pick from. They're there whether you or Claude closed them, or their program exited. Floats and panels aren't, and nor are the tabs that quitting InOut closes, as those come back on their own.

What comes back:

- **A Claude tab** resumes its conversation, under its name if it had one. So does a project's main agent you left with `/exit`. If that conversation is already open in another tab, the window goes there instead.
- **Any other tab** is a fresh shell in its folder, with nothing run again. It says what last ran in it until something else does (`zsh · ran npm run dev`), as a shell does after a restart. Only the program and up to two plain words are kept, never flags or anything that could be a password, so `mysql -u root -phunter2` is `mysql …`.
- **Where it goes:** after the tab it sat after, or under its parent if that tab has gone too, or else after the tab you're on. The window moves to it.
- **A folder that has gone** since, such as a worktree you removed: InOut says so and asks whether to open the tab in the repo's main folder instead, or in your home folder when it wasn't in a repo. Say no and it stays in the list. A Claude tab resumes its conversation there. `inout tab reopen` and agents aren't asked: it opens there and the reply says which folder. A session whose worktree has gone is different (see below).
- **A session whose git worktree has gone** opens where you say: `y` makes the worktree again on its own branch, `m` opens the session in the repo's main folder, and `n` leaves it. The first is there while the branch is and isn't checked out anywhere else, and not when that could lose something: other files where it was, a conflict you were sorting out, a branch that has moved on since, one git has locked, or a disk that may just not be connected. What was committed comes back with it. If you deleted the folder without `git worktree remove`, so does what was staged, commits on no branch and a rebase that was part way through, as git still has those. Other changes don't. Either way the session is told as it starts, as its conversation can't say. Nothing else opens one: `inout tab reopen` and agents are told it's yours to answer.
- **One that's asleep** when its worktree goes stays asleep. A forum post, a wait that ends or "Carry on" doesn't wake it, because it would be on the main folder's branch without knowing. It's marked as needing you, says why, and asks the same question when you go to it. A post or a wait that came still reaches it once it's open, and "Carry on" says it couldn't, so press it again then. One that was running when your computer stopped, or that you reload, comes back the same way.

Less common:

- A tab whose program ended while InOut's server wasn't running is in the list from the next start, in the order they had, and a toast says how many there were.
- A Claude whose resume stops straight away as InOut starts goes in the list too. InOut tries it once more the next time it starts, and if that stops as well, takes it off (`inout tab closed --all` still has it).
- From a tab's shell, `inout tab closed` lists them with their numbers, when each closed and why (closed from the window, `close_tab` and by which tab, its project archived, its program's exit status, or how its Claude ended). `inout tab reopen [n]` reopens one.

The list is kept in `closed.json`, so it survives a restart.

Every tab the sessions list has is also in a longer record, `tab-record.jsonl`: a line when it opens, when its name, project, role, key, parent, Claude session or folder changes, and when it closes, with the reason. The conversations a tab was in before its last one are kept too. A closed tab stays in it for at least 90 days, including those quitting InOut closed. `inout tab closed --all` lists them each with its id, and `inout tab reopen <id>` brings one back. InOut also copies `tabs.json` into `tabs-copies/` at each start, before it changes anything, and once a day, and keeps 14 days of them.

A Claude tab's name, once you or Claude have given it one, is passed to Claude as its session name (`--name`), so other Claude sessions see it under that name. Renaming a tab while Claude runs doesn't change the running session; the new name applies the next time that tab's Claude starts (a reload or a restore).

## Narrow windows

The program in the terminal keeps at least 80 columns, so a narrower window shows less beside it:

| Window | What shows |
| --- | --- |
| 140 columns and up | Both lists and the Session block |
| 120 to 139 | The projects list made narrow: each project is four letters in its repo's colour with one symbol for what's most pressing in it. The sessions list stays, without the Session block |
| 86 to 119 | The rail: a bar for each repo and one symbol for each project. With the pointer on one, a small card beside it has its name and what's waiting in it |
| Under 86 | The terminal alone |

On the rail, or with the terminal alone, a list slides out over the terminal while it has focus. `ctrl+shift+b` brings out the projects list, Enter on a project goes on to the sessions list, and `esc` puts it away. `ctrl+shift+h` from the terminal brings out the sessions list. Search and naming a project bring the projects list out beside the narrow one too. When projects don't fit the height, an arrow at that end says how many more there are, purple if one of them needs you.

## Side view

An agent can open a side view beside its own session, with a plan or a diagram for you to read. It never takes the keys. With no room beside the session, the session's title shows `◫` and the view's name, and a click on that or the prefix then `v` puts the view over the session until you go back. It's the same in a split. From the view, the prefix then `v` goes back to the session. Nothing you type in the view reaches the session.

A view goes when you or the agent closes it, when its tab closes, or when you exit Claude or log out there. `/clear` keeps it, and so does InOut restarting. Long markdown can show as it was sent for a moment before it's formatted, and stays like that, saying so, when formatting takes over a second.

| Key | Action |
| --- | --- |
| `j` / `k` / `down` / `up` | Scroll, with counts like `3j` |
| `ctrl+d` / `ctrl+u` / `pgdown` / `pgup` | Scroll half a page |
| `gg` / `G` / `home` / `end` | The top / the bottom |
| `h` / `l` / `left` / `right` | Move sideways, when a line is cut off |
| `z` | Fill the main area, or go back beside the session. Going back to the session puts it beside it too |
| `x` | Close it (asks first). The agent can open it again |
| `esc` / `q` | Back to the session |

A session you've scrolled back stays where it is while you use the view beside it, with the keys or the mouse. The session's title says how far back it is meanwhile. While it's scrolled back or in copy mode, or you're selecting in it, a view the agent opens or closes waits until you're done, as that changes the session's size. One that takes another's place shows at once, and so does closing it yourself. A click in the view ends copy mode and leaves the session on the lines you were reading. `ctrl+shift+l` goes to it from the session when it's beside it, and `ctrl+shift+h` goes left from it: to the session, or to the sessions list when the view is over the session. With `vim` off, only the arrows, `pgup`, `pgdown`, `home` and `end` move, without counts.

## Overview

The prefix then `w` (or "Overview" in the palette, or the Overview row at the top of the sessions list when All projects is picked) fills the window with a card for every session of every project: what it's doing or asking, its plan, the last four lines of its screen and its branch. The one you're in comes first, then the waiting ones, the ones you were in lately and the rest, and the order stays as it is until you close the page. Main agents have a card too. Each filter is a button with how many it has (a session that works while something of it waits for you is under both Needs you and Working), a card's Peek button shows its session without leaving, and `esc ×` closes the page. Looking here focuses nothing and marks nothing read.

Under the filters it says how many sessions look ready to close and what they hold, such as "6 sessions look ready to close and hold 0.9 GB". `x`, or a click on that line, lists them. Space or a click ticks one, `a` ticks all the ready ones, and `x` closes those ticked. "Closed tabs" opens one again in its conversation. A session is ready when it has been quiet for half an hour and InOut finds nothing left to do in it:

- nothing half typed, asked, flagged or running, and no forum post it hasn't read
- no question in the last thing it said, no decision still open for you, and every step of its own plan done
- nothing uncommitted or unmerged in the folders it worked in

One listed as "may be ready" has something InOut can't tell, which the list says, such as changes in a checkout that several sessions share. InOut can't see a file that a shell command wrote in a folder where the session never used git. It never closes a session by itself for looking ready.

`h` `j` `k` `l` or the arrows move between cards, `enter` goes to one and `space` peeks it, `f` and `F` go to the next and previous filter (All, Needs you, Working, Done), `pgup`/`pgdn` or the wheel turn the page, and `esc` closes. A click selects a card and a second opens it.

Along the bottom are the sessions that closed last, newest first, and your quick questions, three to five of each. `tab` goes to the closed sessions, then the questions, then back to the cards. The arrows move there too, and `enter` or a click resumes a closed session in its own project, goes to an open question or opens an earlier one again. For anything older, use the palette, or the prefix then `A` for every question. A window too short for a card as well leaves them out.

`ctrl+shift+n` and `ctrl+shift+p` walk on from the page's row in the sessions list, which changes to All projects' lists.

## The project float and the global float

There are two floats, the same box with different tabs in it. The project float (`ctrl+\`) has the project you're in, in the sessions list's order: its repo's main agent and board, its harness, notes and forum, then its shells. In a project with no repo the board comes after the forum. The global float (`ctrl+|`) has the main harness, Notifications, Decisions, Weekly suggestions and Settings, then the shells that belong to no project. The same key closes its float, and the other one's key swaps to it. The prefix then `\` and the prefix then `|` do the same two things. A click outside closes a float too, and does nothing else: what's behind it takes the next click. The window shows on every side of it.

The float's top edge names both, `Global │ InOut`, with the one that's open in the accent colour and its tab after it. Click the other to swap to it, or `×` at the right to close. One with something that needs you has a count (`Global ●1`). At the top level and in an archived project there's only Global.

The tabs are down the left, with their numbers and keys. Next and previous tab (`ctrl+shift+n` and `ctrl+shift+p`) move through them, the prefix then a number goes to one, and so does a click. In a narrow window that column has only the marks and numbers. Each float opens on the tab it was last on, until you close the window. The exception is Settings: the global float only opens there when you ask for it. With the project float open, the keys for the project's harness, notes, forum and board change its tab. They're the same tabs the main area shows, so a card or note you've half typed is there in both.

New shell (`ctrl+t`, or `+ New shell` under the tabs) opens a shell in the float, and the prefix then `x` closes the one showing, asking first when something runs in it. The tabs above the shells can't be closed from here. A shell belongs to the float, not to a session, so it keeps running with the float closed, when sessions close, and after a restart. Archiving a project closes its shells, and says which have something running before it does.

What `esc` does depends on the tab:

- **A harness or a shell:** it goes to the program, however often you press it. The key that opened the float, `×` or a click outside closes it.
- **Notes:** it closes the float, and what you've typed is saved.
- **The forum and board:** it first leaves what you're typing, or the post or card you have open. With nothing to leave, it closes the float.
- **Settings:** see [Settings](settings.md#the-settings-page).

A plugin's panel or space opens in the same box with its own title and no tabs, and a pop-up at the size it asks for. Opened over one of the two floats, it goes back to that float when it closes.

The board is the repo's, whichever of its projects you open it from: To do, In progress and Done across the top, and a lane for each project under them. The repo's home project is first, then the ones whose cards changed last (they hold still while you're working on them), and the cursor starts in the lane of the project you opened it from. A repo has one board tab, which goes to the project you open it from. A project that's in no repo has a board of its own.

The arrows go through the cards and the lanes' headings (or `j`/`k` with vim on), and left and right (or `h`/`l`) change column in the same lane. The keys:

- `a` or `n` adds a card. On a lane's heading it goes to that project.
- `enter` on a heading folds the lane, as `z` does anywhere in it.
- `shift` with left or right (or `H`/`L`) moves a card between columns.
- `m` moves it to another project, picked from a list with enter or its number. It gets that project's next id and says what it was called ("was inout/b5"). Dragging a card moves it either way.
- `s` sends a card to its own project's main agent.
- `D` shows all of a long Done, which otherwise shows the newest and how many more there are.
- `v` shows archived projects that still have unfinished cards.
- `/` searches every lane, folded or not.

Enter or a click opens a card over the board: its title, its column, who's on it, where it came from and all its notes. The arrows left and right (or `h`/`l`) open the one before and after it in the column, a click on another column moves it there, and `esc` or `esc ×` goes back to where you were. `H`/`L`, `m`, `s`, `t` (put yourself on it, or take yourself off), `e` and `d` (delete, which asks) all work on the open card too.

`e` edits a card, and `a` adds one: the title, and the notes under it. Enter in the title saves, and in the notes starts a new line. `tab` goes between them, `ctrl+s` or `ctrl+enter` saves from either, and `esc` saves an edit and goes back. What you type is never lost. A new card you leave with `esc` is a draft, shown under the board, and `a` goes on with it. An edit cut off by a restart is kept too: its card has `✎`, and `e` goes on with it. If an agent adds to the notes meanwhile, both are kept. If it wrote them again, its version is put under yours for you to choose. Only `ctrl+c` throws away what you've typed, and it asks first.

On the board `≡` is a card with notes. On a card in progress, `◌` before the name is an agent working now, and `●` one that needs you.

### Pins

To keep some text from a tab where you can find it again, select it in copy mode and press `p` (or `pp` for the line, `piw` for a word, `pip` for a paragraph), the way `y` copies it. A mouse drag still copies, and the bottom bar then says how to pin it: the pins list starts with a row that does, and the palette has "Pin copied text", until something else is copied. You can't pin from a shell in a float, as it belongs to no tab. A pin is at most 1 MB.

The prefix then `P` (or "Pins" in the palette) opens the tab's pins in a pop-up at the top of the terminal: newest first, each with its time, its first line and how many more lines it has. The arrows (or `j`/`k` with vim on) move, `enter` or a click opens it, `d` deletes it (no question), and `esc` or the prefix then `P` again closes. A pin opens in the float of its tab's project (the global float for a tab in none), under the shells, as a tab named 📌 and its first words, running the `view` program on the pin's text, so you can read it whole and copy from it; opening it again goes to that tab. Closing it doesn't ask, since it only shows the pin, which stays in the list. Pins are kept with the tab across restarts and go when the tab closes.

A session can use its own tab's pins too, so you can say "pin that plan to this session". The harness and main agents can use any tab's. When a session opens a pin, it's added to the float without bringing it up. The last 20 that sessions removed can be put back, until InOut restarts.

## InOut's own questions

InOut's own yes/no questions (quitting, updating a tab, closing one from the prefix or the palette) show in a box in the middle of the screen, over the dimmed tab, with a line naming what `y` and `n` / Esc do. Keys typed in the first 0.4 s don't answer it. One that an agent's command asks takes a key only once you've typed nothing for a second, and says so until then, so the `y` of a word you were typing isn't a yes. An answer then waits just over half a second, with the other answers faded, and another key in that time takes it back, so nor is the `y` of a word you've just started. Esc says no at once. What you type meanwhile goes nowhere, and a paste never answers. A click on either answer gives it, and one outside the box says no.

## Mouse

Whatever a click would act on lights up under the pointer.

| Action | Result |
| --- | --- |
| Click in an area | Go to it |
| Click a row | Select and open it, as `enter` does. In the sessions list a tab's or a page's opens as the button comes up, and so does the Main harness |
| Wheel | Scroll the area under the pointer, without moving focus, by "Mouse wheel speed" in Settings |
| Drag a session onto a project in the projects list | Move it there |
| Drag a row of the sessions list, or the Main harness, onto the session panel | Put it in a pane beside the tab there: where it will go lights up, and `esc` cancels |
| Drag a pane by its title | Move it to another side of a pane, or onto the sessions list or Projects to take it out of the split |
| Drag the edge between two panes | Resize them as you drag. The edge goes heavy under the pointer, with a handle in its middle, and `esc` puts it back |
| Double-click the edge between two panes | Make those two the same size |
| Click `▯ ▯` at the right of a pane's title | Take it out of the split. Its tab stays open |
| Click `◫` and the name after it in the session's title | Go to its side view |
| Click an answer in a yes/no question | Answer it, as its key does |
| Click a hint on the bottom bar | Do what its key does, without taking focus |

## The bottom bar

The row along the bottom lists the keys for the area you're in, and a click on most of them does what the key does. While you're in a mode it says which, with that mode's keys (copy mode, the prefix, a pop-up), and those can be clicked too. Notices such as "Copied 3 lines" show there until the next key. What needs you is at the far right (`● 1 waiting`, or a blocked session by name, and `◆` for the decisions of the session on screen, which `ctrl+shift+d` opens). Plugins' text goes just before it: what they say of the open session, then each plugin's count. When the row is short of room the plugins' text goes first, a whole badge at a time from the left, then InOut's name, then the keys from the right. The first key and the last, the way out, always stay, and a long notice is cut for them. In the project's forum and board the row starts with their own keys, such as `a add`, and the terminal's go first when it's short of room. Scrolled back with a column focused, how far back comes before the keys when there's room. "Shortcuts along the bottom" set to hidden in Settings takes away the keys for the terminal and the columns, and leaves the rest, the forum's and board's among them.

Writing a plugin that adds a count there is covered under [Decorations](plugins.md#decorations). The decisions plugin's count shows on the Everything block's ◆ row instead.
