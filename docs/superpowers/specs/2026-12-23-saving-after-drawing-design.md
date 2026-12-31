# Saving what the window remembers, after the drawing

This document outlines how the window saves `app.json` (the sessions last visited, the notifications read, the headings folded) without holding up a tab switch.

## What happened before

Going to another tab saved the file twice, each time reading it, writing a new copy and renaming it. It was all done while the key was handled, and nothing is drawn until that's over. In a trial at 12 tabs, with other tests running, the two saves with their reads were most of the time the window took over the key: 14 ms quiet and 27 ms with sessions printing (p50), 73 and 114 ms at p95.

## Approaches

1. **One save a moment later, off the window's own thread (my pick).** What's to be saved is kept, and a timer writes everything asked for by then.
2. The same as a Bubble Tea command. Its messages would each cause another drawing, for something that changes nothing on screen.
3. Keep the file open and write in place. Quicker, but a crash could leave half a file.

## The rules (`statesave.go`)

- Every write to `app.json` goes through the window's one `stateSaver`, one at a time and in order.
- A save is made 0.3 s after the first thing asked for. Several switches in a row make one save.
- What's asked for is a copy, so the save never reads the window's own state.
- The file is read just before it's written, and only what changed in this window is changed in it. Folds are saved heading by heading: with two windows, one's old list can't undo what the other folded. When both change the same heading, the later save wins.
- A save that fails is logged, and its visits and read notifications are saved with the next one. The sessions visited go after any another window has visited since. Its folds are dropped: another window may have changed the same heading since, and an old fold coming back is worse than losing one.
- With no file, or a broken one, everything the window remembers is written. A file that's there but can't be read is left alone, and tried again.
- What's waiting is saved when the window ends: the user leaving it, a signal to stop, or the terminal's window closing. If it's killed or crashes, up to 0.3 s is lost.
- An install replaces the server, not the window, so nothing is waiting on that.

It's on in the real program (`NewPaced`). A bare Model in a test saves at once.

One unlikely case is left as it is: two windows saving at the very same moment can lose one's fold, as nothing locks the file between them.

## How we know it's right

- A switch, a fold and a notification being read touch the file no times while they're handled, then once for all of them. That's a count, so a busy Mac can't change it.
- Two windows changing different headings, and the same one.
- Each way of ending, in a process of its own.
- The tests are run with the race detector.

## Not in scope

The window still reads `app.json` as the notifications open, to have what another window has read.
