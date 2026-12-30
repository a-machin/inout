# From a go's card to what it made, and back

The second stage of [several goes at one job](2026-12-30-three-goes-design.md). A card shows what a session says it made, as text. "I built it as a float" isn't the float. So from the compare page you get to what each go made in a key or two: its session's own screen, and the thing itself, run by you from that go's folder.

## What you do

- **`enter` on a card** goes to the go's session, as before.
- **`prefix G`, the key that already goes back from what needs you, comes back to the card**: the same job, the same go, scrolled where it was. The bottom bar has it first, as "back to comparing", and a click on it does the same. It works from any session of the set and from a shell in a go's folder, and lands on that go's card, so you can step from one go's session to the next and come back to the one you're on.
- **`s` on a card**, or its Shell button, goes to a shell in the go's folder, opening one if none is there. When the session said how to run what it made, the command is typed there and **not** entered. You read it and press `enter`, or don't. It works for a go whose session has closed, as its folder is kept.
- The card says the command: "to run it: make demo".

So seeing three goes is `s`, `enter`, look, `prefix G`, `→`, `s`, `enter`. Pressing `s` again goes back to the same shell, with what you ran still there. If the card's command isn't the one typed in it, the bottom bar says so.

## How the command is known

Each session of a set is told, in its first prompt, to end its reply with a line `Run: ` and the one command that shows what it made, when there is one. InOut takes that line out of the reply. It's one line of printable ASCII, 200 characters at most, with nothing in it that a shell runs as something else than it reads as: no `!`, no `^` in front, no `r` or `fc` as a word, which all take a line from its history, and no `#` that starts a comment, as at zsh's prompt what follows runs. One that isn't like that is refused whole and stays in the reply, and so is a command in backticks with words after it. Any other words on that line are taken as part of the command, as the card shows. A reply with no such line gives a plain shell.

The window sends the command with its ask for the shell, so what's typed is what the card showed. If the reply has given another since the card was drawn, nothing opens, and the card shows the new one first. The server waits until the shell is at its prompt, up to 5 seconds, so that nothing in your shell's start-up takes the letters as an answer. If the prompt never says it's there, or you've pressed any key first, nothing is typed and the bottom bar gives you the command. Nor is it typed when the card hasn't shown all of it, as in a low window.

InOut never enters it. There's no setting for that. An `enter` pressed early can't run it unread either: keys pressed while the shell is coming are left out, and once the command is typed, keys and pastes do nothing in that shell until it has been on screen for half a second and it's two seconds since the last enter ([how](2026-12-31-saved-commands-design.md)). The bottom bar says so.

The folder has to be the one that was saved when the go started. If it has become a link to another, no shell opens, and nothing is typed. `s` never goes to a shell that a session opened, as what's at its prompt is that session's.

Token use: nothing unasked. About 25 tokens more go into each session of a set, which only you start or say yes to. No other session gets a word. Low changes nothing, as with the rest of a set.

## Limits, set before building

| What | Limit | Measured on 31 December |
|---|---|---|
| InOut's words in each session of a set | 220 tokens (characters / 4), as before | 171 |
| Text in any other session | 0 | 0 |
| Files read or timers added in the window | none | none |
| From `s` to the command being typed, with a zsh that has nothing in its start-up | half under 1 s | half under 119 ms, slowest 779 ms, over 12, at a load of 11 |

## Our calls

1. **You press `enter`, InOut doesn't ask "run it?" first.** A question and then a key is two steps to say one yes, and in the shell you see the command, the folder and what it prints.
2. **A shell rather than a dev server for each go.** Dev servers for each worktree are on a branch that isn't in main. Once they are, `s` could go to the go's server when the project has one.
3. **No live screen inside a finished card.** `enter` shows all of it, and a card is a third of the width. A working go's card has the end of its screen already.
4. **The way back is the key there already is**, `prefix G`, not a new one. Every direct key InOut takes is one no program in a tab can have. For a single press, give `go-back` one in the settings.
5. **Nothing here starts a set**, or makes one easier to start.

6. **Printable ASCII only.** It leaves out every character that draws as nothing or like another. The price is that a command with an accented file name isn't typed.
7. **No question about what the command then does.** It's your shell and your `enter`, as in any shell of yours, so a script run there can do what you can, InOut's settings included.

## Known limits

- What a command's own program does can't be seen from the line, nor can an alias of yours with the same name.
- Keys the window has held, as when the screen changed under your typing, count from when they reach the shell, not from when you pressed them.
- A shell opened with `inout tab new` from inside a shell doesn't count as a session's, whoever ran it, so `s` can go to one of those in the go's folder.
- Two goes that serve on the same port can't run at once, unless the command takes a port. The second one says so in its shell.
- A shell that doesn't turn on bracketed paste (macOS's own bash) is never seen to be at its prompt, so its command isn't typed and the bottom bar says it.
- With every session of a set closed, a shell opens in the project you're looking at, which may not be the set's. Its folder is right.
