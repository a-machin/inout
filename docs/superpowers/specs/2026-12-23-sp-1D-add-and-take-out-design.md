# 1D Add and take out

This document outlines how the user puts an open tab beside the one they're in, and takes one out again, from the keyboard. Dragging a tab in, resizing and keeping splits after a restart are separate work and not in scope. It builds on 0A's `SplitBeside` and `LeaveSplit`.

## What the user sees

The user is in a builder and wants its main agent beside it.

1. Prefix `s`. The palette opens, listing open tabs only:

```
+-------------------------------------------------------+
| ⌕ Pick a tab to put beside builder         open only  |
|-------------------------------------------------------|
| RECENT                                                |
|   Project harness · shop                              |  <- highlighted
| SESSIONS                                              |
|   tests · shop                                      ✓ |
| MAIN AGENTS AND PAGES                                 |
|   Main harness                                        |
|   Forum · shop                                        |
+-------------------------------------------------------+
```

2. Enter. The palette closes and the bottom bar asks for the side:

```
Put Project harness · shop   h left  j below  k above  l right  ⏎ right  esc cancel
```

3. `h`, or the left arrow. The main agent is on the left, the builder on the right, and the keys are still in the builder.

In a split, the same key also lists what's in it, above the rest. The one the user is in comes last. The highlight still starts on the first tab to add, and typing highlights a tab to add before one to take out, unless the user types "take out":

```
IN THIS SPLIT
  Take out Project harness · shop
  Take out builder · shop
```

## Tab first or side first

| Option | For | Against |
|---|---|---|
| Side first, then the tab | `s` `l` says where before the list covers the panel | Nothing to show for the side until the tab is picked, and taking out has no side, so it needs another way in |
| **Tab first, then the side** | One list for adding and taking out. The bar only offers sides with room, and enter takes the first of them, so the usual case is a pick and two enters | The list is up before the user has said where |

Picked the second, as in the mockup. I walked both through four cases: a builder and its main agent (the same number of keys), a third pane where only stacking fits (side first lets the user pick a side that's then refused), taking one out (side first has nowhere for it), and changing your mind (esc either way). The room depends only on the pane being split, so with none on any side prefix `s` says "No room for another pane" straight away and the list never opens. In a split it still opens then, with only the take-out rows.

Enter takes right, then below, left and above, whichever has room first.

## A tab that's already in another split

| Option | For | Against |
|---|---|---|
| Refuse it | Nothing else changes | The user has to go there, take it out and come back |
| Leave it out of the list | Never a surprise | An open tab the user can't find in a list of open tabs |
| **Move it** | One step, and a tab can only be in one split (decided 3) | The other split loses a pane without being on screen |

Picked moving, as `SplitBeside` does. The line under the list says so before enter: "In another split: it leaves that one and comes here". The other split closes up, and ends when only one tab is left in it.

## Taking one out

| Option | For | Against |
|---|---|---|
| Only `x` while arranging (1E) | No new row | Two keys and a mode, to undo one thing |
| A key of its own | Fast | No key is decided for it, and it's rarely wanted |
| **Rows in the prefix `s` list** | Whatever is in the split can be taken out from any pane, by name | Up from the first row, or typing its name |

Picked the rows. Every pane has one, not only the one with the keys, so the user can drop the builder without leaving the main agent. A tab in this split has no row to add it, so typing its name finds only the row that takes it out.

Taking out the pane with the keys gives them to the next pane, and the split stays on screen without the one taken out. `LeaveSplit` alone would show the tab taken out on its own, which looks as if the others went. The next pane is the one that would get the keys if this one closed. The bar then says "builder is out of the split, and still open".

## Which tabs are listed

Every tab in `m.allTabs` but the ones in this split. That already leaves out float shells, plugin panels and the strip, which are kept apart. The rows come from three places:

- `paletteSessions`, as the palette has them today, with their states and order.
- Whatever that leaves out: main agents, forums, boards, notes, and tabs of an archived project that are still open. They're worked out as "every other open tab" rather than by kind, so a new kind of tab can't go missing. They have their own heading, the project the user is viewing first and its main agent first within that.
- What the server finds by what was said in a tab, once something is typed, if that tab is open and isn't listed already.

A main agent matches on what the list calls it, its tab's name and `main`. `⌥t` and `⌥s` do nothing here, as only open tabs can be a pane.

## Choosing the side

It's a mode of the window, like rename: it gets every key, so a stray letter never reaches a program. `h j k l` and the arrows pick, enter takes the first side with room, esc cancels, and anything else does nothing. A side without room isn't offered, and pressing it says "No room for another pane" and waits for another. A paste goes nowhere, and neither does a click on anything but the hints: a pasted newline could send what's in the program, and a click on the decisions strip could answer something.

While the user chooses, the tab picked can close, or an agent can move the window. Then the next key adds nothing and the bar says why: a pane added to a session that's gone from the screen would be one the user can't see.

Esc cancels the lot rather than going back to the list. Going back would keep what was typed, but esc would then mean two things in a row, and prefix `s` is two keys.

## A main agent, forum or board as a pane

Nothing in the window treats them differently: 0A cuts every tab to its pane, and a tab open in a float as well takes the float's size. Forum tests already draw at 40 columns, which is a 42 column pane less its border. The board and notes have no test that narrow, so I check both at 40 by 6 while building, and post what I find.

## Where it works

It's about the open session, so it joins `aboutOpenTab`: with a float in front it does nothing, or says "That key is for a session, not a tab of a float" in a project's or the global float. With no session open it says "Open a session first". With the keys in a column it splits the open session and the keys stay in the column. From the session's side view they go to the session, as the view would cover the panes.

## The steps other workstreams use

```diff
+// AddPane puts tab on a side of the pane showing at, for a key or a drop. The
+// keys stay where they are. It's false when refused, and the bottom bar says why.
+func (m *Model) AddPane(tab, at string, side layout.Side) bool
+
+// TakeOutPane takes tab out of its split and leaves it running. The next pane
+// gets the keys if tab had them. The bottom bar says it's still open.
+func (m *Model) TakeOutPane(tab string)
```

2F calls the first on a drop, 1E the second for `x`. Neither changes the mode, so the caller ends its own.

## Key

Prefix `s`, action `split-pane`, "split with a tab" in the Session group straight after `v` (side view). The Global and Project groups have no spare line in an 80 by 24 window, and Session does. No direct key.
