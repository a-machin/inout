# 1H Reading back

This document outlines how the user scrolls, selects and copies in one pane of a split while the others carry on. It builds on 0A's panes. Resizing and filling a pane (1E) and keeping splits (1G) are separate work and not in scope.

## What the user sees

A builder is on the right and its main agent, with the keys, is on the left.

1. The user turns the wheel over the builder. It scrolls back, its title says `12 lines back`, and the keys stay in the main agent.
2. The builder goes on printing. The lines the user is reading don't move, and the count in the title goes up.
3. The user types to the main agent. The builder stays where it is, as typing only returns the pane that has the keys to its live screen.
4. The user wheels back in the main agent too. Each pane is now at its own place.
5. The user presses `ctrl+shift+l`. The builder gets the keys, still 12 lines back. The main agent stays on what the user was reading.
6. The next key typed in the builder takes it back to its live screen and reaches its program, as with no split.

## Each pane's own place, or one at a time

| Option | For | Against |
|---|---|---|
| Only one pane can be scrolled back | Nothing new to hold | Wheeling in one pane throws away the place in the other, which is what this is meant to stop |
| **Each keeps its own** | Compare two sessions, or read one and type in another | Up to two screens of rows held for each pane that's scrolled back |

Picked the second.

How it's held:

| Option | For | Against |
|---|---|---|
| One map of places by tab, for every session | One way of holding it | Changes every line that reads the place today (about 60), with or without a split |
| **The pane with the keys as today, and the others' places beside it** | Code for a window with no split doesn't change. The other places are empty without one | A place moves from one to the other when the keys do |

Picked the second: `m.scroll` stays the terminal with the keys, and `m.parked` has the other panes' places by tab.

## Copy mode when the keys go to another pane

| Option | For | Against |
|---|---|---|
| End it, back to the live screen | As changing tab does today | The user loses the place |
| Hold it, cursor and selection too | Nothing lost | Two panes in copy mode, against "one pane at a time", with a frozen screen that looks live |
| **End it, and leave the pane on the lines the user was reading** | Same as going from a session to its side view today | The selection goes |

Picked the third. If those lines are still the live screen, the pane is just live. `ctrl+shift+h/j/k/l` do nothing in copy mode today. Towards another pane they now go there; anywhere else they still do nothing.

Copying ends copy mode and returns to the live screen, as today.

## Clicking

A click that selects nothing returns a scrolled-back session to its live screen today. In a split, a click is also how a pane gets the keys, so the user would lose the place by clicking into the pane they were reading. In a split such a click leaves the pane where it was. With no split it's as today.

A press on a pane that's scrolled back doesn't reach its program, as with no split: what's under the pointer isn't the program's screen.

## A selection dragged past the edge

It stops at the pane's edge and never takes in the next pane's text. It doesn't scroll by itself. My brief said it does at the panel's edge today, but the code only stops there, so scrolling by itself would be new for everyone, split or not. The wheel scrolls during a drag, and over any pane it's for the one the drag started in. Over a column or the decisions strip it's theirs, as today.

## The wheel over a pane without the keys

A program that takes the wheel gets the notch, as when it has the keys. Any other pane scrolls back. The keys don't move, and copy mode in another pane goes on.

## Resizing, adding and taking out

| Option | For | Against |
|---|---|---|
| Keep the place whatever happens to the size | The user keeps reading | Claude can clear its history and print it again at a new width. The place would then be the top of that, which is worse than live |
| **A pane that changes size returns to its live screen, and the rest stay** | As today with no split | Resizing a pane while reading it loses the place |

Picked the second. Adding a third pane below the builder leaves the main agent's place alone. So does taking it out again. Opening the decisions strip makes the panes shorter, so those return to live.

Going to a tab outside the split ends every place in it, as leaving a session does today.

## Line numbers

With `lineNumbers` on `copy`, a scrolled-back pane shows them whether or not it has the keys, so the text doesn't shift sideways when the keys move.

## Left as it is

- A key that goes somewhere other than a pane, such as to a column or the palette, returns the pane with the keys to live first, as today. So going to another pane that way loses the first one's place. The other panes keep theirs.
- The pointer's moves still reach only the program with the keys.
- A float ends scrolling back in the pane under it that has the keys, as today. The other panes keep theirs.
