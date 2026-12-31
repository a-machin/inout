# Saved commands, with blanks

An agent worked out how to release the podcast site once, and every release since starts by asking how it was done. A project now keeps a short list of commands like that, with the parts that change as blanks. The user finds one in the palette, fills the blanks and has it typed in a shell, or copies it. Agents in the project see the same list.

The README's "Saved commands" says what it does and its keys. This is why it's that way.

## The list

`commands.json` in the project's folder, beside its forum (`internal/savedcommands`). One process, the server, writes it. A file that can't be read is never written over. A command that couldn't have been saved, such as one with a hidden character or one that's too long, isn't shown, as another program may have written it. It stays in the file, as it may be the user's. One with no id, or another's, gets its own.

A blank is `{name}` in small letters. What shells and other programs use the brackets for isn't one: `${HOME}`, `stash@{0}`, `{{.Name}}`, `{a,b}`, `{}` and `{ print }`. The form says which blanks it found, so a wrong one is seen before it's saved.

Each change from a window says which text the user was looking at. If an agent has changed the command since, nothing is done to it.

## Typed, never entered

It goes through what types a go's command (`typeAtPrompt`, [from a go's card to what it made](2026-12-31-goes-own-screen-design.md)), so the same holds. It waits for the prompt, a key pressed early is left out, and once it's typed, keys do nothing until it has been on screen for half a second and it's two seconds since the last enter, as the form's own may still be held down. A Mac can be set to wait nearly that long before a key repeats, and a terminal doesn't say that it's a repeat. A window that was stuck can't tell when a key was pressed, so then it asks the terminal what it is, and only an enter that comes after the answer counts. The answer comes in line with the keys. It asks again after any other enter, once the command is back in view. A terminal that doesn't answer twice running, or never has, is taken not to, and the two seconds have to do. Only plain keyboard characters are typed, and nothing a shell runs as something else than it reads as (`internal/shelltext`).

Another window can go to that shell while the command waits, so the server holds the rule and not only the window that asked. The tab's record says there's a command to read. While it does, a key or a paste does nothing unless the window marks it as let through once the command was read there. That's every key, as which ones enter a line is the shell's to say: `^o` and `⌥a` do in zsh. `^c` always goes. It doesn't end the wait, as in a history search it puts the command back. A window is told of the command as it goes to the tab, and again if its key was dropped, so one that hasn't been told can't run it. The shell saying that it ran something ends it, and every window is told. An enter alone doesn't: it can add a line, or be the end of a search or a menu, and leave the command there. A zsh that InOut started says at its first prompt that it marks what it runs (`internal/shellmarks`). If it then says nothing at three enters, something has taken our hook out since, and the third ends it. In a shell that hasn't said so, a marked enter ends it, if what the shell is sent for it is a plain return. A window that draws only part of the shell's screen, as another window's size is on it, hasn't shown the command: a key there has the server give the shell this window's size, and does no more. Coming back to a window from another program counts as an enter there, as one may be held. Only that there's a command is saved, not what it is, so the rule holds over a restart and no password is kept. A window from before this doesn't mark its keys, and has only the server's half second after the typing.

Not covered: InOut dying within a quarter of a second of the typing, before the record is saved. In a shell that doesn't mark what it runs (bash, fish, or a zsh whose `.zshrc` clears our hook), an enter that only picks from a completion menu, or comes after a `\`, ends the wait for every window. In zsh `⌥a` runs the line and leaves a copy at the prompt, which nothing guards. After `^c`, each enter still needs its two seconds until the shell has run something. A held key other than enter waits only the half second and the terminal's answer. When the command has been cleared and the screen too, a window that goes there keeps keys back for about five seconds, as it looks for the command first.

- It's always a new shell. One that's open may have something half typed at its prompt.
- The form has the whole command at its top. In a window too low for that, nothing is typed.
- Enter with a blank still empty goes to the blank.
- When it can't be typed, the form says why before enter is pressed. When the shell isn't ready in time, the bottom bar says so. The form doesn't come back by itself, as the user may be typing in that shell, but it has what was filled in when they next open it.

## What an agent wrote

A command from `inout commands save` is marked as that session's until the user has had it typed, or copied it from its form. Copying it from its palette row opens the form first, and nothing is typed or copied until the form has been up for 0.4 seconds, as enter may have been pressed twice. An agent changes one that's there only with `--replace`. What the user had is shown and kept, also after they've used the new one, until they put it back or write their own. If a session changes it again after that, the one they last used is kept. Agents remove none.

An agent can also write the file itself, as it can any file in the project's folder. So InOut keeps each command as the user last wrote or used it in a file of its own, `commands-known/<project>.json` in its state folder. One in the list that isn't the same there, by name and text, is marked "not used yet", and what the user had is shown and can be put back. With no record, as when a project comes from another computer, all of them are marked until they're used. This tells what the user has seen from what they haven't. It's no lock: a program running as the user could write the record too, or take a command out of the list. A palette row that cuts a command opens it, all of it is seen before it's typed or copied, and the user still has to enter it.

## Secrets

What's typed in a blank is sent to the server to be typed, and isn't kept with the command. The shell keeps its own history, and InOut keeps the first words of a shell's last command for its row, as for any command, leaving out what follows a word like token. A command that looks like it has a password or key in it is refused, for the user and for agents, and the answer doesn't repeat it. `--token {token}` and `--token $TOKEN` are fine. So are a commit's hash and `ssh://git@host`. `-phunter2 {db}` and `$(echo -n sam:hunter2 | base64)` aren't, as the secret is written there beside what's asked for. This goes by how secrets look, so it can miss one, and can refuse one that has none.

## How it last went

Shells that mark their commands (zsh) say what ran and how it ended. The first command to run in the shell after one was typed there is taken to be it when its first four words are the same, and its end is noted as worked or failed. If the user changed something after those, it still counts. A shell doesn't say the words of a command it doesn't know, so an unknown one straight after is taken to be it, and failed. `ctrl+c` counts as neither. If the server restarts in between, nothing is noted.

## Our calls

- Only the project the window is on is listed, so it stays that project's own short list.
- The last used come first.
- The top level has no list.
- `+` in the letters is a switch, so all 25 letters stay as they were.
- It has no key of its own: the palette is one already, and each new one is taken from every program in a tab.

Token use: none unasked. No session is told about the list, no model is called and there's no new MCP tool. `inout commands list` answers the agent that runs it, at most 50 commands. Low changes nothing.

## Limits, set before building

| What | Limit | Measured |
|---|---|---|
| Keys to a command in a shell with two blanks filled, beside what's typed | 5 | 5 |
| Keys to the filled text copied | 5 | 4 |
| Keys to copy it as it was saved | 2 | 2, or 3 when its row hasn't room for all of it or an agent's hasn't been used |
| Text added to any session unasked | 0 | 0 |
| File reads or timers in the window | none | none |
| From the palette opening to the rows, with 50 commands | half under 50 ms | **17 ms** by the prefix then `:`, 25 with a fresh row's letters typed too, n=24. **Missed by `⌃⌥p` in tmux: 68 ms**, 81 with the letters. All at load 24. The difference is about the 50 ms the terminal library waits after an escape byte, which is how tmux sends `⌥`. The list isn't what costs it |
| From enter to the command being typed | half under 1 s | 0.13 s, worst 0.15, n=9 |
