# Old terminal questions aren't answered twice

23 December 2026.

Programs ask their terminal things: what it is, where the cursor is, what colour the background is. InOut answers into the program's input, as terminals do. After InOut restarts, or a tab moves to a newer build, it rebuilds the tab's screen from output its holder saved, and those old questions are in it. InOut answered them all again, into a running program, as if someone had typed. In a test, typing `keys!` just after a restart reached the program as `ke`, eleven old answers, then `ys!`.

Now a program that was already running gets no answer to a question in the saved output.

## How it knows

`term.Attach` takes one more argument, `justStarted`, as it can't tell for itself:

| Caller in `internal/server/restore.go` | justStarted | Why |
|---|---|---|
| `launch` | true | InOut started the program a moment ago. Its first questions may be saved before InOut is attached, and nobody has answered them |
| `bringBack` | false | after a server restart, a tab's move to a newer build, or a lost connection |
| `attachWaiting` | false | closing tabs the server hadn't reached yet |

The saved output is the first Output frame a holder sends. Everything after it is live, and answered as always.

## What is dropped, and what isn't

Everything the emulator sends goes through one pipe: answers, and also keys, pastes, focus and mouse reports, and the new size for a program that asked to hear of it. All but the answers are sent with the terminal's lock held, and the saved output is applied with it held too. So whatever comes out while saved output is applied is an answer, whichever question it's for: device attributes, terminal status, cursor position, modes, kitty keyboard flags, the three colours, window size. x-vt answers nothing about the clipboard. A key pressed meanwhile waits for the lock and is sent after.

`pumpInput` reads the pipe on its own goroutine and drops what it reads while `replaying` is set. Setting that alone isn't enough: a write to the pipe returns when its bytes have been read, which is before `pumpInput` has looked at the flag. A key sent just before could be dropped, or the last answer sent. So `applySaved` makes an empty write to the pipe before setting the flag and before clearing it. An empty write is only taken by the next read, when the one before has been dealt with.

`replaying` only changes with the lock held, so a handler registered on the emulator can go by it. The status signal (OSC 7501) will need that.

## Questions that are hard to place

- **Asked while InOut's server was down.** It's in the saved output and nobody has answered it, but it looks the same as one that was. It isn't answered. Most programs wait a moment for an answer and go on without, but one with no time limit waits until something is typed. The holder could tell them apart by noting how much it had saved when the last server left. That's a change to the holder, for if this turns out to matter.
- **Asked while a tab moves to a newer build, or its connection is lost.** The same, though the server is up: between the old connection closing and the new one there's nobody to answer, and an answer already on its way can be lost. Before, the replay answered these. So a program started in a shell tab in that moment can miss the answer to its first question, and one that asks for kitty keyboard flags may do without them until it's started again.
- **Asked as a program starts, if the server stops, or the first connection drops, before it's answered.** The same.
- **Cut in half by the end of the saved output.** The rest comes live, so it's answered then. The exception is a colour question cut inside its two-byte ending (`ESC \`), as x-vt acts on the first of the two: that one is taken as old.
- **Cut in half by the start of the saved output**, once that has passed 8 MB. What's left isn't a question any more, so nothing answers it. It had its answer when it was asked.
