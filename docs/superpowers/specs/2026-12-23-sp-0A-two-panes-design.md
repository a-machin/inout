# 0A Two panes

This document outlines how the session panel shows two or more existing tabs at once, with one of them getting what the user types. Adding a tab from the window, resizing, keeping splits after a restart and scrolling a pane without the keys are separate work and not in scope.

## What the user sees

```
+ shop > builder ----- keys go to the program ++ shop > main agent ------------------+
| blue border: typing, paste and the cursor   || dim border and title: live, but     |
| are here                                    || a key never reaches it              |
+---------------------------------------------++-------------------------------------+
```

- Going to any tab of a split shows the whole split, that tab with the keys. Going to a tab outside shows it alone, and the split is there on the way back.
- `ctrl+shift+h/j/k/l` and prefix arrows go to the next pane that way, and from the outermost pane on to the columns as today.
- A click in a pane gives it the keys, and its program gets the click.
- A tab that closes leaves its pane's space to the rest.

## The split's shape

| Option | For | Against |
|---|---|---|
| Columns, each with stacked panes | Flat, short code | Can't put one wide pane over two side by side, which dropping a tab on the top of a pane asks for |
| A list of rectangles in percent | Drawing is trivial | Closing or resizing one means working out who its neighbours were |
| **A tree of rows and stacks, a share for each child** | Any side of any pane can take a new one, and closing gives the space to its siblings | A little recursion |

Picked the tree: `layout.Panes`, a plain value with JSON tags. A leaf has a tab, a group has at least two children and never a child group going the same way, so the same arrangement always has the same tree. Every change returns a new value. `Rects` shares out a rectangle by the children's shares, giving each its minimum first, so shares that no longer suit a smaller window never make a pane too small.

## The tab with the keys, and the tabs on screen

| Option | For | Against |
|---|---|---|
| A new field for the pane with the keys beside `focused` | `focused` could go on meaning "on screen" | About 120 of its 143 uses mean the keys or the place in the project tree, and every one would have to change |
| **`focused` stays the tab with the keys, and the panes come from the split holding it** | Those 120 stay as they are. The 23 others are drawing and sizes | What's drawn has to ask for the panes |

Picked the second, having sorted every use. The model holds `splits`, and the split on screen is the one `focused` is in. So there's no second place saying what's on screen, and decision 3 (what going to a tab does) is one function, `splitWith(tab)`. If the user wants "the tab takes over the pane" instead, that's the function to change.

Moving to another pane is going to its tab, with everything that already does: copy mode ends, a strip gives the keys back, column 2 follows its project.

**Pop-ups** such as an offer or the pins stay over the whole panel, not the pane, as a pane of 42 columns is too small for some.

**The side view** covers the panel when the user goes to it, as it does in a window with no room beside the session.

**The strip** runs along the bottom of the whole split, not inside a pane, and shows the decisions of the pane with the keys, saying whose they are. Inside a pane its rows would come out of that session's height, so every move between panes would resize two programs. Its closed row stays for as long as the strip's program runs, whichever sessions have decisions: the plugin only says how many rows a session wants once that session has the keys, so waiting to be told would resize every pane on the first move to one. A split only shows when its panes fit above that closed box. Opened, it takes no more than leaves every pane its least. A click on a pane from inside the strip only moves the keys, as closing the strip moves the cells under the press.

**Copy mode** in the pane with the keys stays on when another pane goes and this one keeps its size. When the size does change it ends, as with any resize, and the next keys are held as they are when a tab closes, so a `y` meant for copying doesn't answer the program.

**Down** goes to the pane below, and from the bottom pane to the strip, as that's the order they're in on screen. The strip's own key goes to it from any pane. From inside the strip, down is the strip's program's, as today. Left and right go to a pane that way, and otherwise to the blocks as today.

**Two panes that way** (one pane beside a stack of two): the keys go to the one sharing most of the edge, or the first when it's within a row, so that halving an odd height doesn't decide it.

## What the show says

Today the server takes `Shown[0]` as the window's own tab, and a `Focused` that isn't first as a float over it. So a pane with the keys that wasn't first wouldn't be followed to its project, and an agent's goto to the first pane would do nothing.

| Option | For | Against |
|---|---|---|
| Panes in a fixed order, and teach the server a third kind of focus | Nothing is reordered | Follow, remember, goto, closing and notifications all change |
| **The pane with the keys first, then any float and strip, then the other panes, each marked `pane`** | All of those keep working | The order changes when the keys move, which the window must not take for a resize |

Picked the second. Same sizes in another order make the server resize nothing and send no full screen.

The other panes come in the order they'd take the keys: those after it in the split, then those before it, nearest first. When the tab with the keys closes, the server and the window both go to the first that's left, so they agree. In a window too narrow for the split there are no panes in the show, and closing goes to the next tab in the project as today.

A goto to a pane uses that pane's size, not the size of the one with the keys, so its program isn't resized twice. A float showing a tab that's also a pane is the one that sizes it.

## Typing

The user going to another pane, by key or click, holds nothing: they asked, and they can see both. When the pane with the keys closes by itself, or an agent's goto moves the keys to another pane, the next keys are held as they are today when the session on screen changes. Both already follow from `focused` changing.

A program that got a mouse press keeps the drag and the release wherever the pointer goes, as today, so a drag never reports to a second pane. A wheel notch over a pane without the keys does nothing until 1H decides what it scrolls.

## The same tab in a second window

A tab has one size: that of the window that last showed it or typed in it. The other window goes on showing the tab at that size. A pane always cuts to its own size and pads what's missing, so a wider screen never draws over its neighbour, and a smaller one leaves blank space. Splits are held by each window until 1G, so a second window shows the tab alone.

## A pane without the keys

Its border is grey and its title muted, where the pane with the keys has the blue border. With `frames` set to the default, a pane without the keys is drawn as every other block is: its title on a thin line, one line down its right, and blank cells where the rest of its border would be, so nothing changes size and there's a line between any two panes. It doesn't say "keys go to the program". The cursor is only in the pane with the keys.

## Adding one

`SplitBeside(tab, at, side)` puts tab on a side of the pane showing at, halving that pane's share, and says why when it can't: no room, or the tab isn't one that can be a pane. A tab already in a split leaves that one. It doesn't move the keys. `LeaveSplit(tab)` takes one out. Nothing in the window calls either yet.

## Sizes

`layout.PaneMinW` is 42 and `layout.PaneMinH` 8, border included. A split that doesn't fit shows only the pane with the keys, at the whole panel's size.
