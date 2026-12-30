# New builds reach open tabs

After an install the server and the holders move to the new build, but the program in a forum, board or notes tab goes on with the old one. Four old forum tabs used 7.3 s of processor a minute, where a new one uses 0.06 s. This has each of them move by itself.

## How

The program swaps itself (exec: same process, same terminal), as it is the one that knows whether something is half written.

1. Every 10 seconds it asks the server which build it runs (a new call, `build`): the version, and the size and time of the file it was started from. Two development builds of one commit have the same version (`-dirty`), and only the file tells them apart. An older server doesn't know the call, and then nothing happens.
2. When that isn't its own build, and nothing is half written, and nothing has been typed, clicked or pasted for 3 seconds, it checks that the installed file is the one the server was started from, and runs `inout version` on it. So a file that doesn't run, or that the server hasn't moved to yet, is never swapped to. After a refusal it waits twice as long each time, up to 10 minutes, and starts over for another build.
3. It ends its view, and starts the installed file in its place with the same arguments. The last look at whether it's free and the end are one step (a Bubble Tea filter), as a key taken between them would be lost. Where the user was goes in an environment variable, INOUT_CARRIED, which the new one reads and removes. If the exec fails, the old view goes on where it was.
4. What's typed before the new one has read the posts or cards waits until it has, as it's meant for what was there.

One gap is left: a key that arrives in the instant the view ends, read from the terminal and not yet handed on, is lost. It takes a key in those few milliseconds after 3 quiet seconds. A paste that lands between the two programs comes as plain keys.

A build that doesn't know INOUT_CARRIED ignores it and starts at the top.

**Half written, forum:** text in the box, a post on its way, or one that failed and waits to come back. An empty box that is up is not: it is carried.

**Half written, board:** the editor, the search box or a question up, a call out or keys waiting for one, or a draft that isn't in its file. Drafts in files stay there, as now.

**Half written, board (also):** the lanes still being in the places they had when the user last used it, as the new one would show them in others. That's up to a minute.

**Half written, notes:** a text not all in its file, a note not read, or some text selected. The text and the cursor are in files already, so only how far each note is scrolled is carried.

**Place, forum:** the row the cursor is on and how far down the window it is, the open post and how far it is scrolled, what's unfolded and read, the kind and whether the box is up.

**Place, board:** the card or heading the cursor is on, its column, how far each column is scrolled, the open card and how far it is scrolled, the search, archived projects, and which lanes show all their done cards.

## Tabs from before this

Their programs can't do it. The record of a forum, board or notes tab gets `movesItself`, set whenever this build or a later one starts its program. For a tab without it, the server renews the program itself (`Renew`), once, when all of these are so, twice running with 30 seconds between:

- no window shows the tab
- the keys it last sent for the bottom bar are not those of a box, an editor or a question. Every build that sends them sends others while something is being typed
- for a forum, the last row of its screen is the rule: a draft left in the box shows under it. Between 16 December (f90f3142) and 17 December 00:06 (d2dfe046) it didn't show, so a tab from those hours with a draft would lose it. None of the user's is that old. With a post open, the last row mustn't be a draft
- a box that is up is empty: after a post goes it stays up, as one row like `note ›` under a rule that says nothing. Left as "being typed in", an old forum the user had posted in would never move
- for a board, no new card has been left as a draft. Drafts are in files, but this one can wait

One that is scrolled, searched, or has a post or card open loses that place, so it has to be out of sight for ten minutes first. Leaving it would keep the slow old view for as long as the tab is open, which is what the user hit on 24 December: a forum open for 40 hours. A board's cursor can't be told from its keys, so it comes back at its first card.

A tab that has sent no keys (from before 16 December) can't be told, so it is left, and the log says so. Notes from before this save what's typed as they end, and always have, so they only have to be off screen.

## Plugins' tabs

A plugin's service starts again with InOut's server, but its permanent tab in a float (Decisions) went on with the old program. The server looks every 30 seconds whether the program of such a tab, or the script an interpreter was given, is newer than its running program, and starts it again when it's out of sight and nothing has been typed there for a minute. It goes by the file, so it works for a plugin built again when InOut wasn't.

InOut can't see whether something is half typed there. These tabs are closed already whenever their plugin is updated, so a plugin has to keep what's typed in them (Decisions writes each change to disk). After a key with no Enter it still waits ten minutes out of sight.

A panel each window has its own of (the Decisions strip) starts again with InOut's server already. A panel that windows share, and a plugin's space over a tab, aren't started again: one of them may be an editor with a file open.

## Reload

Reload (prefix L) starts the program of a forum, board or notes tab again, and in a float a plugin's permanent tab. A forum or board with something half written only has its holder swapped, and says so. InOut can't see into a plugin's tab, so the question warns that what it hasn't kept is lost. "Reload all tabs" starts one again only when its program has changed and no key was typed there without an Enter.

`go build` gives the file a new time even when nothing changed, so each `make install` starts Decisions again once.

## What counts as typed

Any key typed in a tab marked it as having something typed and not sent, so one `j` on a board stopped an agent closing it. In a forum or board it's now what the view itself says, by its keys and last row, and notes never count, as they save.

## Set up only what's used

digest's patterns are compiled when first used. A test runs the program with GODEBUG=inittrace=1 and fails when any of our packages takes more than 128 KB before main, a count and not a time. goldmark's extensions (0.26 MB) are set up by goldmark itself and can't be put off without dropping it.

## Other ways

- **The server renews every tab at each start.** It can't see a draft for sure, and loses the place each time. Used only for the old ones, with the checks above.
- **Watch the installed file instead of asking the server.** The file changes before the server does, and an install can be refused, so the view could be newer than its server.
- **Carry a half-written post over too.** Possible, but a mistake in it loses the user's words. Waiting can't.
