# Copying and scrolling back

Copy mode, what the screen showed earlier, what a shell ran, and commands you keep.

## Copy mode and scrolling back

The wheel scrolls back through a tab's history. Copy mode freezes the view and moves a cursor through it.

In a split, the wheel scrolls the pane under the pointer, and each stays where you left it while the others print or you type in them. Going to another pane ends copy mode and leaves the first on the lines you were reading. Changing a pane's size takes it back to its live screen, and so does opening the decisions strip under it.

| Key (vim on) | Action |
| --- | --- |
| `hjkl`, `w`, `b`, `e`, `{`, `}`, `H`, `M`, `L` | Move |
| `f`, `F`, `t`, `T` then a character | Find on the line |
| `v`, `V`, `ctrl+v` | Select characters, lines, a block |
| `shift+arrows` | Select |
| `y` | Copy the selection (`yy` line, `y$` to line end, `yiw` word, `yip` paragraph) |
| `p` | Pin the selection to the tab (`pp` line, `p$` to line end, `piw` word, `pip` paragraph) |
| `Y` | Add the selection to the tab's notes |
| `o` | Swap the cursor to the other end of the selection |
| `/`, `n`, `N` | Search |
| `q` | Leave |

With vim off, arrows move, `shift+arrows` select, Enter copies, `p` pins, `/` searches and Esc leaves. Copying joins wrapped lines.

In a Claude tab, `[` and `]` go to the previous and next of your own messages, in copy mode and while scrolled back, with vim on or off.

Relative line numbers show beside the terminal only (numbering the shell's lines), in copy mode and when scrolled back, with `›` on the lines where your messages to Claude start. "Line numbers beside a session" in Settings shows them always or never.

InOut turns on mouse reporting, so to select text with Warp's own drag-select hold a modifier key. A plain drag inside InOut selects in copy mode instead. A program that tracks the mouse itself (vim with `mouse=a`, say) gets plain clicks and drags, so hold `shift` to select over one. One that asks for every mouse move also gets the pointer's with no button held, with the keys there or not, and one move past its last column and row when the pointer leaves it.

### Taking something by its letter

The prefix then `h` puts a letter on every link, file, branch, commit and command on screen that InOut recognises. The letters are on the frame at the left, on the row each thing is on, and each thing is lit in the colour of its letter. The rest is dimmed, and nothing moves.

| Key | Action |
| --- | --- |
| a letter | Copy it |
| its capital | Type it into this session, without pressing Enter |
| `+`, then a letter | [Save it as a command](#saved-commands) with a name. `+` again goes back to copying |
| `esc` or `q` | Leave |

The lowest things get the first letters. There are 25, so on a busy screen only the lowest 25 things have one, and the bar says how many there were. It goes by the text alone: a file that isn't there gets a letter too, and one cut short with `…` doesn't. A command takes its whole line, so a file inside one has no letter of its own. To open a link instead, use the links list (the prefix then `l`).

### Rewinding the screen

Scrolling back has what scrolled off the top, but not what was drawn over, and Claude draws over its screen all the time. The prefix then `]`, or "See what this tab showed earlier" in the palette, freezes the tab and steps back through what its screen showed in the last ten minutes. The bar says when each one is from ("40 s ago, 14:03:22").

| Key | Action |
| --- | --- |
| `left` / `right`, or the wheel | A screen back or forward |
| `up` / `down` | 10 seconds back or forward |
| `pgup` / `pgdn` | A minute back or forward |
| `home` / `end` | The earliest kept, the newest |
| Enter | Copy mode's cursor, on the screen shown. A mouse drag copies from it too |
| `esc` | Back to now, or from copy mode's cursor back to stepping |

Nothing you press goes to the program meanwhile, and it carries on. If something else ends it, such as the window changing size, typing pauses first. The prefix goes back to now, so the letters (the prefix then `h`) are for the live screen. A screen that was there for less than a twentieth of a second may not be kept.

Only `esc` goes back to now, and no letter does, so typing at a past screen by mistake doesn't send the rest of the word to the program. Copying goes back to now too, and then typing pauses for a moment, as the next Enter may still have been for the past screen: what you type or paste in the first second goes nowhere, and the bar says so.

A few things to know about leaving:

- `esc` again within 750 ms of the last one is ignored, as it's probably held down or pressed twice. To send the program an `esc`, wait a moment first. That goes for another session you click straight after too.
- If the window stalls for 750 ms while you hold `esc` down, one repeat of it can still reach the program.
- The prefix goes back to now at once. If what you press after it leaves you at the same session or the strip under it, typing pauses for a second, as you may think the past screen is still up. So going into the strip this way and answering straight away loses the first keys.
- The prefix pressed twice goes back to now and sends the prefix to the program, as it does at any other time. Typing pauses after that too, so in tmux, say, wait a second before the next key.

How far back it goes depends on how much was drawn:

| | Goes back |
| --- | --- |
| A quiet tab | Ten minutes |
| One Claude at work | About nine and a half minutes |
| 50 tabs all at work at once | Nearly eight minutes, as they share the room |
| A program that changes every row many times a second | Half a minute or so |

At the earliest screen the bar says how long ago it was, and "the end: earlier ones have gone" when there were others before it.

Past screens can have passwords and tokens on them, so they are only ever in memory: never in a file, a record or a log unless you copy or pin something from one, and agents can't read them. Each goes about ten minutes after it was last there. They take up to 4 MB a tab and 100 MB in all, with the oldest let go first. They also go when you run `clear` or `reset` on its own in a zsh that InOut started, when the tab closes, when its program ends, when you update the tab to the newest InOut and when InOut restarts. Clearing the screen another way (`ctrl+l`, `clear && something`, an alias of your own, over SSH or in another shell) leaves them for their ten minutes. So after clearing a password away, rewind to check it has gone. A window that's showing a past screen when `clear` runs in another window keeps that one up until you step or leave. If the computer's clock is put back by more than a few seconds, they all go.

## What a shell ran

A shell's row in the sessions list shows the last command in it, at the left, and at the right how it went:

| At the right | Means |
| --- | --- |
| `◌3m` | Still running, and for how long |
| `✓ 4s` | It worked, and how long it took. Under a second has no time |
| `✗ exit 1 3m` | It failed, with its exit code and how long it took |

It stays until the next command starts, and the Session block says the same (`✗ npm test · exit 1 after 3m`). A tab you've named keeps its name. Only the program and up to two plain words show or are kept, never flags or anything that could be a password: `mysql -u root -phunter2` is `mysql …`. A name zsh doesn't know isn't shown at all, in case it's a password typed at the wrong moment.

It works in zsh, in shells InOut starts. InOut starts zsh with a few lines of its own that mark where each command starts and ends, then your own files are read as usual, and none of them are changed. Any other shell, one over SSH, one after `exec zsh`, and one that was open before InOut had this just say `zsh` or `bash`, as they always have. To go without it, put `precmd_functions=(${precmd_functions:#_inout_ready})` at the end of your `.zshrc`.

## Saved commands

Each project can keep a short list of commands worth using again, with the parts that change as blanks:

```
npm run publish -- --episode {number} --at {time}
```

**Using one.** Open the palette (`ctrl+alt+p`) and type part of its name. The commands of the project you're in are under COMMANDS IN and its name. `enter` opens the command with a box for each blank, and it fills in as you type.

| Key | Action |
| --- | --- |
| `enter` | Types the command in a new shell, or goes to a blank that's still empty |
| `option+c` | Copies the command as it shows. A blank you haven't filled stays as `{time}` |
| `tab` | The next blank |
| `option+e` | Changes its name or the command, or removes it |
| `option+z` | Puts it back as it was, when a session has changed it |

`option+c` on its row in the palette copies the command as it was saved. When the row hasn't room for all of it, it opens instead, so you can read what you copy.

InOut never enters it: you read it at the shell's prompt and press `enter` there. The shell opens in the folder the form names. That's the folder of the session you're on, or the project's repo. Keys pressed while it opens are left out, and once the command is typed, keys do nothing there until it's been on your screen for half a second, and it's two seconds since your last `enter`, as that one may still be held down. That's so in each window you open on that shell, until you've entered the command in one of them. `ctrl+c` always works. A command with something a shell could take another way, such as a `!`, or a character that isn't on a plain keyboard, isn't typed, and the form says which. You can still copy it. If the shell isn't ready in time, the bottom bar says so, and the form still has what you filled in when you next open it. That's always so in macOS's own bash, which doesn't say when it's ready.

**Saving one.** Press the prefix then `h`, then `+`, then the letter of a command on screen. Give it a name, and put a word in curly brackets wherever a part changes, such as `{number}`. "Save a command to use again" in the palette opens the same form with nothing in it. The same blank twice is asked for once. `${HOME}`, `{a,b}` and `{{name}}` aren't blanks. `{print}` is one, so for awk or jq write `{ print }`, with spaces.

**Agents have the same list.** Ask one to "save that command" and it uses `inout commands save`. What an agent saves or changes says "not used yet" until you've had it typed, copied it from its form or changed the command yourself. A new name alone doesn't count. When one changes a command you had, the form shows both, and `option+z` still puts yours back after you've tried the new one. If a session changes it again after that, it's the one you last used that's kept. Agents can't remove any. A command that didn't come through InOut, as `commands.json` was edited by a program or by hand, says "not used yet" too.

**How it last went.** A row says "worked 3 days ago", or is grey and says "failed yesterday". InOut knows this only for zsh, and only from the shell it typed the command in.

The list is `commands.json` in the project's folder, not in your repo: 50 commands at most, 500 characters each. What you've used of it is in `commands-known/` in the state folder. What you fill in isn't kept with it. (As for any command you run, the shell keeps its history, and InOut keeps the first words of the last one for the shell's row.) A command that looks like it has a password or key in it is refused, so put a blank there.
