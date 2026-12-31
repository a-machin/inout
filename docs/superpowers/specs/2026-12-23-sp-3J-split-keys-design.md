# 3J Split keys

This document outlines quicker keys for the things the user does most with a split. The steps themselves (adding, taking out, resizing, swapping, filling) are built already, and everything that works today keeps working.

## The ten things

Presses count the prefix as one, and shift or ctrl held with a letter as part of that press. Counting shift as a press of its own adds one to `M`, `%`, `"`, `+`, `F`, `!`, `{` and `}`. The last tab's key was `^` at first, as in nvim, and became `-` so the one the user is likely to use most needs no shift.

| # | What the user wants | Today | Presses | New key | Presses |
|---|---|---|---|---|---|
| 1 | Put the tab they were just in beside this one | prefix `s` `enter` `enter` | 4 | prefix `-` | 2 |
| 2 | Put this project's main agent on the left | prefix `s`, find it, `enter` `h` | 5 or more | prefix `M`, and again to take it out | 2 |
| 3 | A new shell beside this session, or below | prefix `t`, then prefix `s` `enter` and a side | 6 | prefix `%` (right), prefix `"` (below) | 2 |
| 4 | A new Claude beside this session | prefix `c`, then prefix `s` `enter` and a side | 6 | prefix `+` | 2 |
| 5 | Go to the pane that way | `ctrl+shift+h/j/k/l` | 1 | the same | 1 |
| 6 | Go back to the pane they were last in | `ctrl+shift` and the right direction | 1, or 2 across three panes | prefix `;`, without working out where it is | 2 |
| 7 | Fill the panel with this pane, and back | prefix `Z` `z` `esc` each way | 4 | `ctrl+alt+f`, or prefix `F` | 1 |
| 8 | Make a pane three steps wider | prefix `Z` `l` `l` `l` `esc` | 6 | `ctrl+alt+h/j/k/l`, held | 3, or one hold |
| 9 | Swap this pane with the one beside it | prefix `Z` `L` `esc` | 4 | prefix `{` or `}` | 2 |
| 10 | Take this pane out | prefix `Z` `x` `esc` | 4 | prefix `!` | 2 |

One extra: prefix `=` makes the panes even again. Undoing a resize by hand takes as many presses as making it.

Putting any other tab beside this one is still prefix `s`, as it needs a name.

## Where the keys come from

InOut's own habits first, then tmux's, then nvim's.

| Key | From |
|---|---|
| `%` `"` `;` `!` `{` `}` | tmux's own keys for the same things |
| `-` | `cd -` and `git switch -`, which go to the last one. tmux has no key for this, and nvim's `ctrl+w ^` needs shift. Some people set tmux's `-` to split below, but the user's tmux settings bind no keys |
| `=` | nvim's `ctrl+w =` |
| `M` `F` `+` | Main, Fill, and "add one". There's no habit to follow |
| `ctrl+alt` and a letter | `ctrl+shift+h/j/k/l` goes to a pane, and `ctrl+alt+h/j/k/l` moves its edge |

Differences to know about: tmux's `z` fills the panel, but here it hides the columns and stays that way. tmux's `!` goes with the tab it takes out, while here the user stays with the split, as `x` does while arranging.

## Options weighed

**Last tab and main agent: one key or two?**

| Option | For | Against |
|---|---|---|
| One key: the main agent in a builder, else the last tab | One thing to learn | What it adds depends on where the user is. In a builder there's no quick way to add the last tab |
| **Two keys** | Each always does the same | One more key |

`M` puts the main agent on the left, or above, right or below when there's no room there. Pressed again it takes it out, as InOut's other keys for the main agent go there and back. In the main agent itself it says so and does nothing: prefix `-` is the one to use from there.

**New Claude: one key or two sides?** One. tmux has no habit for it, and a second key would need remembering. It goes on the right, or below when there's no room there, then left, then above. `%` and `"` name a side, so with no room there they say so rather than going elsewhere.

**Resizing without a mode**

| Option | For | Against |
|---|---|---|
| **`ctrl+alt+h/j/k/l`** | One press a step, and can be held. Free in InOut, Claude Code, nvim and zsh's vi mode | zsh's emacs mode uses `h`, `j` and `l`. Needs a terminal that sends option as alt |
| `alt+h/j/k/l` | Easier to reach | On a Mac, Warp types ˙∆˚¬ |
| `alt+shift+h/j/k/l` | | The same, and zsh uses two |
| prefix, then keys that repeat for half a second (tmux) | Works in every terminal | A letter typed too soon after resizes instead of being typed |
| `ctrl+alt+arrows` | | They move a tab in the list |

**Filling with one press.** `ctrl+shift+f` was the other choice, but Claude Code may use it for a search (I haven't checked that). `ctrl+alt+f` is used by none of the four, and sits with the resize keys.

**A Split group only while there's a split?** No, it's always in the prefix menu. The first five keys are for making a split, so they'd have to be somewhere else without one, and lines that come and go are harder to learn. It also keeps the menu, help and README the same list.

## Not taking keys from programs

The five `ctrl+alt` keys are InOut's only while the session is in a split and has the keys itself. In a session with no split, a float, a column or the decisions box they go where they went before. So someone who never splits loses nothing, and zsh in emacs mode still has them. In a split, the prefix first sends one through, as with every direct key.

In a split they're taken even when nothing can change (the pane is as small as it goes, or fills the panel), and the bottom bar says why. Otherwise a held key would resize and then start deleting words.

Two more places where InOut keeps what's typed and sends it on later: after something ended under the user's typing, and while a new tab is on its way. A pane key pressed then is dropped, never kept, when the program it would reach is in a split.

With no split, the prefix then one of the five says it does nothing, as before. In a split it sends the key to the program.

They can be changed with `keys` in `settings.json` like the other direct keys. So can the ones after the prefix, by the same names (`{"split-with-last": "prefix @"}`), and giving `-` or `M` to something else takes it from the split key. If the user has already given one to a plugin's command, the plugin keeps it.

### Terminals that send the same thing for two keys

Without the newer key reporting, `ctrl+alt+h` is sent as esc then ctrl+h. VS Code's terminal and Ghostty send `ctrl+alt+backspace` as that too with it off, and InOut can't tell which was pressed. In a split, deleting a word would then move an edge.

So the four resize keys are InOut's only once the terminal has said it names every key, which InOut asks as its window opens. Until then they're the program's, `j`, `k` and `l` too, as they'd be little use without `h`. Prefix `Z` still resizes. `ctrl+alt+f` works in every terminal that sends it, as nothing else is sent that way.

None of option+backspace, option+enter or shift+enter reaches any of the five, in any terminal checked. This is from the terminals' source and InOut's own decoder, not from pressing keys:

| Terminal | option+backspace | option+enter | shift+enter | ctrl+alt+backspace |
|---|---|---|---|---|
| Warp, iTerm2 and Ghostty, naming keys | itself | itself | itself | itself |
| Warp on Linux, not naming them | alt+backspace | alt+enter | enter | alt+backspace |
| Ghostty, not naming them | alt+backspace | alt+enter | itself | **ctrl+alt+h** |
| VS Code, not naming them | ctrl+w | alt+enter | alt+enter | **ctrl+alt+h** |
| tmux | alt+backspace | alt+enter | enter | **ctrl+alt+h**, if the terminal round it sends that |

Warp answers InOut's question, so the resize keys work there. tmux doesn't, even when it could tell the keys apart, so inside tmux it's prefix `Z`.

## What each says when it can't

| Case | What the bar says |
|---|---|
| No session open | Open a session first |
| `F` `!` `;` `=` `{` `}` with no split | This session isn't in a split |
| Adding with no room | No room for another pane |
| `=` `{` `}` or a resize while a pane fills the panel | This pane fills the panel |
| The same in a window too small to show the split | No room to show this split |
| `-` with nowhere to go back to | No previous session to put here |
| `M` with no main agent open | This project's main agent isn't open |
| `M` in the main agent | This is the main agent |

A tab that `-` or `M` brings from another split leaves that one, and the bar says so.

## A new tab in a pane

The window asks for a tab opened from this session, so it has the same project and folder even while column 2 lists another project, and remembers which pane and side it was for. When the server says which tab it is, the window adds it there and gives it the keys. What the user types meanwhile is kept for it, as now. If the pane it was for has closed or the room has gone, the tab opens on its own and the bar says why.

## The pane before this one

Prefix `;` goes to the newest pane of this split the user has had the keys in, and pressing it again comes back. Boards and notes count, which the recent sessions leave out. Each window keeps its own list, up to 20, not saved. If the user hasn't been in another pane of the split yet, it goes to the next one, so it works straight after `M`.

## Moving from a pane that fills the panel

`ctrl+shift+h/j/k/l` and prefix `;` go to the hidden panes too, which shows them all again. Before, the four did nothing there, or left the panel for column 2 with a pane hidden on that side.

## The prefix menu at 80 by 24

The Split group has seven lines, with split and arrange moved in from Session and View:

```
SPLIT
s      split with a tab
- M    last tab, main
% "    new shell beside
+      new Claude beside
F ! =  fill, out, even
; { }  last pane, swap
Z      arrange panes
```

"new Claude beside" is 17 letters and the limit is 16, so it's "Claude beside" in the menu. At 80x24 the blank lines between groups go when that's what makes everything fit. When that isn't enough, as with a plugin's own keys added, the groups run on from one column to the next, with the title repeated at the top.

## In the code

`internal/app/splitkeys.go` has the steps, which call `AddPane`, `TakeOutPane`, `resizePane` and `rearrange`. `m.direct` is `Keymap.Direct` less the pane keys where they aren't InOut's, and everything that decides whether a program gets a key asks that.

## To check in Warp

From Warp's source, its Mac and Linux versions send `ctrl+alt` with a letter. Nobody has pressed them there yet. Older KDE versions lock the screen on `ctrl+alt+l`, and Rectangle's "recommended" shortcuts use `ctrl+alt+j`, `k` and `f`. In a terminal that sends neither, prefix `Z` and prefix `F` do the same.
