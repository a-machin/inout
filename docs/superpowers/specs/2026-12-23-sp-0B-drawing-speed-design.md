# Typing while other panes are busy

This document says how fast a key shows while other tabs on screen are printing, what was slow about it, and what changes.

## What happens today

- Bubble Tea draws the whole window after every message it handles, and writes to the terminal at most 60 times a second. Drawings made between two writes are thrown away.
- The server sends each shown tab's screen at most every 16 ms, so each busy tab can add about 60 drawings a second.
- Each message from the server was handled alone. Several waiting ones didn't share a drawing.
- The server sends screens in the order they were queued, after any other message, with no priority for the tab with the keys. Only tabs on screen are sent.

So once the busy tabs send more screens than the window has time to draw, they queue up. A key gets to its program quickly, but the program's answer joins the back of that queue. On this Mac the window managed about 115 drawings a second, which two tabs printing flat out are enough to pass.

The three commits of the 22 December lag fix (789e1265, 865e3f3c, 7fca1548) are in this branch. They made one drawing cheaper: one kept canvas, no copies of the tab list, a cheap unread count. None of that changes here, and their tests in `draw_cost_test.go` are untouched.

## What is measured

The time from a key reaching the window to the bytes that draw it leaving for the terminal, with the real window, server and tabs, at about ten keys a second, or fewer when a key takes longer than that to show, as the next waits for it. `cat` is the program typed into, so its own share is next to nothing. 0, 1, 2 and 3 other panes print meanwhile.

Measuring only the cost of a drawing would have missed this: a drawing costs the same however many tabs are busy, and it's the queue that hurts. `BenchmarkOutput` still measures that cost.

Two rates:

- **streaming**: 30 updates a second, a new line every fourth. This is an estimate of a Claude writing a long answer, not a measurement.
- **flat out**: 200 lines a second, more than the server's 16 ms limit lets through. No program can send the window more screens, though a bigger or more colourful one costs more to draw, so if the estimate is low the answer is still covered.

The busy tabs are in panes of a real split, made with `SplitBeside`, and the benchmark checks that each one is on screen and printing, before the keys and after them (the check after them came later than the runs below). The first results below are from before panes were merged: there the busy tabs were added to the window's show message, so the window took their screens but didn't draw them.

"Visibly later" is taken to mean more than two frames (33 ms) later at the median than with one busy tab, and in the results with real panes, than with nothing else printing, which asks for more.

## Approaches

| Option | For | Against |
|---|---|---|
| Take every waiting screen into one drawing (picked) | Fixes the queue itself, whatever the number of tabs. Nothing is lost: each screen is still applied, in order. About 20 lines in the window | A drawing can still start just before a key arrives, so a key waits for one or two drawings |
| Send the pane with the keys first | The echo passes the others in the server's queue | Doesn't help on its own: the queue is mostly on the window's side, in the socket and the 256 messages held there |
| Slow the other panes down | Fewer drawings | Panes being watched get jerky, and the right rate depends on the machine |
| Draw only what changed | The cheapest drawing | A large change to `View`, which other workstreams are changing now. Not needed for this |
| Change nothing | No work | Two tabs printing flat out make a key take up to two seconds or more |

## What changes

`listen` in `internal/app/server.go` waits for a message as before. If it's a screen that changes only a tab's rows, it also takes whatever is already waiting, up to and including the first message that isn't one. `serverMsg` carries the earlier screens in `before`, and `update` applies them ahead of the message itself.

It never waits for more to arrive, so with one quiet tab nothing is different.

A screen that names the focused tab moves the window, and `Update` works out where the keys were once per message. So such a screen always ends a batch, as does every message that isn't a screen (agreed with 0A).

## Results with the quicker drawing

On split-panes at 36890a98, which spaces its drawings out and keeps the parts that haven't changed (InOut performance's work, and the likeliest cause of the difference, though other changes came in with it). 24 December 2026, 01:37 to 01:44, 1 minute load average 23 falling to 7. The build from the day before (ef95cc19) and this one ran in turns, three rounds of 40 keys, that one first each time. 81 to 84 tabs open in a 220x60 window. The figures are laid out as in the results below, which are the first column.

| Panes, the others printing | Day before, load 25-34 | Its build again, load 11-23 | With the quicker drawing, load 9-21 |
|---|---|---|---|
| 1 (no split) | 27-29 (35-43) | 22-29 (29-42) | 11-14 (19-21) |
| 2, streaming | 29-31 (41-43) | 24-28 (31-42) | 13-14 (19-20) |
| 3, streaming | 31-34 (49-55) | 24-27 (34-38) | 12-14 (20-23) |
| 4, streaming | 34-45 (56-80) | 27-30 (37-54) | 12-13 (20-21) |
| 2, flat out | 30-38 (47-95) | 27 (35-38) | 13 (21-22) |
| 3, flat out | 43-47 (72-89) | 26-39 (39-70) | 12-13 (20-21) |
| 4, flat out | 49-58 (71-130) | 32-41 (46-55) | 13-14 (22-23) |
| 2, the other scrolled back while it streams | | | 13-14 (19-22) |

- In the scrolled-back runs the pane was 30 lines back, so some live rows still showed at its foot for about the first 3 of the 5 seconds. The benchmark has since been changed to scroll past them all, and to check that earlier lines are drawn.
- Typing beside one, two or three busy panes takes as long as with one session on screen. What's left between them, 1 to 3 ms either way, is at the median, and no more than one pane's own rounds differ by.
- It's between a third and two thirds of what it was, at the median and for the slow keys. That's more than the runs vary by: the new build's slowest round of any case is quicker than the old build's quickest.
- Another session's tests ran on the Mac until about 01:40:30, by its owner's account, so the first three of the six runs (old, new, old) overlapped them. It doesn't change the result: the old build's last round, at load 11 with those tests over, was still slower than the new build's first, at load 21 beside them.
- The window spends 2% of its time drawing with one pane, 4-5% with the others streaming and 7-8% with them flat out. The old build, in the same rounds, spent 11-15%, 29-72% and 50-96%.

One drawing after a line changes in the pane with the keys, the fastest of 20 runs of 40, in ms, load 7:

| Panes | Old, 10 tabs | Old, 80 tabs | New, 10 tabs | New, 80 tabs |
|---|---|---|---|---|
| 1 | 3.4 | 4.5 | 0.30 | 0.34 |
| 2 | 3.8 | 4.8 | 0.55 | 0.58 |
| 3 | 3.8 | 5.0 | 0.57 | 0.60 |
| 4 | 3.8 | 5.6 | 0.60 | 0.63 |

- A second pane adds about 0.25 ms, and a third and fourth 0.02 to 0.03 each. It doesn't grow with the number of tabs, and 70 more tabs now add 0.03 to 0.04 ms.
- The new figures are the `kept` cases, as the real program draws when a session prints. A key, or a new second on the clock, works the columns out again, which costs nearer what a drawing takes with no keeping: 1.4 to 1.6 ms with 80 tabs.

## Results with real panes

On split-panes at d61f3cb5, 81 to 84 tabs open, a 220x60 window, 1 minute load average 25 to 34 as each run started. Three rounds of 40 keys, with and without the gathering in turns. The figures are the range of the three medians, with the range of the three 95th percentiles in brackets, in ms from key to drawn.

| Panes, the others printing | Without the gathering | With it |
|---|---|---|
| 1 (no split) | 27-28 (37-41) | 27-29 (35-43) |
| 2, streaming | 30-33 (49-72) | 29-31 (41-43) |
| 3, streaming | 33-42 (63-114) | 31-34 (49-55) |
| 4, streaming | 37-56 (99-180) | 34-45 (56-80) |
| 2, flat out | 34-36 (55-83) | 30-38 (47-95) |
| 3, flat out | 2415-2694 (2871-3431) | 43-47 (72-89) |
| 4, flat out | 2530-2848 (3038-3476) | 49-58 (71-130) |

- Two panes with the other streaming are 1 to 3 ms later than one at the median in each round, and 1 to 12 ms with it flat out. Neither passes the two frames (33 ms) taken as visible.
- Four panes flat out are 20 to 30 ms later at the median, just under that.
- The slowest keys do pass it at times. Against one pane's 95th percentile in the same round, two panes flat out were 4, 61 and 43 ms later, and four streaming 13, 45 and 36. With 40 keys that percentile is the second slowest key, so it moves about a lot.
- On a Mac this busy, the window spends 13-15% of its time drawing with one pane, 40-41% with a second streaming, 70-78% with a second flat out, 80-87% with three streaming, and 93-99% with two or three flat out. That counts time spent waiting for a processor, so a quieter Mac would have more to spare.

What a pane adds to one drawing (`BenchmarkOutputInPanes`), the fastest of 20 short runs in ms, as this Mac's load (91 as they started, 66 as they ended) moves the rest about. One line changes, in the pane with the keys, and the other panes stay as they are:

| Panes | 10 tabs open | 80 tabs open |
|---|---|---|
| 1 | 4.5 | 5.8 |
| 2 | 5.0 | 6.5 |
| 3 | 5.2 | 6.4 |
| 4 | 5.2 | 6.2 |

- A second pane adds 0.5 to 0.7 ms, and a third and fourth next to nothing more: the panes share the same room, so there's no more text to draw.
- A second pane adds the same 1,800 allocations with 10 tabs open as with 80, so its work doesn't grow with the number of tabs. The times are too rough to show that by themselves. The 70 other tabs add more than any pane does, 1 to 1.5 ms.
- `BenchmarkOutput` has a window with nothing open, and did at the lag fix too. So its 8 ms before and 3 ms after leave out the program's own lines. `panes=1` is the one with them.

## Results before panes

On an M3 Pro shared with other sessions' test runs, 1 minute load average 20 to 40 throughout. Three rounds, before and after in turns, 40 keys each. The figures are the range of the three medians, with the range of the three 95th percentiles in brackets, in ms.

| Busy tabs on screen beside the one typed in | Before | After |
|---|---|---|
| none | 25-29 (36-43) | 26-29 (36-46) |
| 1 streaming | 29-29 (40-43) | 27-31 (42-44) |
| 2 streaming | 29-34 (45-53) | 30-33 (49-67) |
| 4 streaming | 77-1140 (197-2678) | 31-40 (52-114) |
| 1 flat out | 32-35 (48-59) | 31-39 (40-93) |
| 2 flat out | 2044-2493 (2530-2923) | 43-47 (63-95) |
| 4 flat out | 2391-2650 (2948-3167) | 46-50 (64-138) |

What a window with no split can meet, with everything named flat out:

| Case | Before | After |
|---|---|---|
| one session, nothing else | 27-28 (40-40) | 25-29 (38-40) |
| 4 busy sessions that aren't on screen | 26-29 (38-51) | 27-29 (39-48) |
| the session typed in is itself busy | 31-36 (44-88) | 29-31 (46-73) |
| typing in a float over a busy session | 44-171 (93-628) | 50-57 (99-124) |
| the same, with the float's program busy too | 3498-3567 (4016-4276) | 75-95 (127-165) |

- Two streaming panes make typing no later than one, before or after. Two flat out made it about 2 s later, and now about 12 ms, under the two frames taken as visible.
- Sessions that aren't on screen never slowed typing by adding drawings, as the server doesn't send their screens. This changes nothing for them. What they cost the Mac's processors is another matter, and isn't measured here.
- A drawing under a float takes about twice as long, as the window behind is dimmed. That's why the float's figures stay the highest.
- One line of output and its drawing (`BenchmarkOutput`) takes 3.8-5.1 ms before and 4.1-4.8 ms after, with the same allocations, on this busy Mac. The lag fix's own figures were 8 ms before it and 3 ms after.

## Not done

- Nothing here measures Warp's own time to draw, or a program slower to answer than `cat`.
