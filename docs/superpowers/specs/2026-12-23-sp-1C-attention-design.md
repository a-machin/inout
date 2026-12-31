# 1C Attention with panes

This document outlines what a session in a split gets told, and what the user gets told about it, when it's on screen but another pane has the keys. Example used throughout: a main agent on the left with the keys, and a builder on the right.

With no split, nothing here changes anything except the half-typed fix, which applies to every session.

## Three questions, not two

| Question | True for the builder's pane | Used for |
|---|---|---|
| Does a window have the keys in it, or in a float over it? (`windowsOn`, as today) | No | Offers, pop-ups, inputs, flags, side views, what plugins are told |
| Would typing into it get in the user's way? (new, `heldByWindow`) | No | Forum wakes |
| Can the user see it? (new, `paneSeen`, only ever true for a pane without the keys) | Yes | Desktop notifications |

`shownInWindow` stays as it is, for what mustn't happen to anything on screen: archiving its project, restarting it fresh, closing a duplicate board.

| Option | For | Against |
|---|---|---|
| Widen `windowsOn` to count panes | One change | Offers go to a window that drops them, and an agent asking for the notes from the builder's pane would take the user's keys out of the main agent |
| Narrow `shownInWindow` to leave panes out | Wakes just work | A project could be archived, or a harness restarted, while the user is looking at it |
| **Leave both, add the two small ones above** | Every place that isn't named below keeps its meaning | Two more functions |

Picked the last.

## Forum posts

A tab is held when some window shows it other than as a pane without the keys. A float over it, a page and a covered window count as they do today. `mayWake`, the check just before typing, and both retries ask that instead of "is it on screen".

**The keys move.** Today a waiting post is tried again when the tab leaves the window. With panes it never leaves. So each show compares what the window held before with what it holds now, and tries every tab it let go of. An agent's goto does the same comparison itself: the server swaps the two panes before the window answers, so the show that follows has nothing left to compare.

**Asleep.** A builder that is asleep and opened as a pane without the keys is woken by being shown, and is given its waiting post once it is at its prompt.

**The keys come and go during a wake.** A wake that finds the tab held as it's about to type gives up, and a retry in that moment skips the post as already on its way. So giving up for that reason tries once more if the tab isn't held by then. Not for any other reason: a Claude suspended with ctrl+z would be tried for ever.

**Two windows.** If the builder is a pane in one window and has the keys in another, it's held. When the second window leaves it, the post goes in, though the first still shows it.

**No wait after the keys leave.** A wake is one paste and an enter in the tab's own queue, so the user's letters can't land in the middle. If the user clicks back a moment later, what they type goes in the empty prompt box after it. A delay would add a timer and only move that moment.

## Half typed

`Draft` is worked out from keys and never read off the screen. Being on screen hid a fault in it, which could send words the user hadn't sent. It can already happen when the user leaves a tab, and panes make it likelier.

**A prompt that registers late.** The user queues "also run the linter" while the builder works, then types half of another line. When the builder takes up the queued prompt, its hook says "a prompt was sent" and the mark is cleared, though the half line is still there. The next post would be pasted after it and sent. So the hook clears the mark only if nothing has been typed since the last enter. Enter with any modifier counts here, as Claude can be set to send with another one.

InOut swapping its server in between makes no difference: a mark that was kept over the swap stays until the next enter. The cost is for someone who sent with ctrl+enter just before a swap, whose posts wait until their next enter.
The other fault, a key queued a moment before it was marked, was fixed in batch-5 while this was being written: the mark is now set in the queue, just before the key goes to the program.

**Answering a question.** Half a line is typed, then Claude asks for permission, and the user presses enter on "Yes". That enter answers the question, and the half line is still under it. So a key that answers a question neither sets the mark nor clears it.

Left alone: text erased with backspace or ctrl+u still counts as half typed until enter or ctrl+c, so a post waits longer than it needs to. The other way round, text that arrives without being typed (up arrow for an old prompt, tab to accept a suggestion) isn't counted. A server that reads keys can't know what either did.

## What the user is told

| What happens in the builder's pane | The user gets | Why |
|---|---|---|
| It finishes, or asks for permission | No pop-up in the window. Its title shows ● and turns purple if it's asking | A pop-up saying what's in view is noise |
| The same, desktop notification | None if the user has used InOut in the last minute, otherwise one | See below |
| It flags itself (`inout look`) | The flag lights: ✦ and a purple title, counted as waiting, and `ctrl+shift+g` goes there. The line shows and the flag goes out when the keys get there | Clearing it because it's on screen would lose the line |
| It offers a file, or a plugin opens a pop-up or input box about it | Waits until the keys get there | It would take the keys from what the user is typing |
| A plugin says a line about it in the bottom bar | Nothing, as for any tab the user isn't on | The bottom bar is about the pane with the keys |
| A plugin's own pop-up notice about it | It shows | What it says isn't in the pane |
| Its agent asks to open the notes or a space | Refused, saying the keys are in another pane | It would move the user. Today's answer, "no window is showing that tab", would be untrue |
| It opens a side view | Told it's not on screen. It shows when the user goes there | Decided 8 |
| A plugin asks if it's `shown` | No | `docs/plugins.md` defines it as a window being on the tab, and `window/focus` says when that changes. It would go stale otherwise |
| It's a finished improver run | Stays open while on screen | Closing it would take away the pane the user is reading |

**Desktop notifications.** The brief leaned to none for any pane in view. Walked through: the user splits the panel, goes to the browser for 20 minutes, and the builder asks for permission. Without a split that sends a notification today. With none for panes, splitting would silence it. The server isn't told when the terminal app loses focus, but it does know when the user last used InOut, so that decides. A minute is what the updater already takes as "stopped typing". The tab with the keys keeps today's rule: none.

**Under a float.** A float covers most of the split, so while one is open its panes get pop-ups and notifications like any tab that isn't in view. For wakes it makes no difference.

**The title.** It shows the symbol the tab list shows, in the same purple, so the two always agree, and a colour isn't the only sign. The border stays grey: only the pane with the keys has a lit one (decided 12), and purple there would be drawn as a full frame. A working or finished pane keeps its plain title.

## Not in scope

- Telling the server when the terminal app loses focus.
- Two windows showing one tab at different sizes, which can resize it back and forth. It's in 0A's spec.
