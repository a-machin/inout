# 1G Kept splits

This document outlines how a split stays as the user left it when the window closes or InOut restarts. Today the window holds the splits, so closing it loses them, and the user opens a new window at every install. Resizing, swapping and filling the panel with one pane are separate work and not in scope.

## What the user sees

A builder is on the right and its main agent on the left. The user installs a new build, which restarts InOut and opens a new window. Going to either tab shows both, on the same sides and at the same sizes. While a tab is still starting, its pane says so.

In the tab list, a tab that's in a split has a small half-filled square before its name:

```
 1 ◧ 1B1 Expired sign-in      ◌4m
 2 ◧ 1C1 Sign-in page         ✓
 3   1D1 Emails               ◌1m
```

What's kept is the tabs, their places and their sizes. A pane filling the panel isn't.

## Where it's kept

| Option | For | Against |
|---|---|---|
| In tabs.json, on each tab's record | Goes and comes back with the tab | A split is about several tabs, so its shape would have to be spread over their records or repeated in each. An older build drops fields it doesn't know |
| **One file, splits.json, in the state folder** | The split type is saved as it is. Nothing else reads or writes the file | Has to drop tabs that have gone itself, which side views already do |
| A file for each split, as side views have for each tab | One bad file loses one split | A split has no id of its own, and a tab moving from one to another would write two files |

Picked one file, written with `store.WriteFile` so it's never half written. With no splits the file is removed, so someone who never splits never has one. A file that can't be read is logged and left alone until the next change to a split. InOut starts with no splits then.

## Two windows

They share splits, as a split belongs to its tabs (decided 3). The user makes one in one window and it's there in the other. A window too narrow for it shows only the pane with the keys, as today. The other choice was a set for each window, but a window has nothing that lasts from one run to the next, so a new one couldn't tell which set was its own.

## Who says what

One message, `splits`, goes both ways and always has the whole list.

- A window sends it each time the user changes a split. The server drops tabs that have ended, keeps the rest, saves it and sends every window the list, the one that sent it included.
- A new window gets it before its first tab list. So its first drawing has the split, and no program is sized for the whole panel and then for a pane.
- `Asked` is how many changes the window has made. The server sends back the number it had taken. A window skips a list from before its latest change, so holding a resize key never makes the split jump back.
- The last change wins if two windows change splits in the same moment. Every window ends up with the server's list.

A split made in one window ends copy mode in another that's on one of its tabs, as anything that resizes a session does.

Two rare cases lose something, and I've left them. If the server is killed in the moment between taking a change and saving it, that change is lost. If the user changes a split just as the server stops, a tab the window couldn't see loses its place in the others.

Sending only the split that changed would let two windows change different splits in the same moment. That isn't worth naming splits for.

It isn't part of the tab list, because that's a large message with 80 tabs, and resizing a split would send it for every step.

## A tab that's gone or late

- **After a restart every saved tab is listed from the start**, marked as returning, so tabs don't come back one by one as far as the window can see. A split shows at once.
- **A tab that has ended** leaves its split and the rest fill the space, as today. That includes one whose program ended while InOut was down, and one closed before it was back.
- **A tab whose program runs but can't be spoken to** isn't listed until the next restart. The server keeps its place in the saved split and leaves it out of what it sends. If the user changes that split meanwhile, the place is lost.
- **A tab opened again from the history** has a new id, so it comes back as an ordinary tab.
- **A Claude that stopped straight away at one start** and that InOut tries again at the next has a new id too, so it comes back outside its split.
- **While the server stops** it drops nothing, as every tab is about to be the next server's.

The window goes on taking out tabs that aren't in the list. It doesn't tell the server, which knows already and sends the list again with the splits after it. When two tabs of a split go together, the sizes of the rest depend on which went first, so the server's are the ones every window ends up with.

If there are no tabs at all, as when tabs.json can't be read, the splits file is left alone.

## An older window or server

- An older server doesn't say `takesSplits` in its welcome, so it's never sent the message. Splits then last as long as the window, as today.
- An older window ignores the message, and never sends one.
- A change made while the server was away, or that an older server couldn't take, is sent to the next server that can.

## The mark

`◧`, dim, before the name and after `↻` (a tab on an older build). It's on every row that opens a tab in a split: sessions, main agents, forums, boards and notes. It's left out where `↻` is, when the row is short of room. The right of the row was the other place, but that already holds the side view's mark, badges, state and context.

## One place to change a split

`changeSplits` in panes.go. Resizing and swapping call it too.
