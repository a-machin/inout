# New builds reach open forum and board tabs

After an install the server and the holders move to the new build, but the program in a forum or board tab goes on with the old one. Four old forum tabs used 7.3 s of processor a minute, where a new one uses 0.06 s. This has each of them move by itself.

## How

The program swaps itself (exec: same process, same terminal), as it is the one that knows whether something is half written.

1. Every 10 seconds it asks the server which build it runs (a new call, `build`). An older server doesn't know the call, and then nothing happens.
2. When that isn't its own build, and nothing is half written, and nothing has been typed, clicked or pasted for 3 seconds, it runs `inout version` on the installed file. It goes on only if that is the server's build, so a file that doesn't run, or that the server hasn't moved to yet, is never swapped to. After a refusal it waits twice as long each time, up to 10 minutes.
3. It ends its view, and starts the installed file in its place with the same arguments. Where Ash was goes in an environment variable, INOUT_CARRIED, which the new one reads and removes. If the exec fails, the old view starts again where it was.

A build that doesn't know INOUT_CARRIED ignores it and starts at the top.

**Half written, forum:** text in the box, a post on its way, or one that failed and waits to come back. An empty box that is up is not: it is carried.

**Half written, board:** the editor, the search box or a question up, a call out or keys waiting for one, or a draft that isn't in its file. Drafts in files stay there, as now.

**Place, forum:** the row the cursor is on and how far down the window it is, the open post and how far it is scrolled, what's unfolded and read, the kind and whether the box is up.

**Place, board:** the card or heading the cursor is on, its column, how far each column is scrolled, the open card and how far it is scrolled, the search, archived projects, and which lanes show all their done cards.

## Tabs from before this

Their programs can't do it. The record of a forum or board tab gets `movesItself`, set whenever this build or a later one starts its program. For a tab without it, the server renews the program itself (`Renew`), once, when all of these are so, twice running with 30 seconds between:

- no window shows the tab
- the keys it last sent for the bottom bar are those of the plain list or board, not of a box, an editor, a question or an open post. Every build that sends them sends others while something is being typed
- for a forum, the last row of its screen is the rule: a draft left in the box shows under it
- for a board, no new card has been left as a draft. Drafts are in files, but this one can wait
- a forum isn't scrolled away from the newest. A board can't be told, so it comes back at its first card

A tab that has sent no keys (from before 16 December) can't be told, so it is left, and the log says so. It looks every 30 seconds until there are none left to renew.

## Set up only what's used

digest's patterns are compiled when first used. A test runs the program with GODEBUG=inittrace=1 and fails when any of our packages takes more than 128 KB before main, a count and not a time. goldmark's extensions (0.26 MB) are set up by goldmark itself and can't be put off without dropping it.

## Other ways

- **The server renews every tab at each start.** It can't see a draft for sure, and loses the place each time. Used only for the old ones, with the checks above.
- **Watch the installed file instead of asking the server.** The file changes before the server does, and an install can be refused, so the view could be newer than its server.
- **Carry a half-written post over too.** Possible, but a mistake in it loses Ash's words. Waiting can't.

## Our other long-running programs

The notes editor, improvements, plugin panels, `mcp` and `deliveries` are listed in the status post, not changed here unless it's the same few lines.
