# Grab letters

Press the prefix then `h` and every link, file, branch, commit and command on screen that InOut recognises gets a letter. The letter copies it. Its capital types it into the prompt of the session you're in.

The user's yes had a condition, which this is built round: "if the letters are in the gutter and easy to know when you're about to select it".

**Status:** written, not compiled. The parts marked "to try" are settled once it runs.

## What you see

```
 ╭ Recipe app › Login page ──────────────────── pick a letter ╮
 │                                                            │
sd  The fix is on [fix/login-timeout], commit [4f1c09e].       │
 a  It changes [src/login/form.ts:88].                         │
 │                                                            │
 ╰────────────────────────────────────────────────────────────╯
  Grab  a-z copy · A-Z type it in · esc leave
```

- **The letters are on the frame,** just left of the text, on the row each thing starts on. The text doesn't move, and the program isn't resized.
- **Each thing is lit where it is,** as dark text on a block of colour, and its letter is the same colour. The rest of the session is dimmed, so what's lit is what can be taken.
- **Two things on a row** have two letters, in the order the things come, each in its own colour. In the picture `s` takes the branch and `d` the commit.
- **What's lit is exactly what's copied,** line number included: `src/login/form.ts:88`.
- **A thing that wraps** is lit on both rows, with one letter, on the first.
- The view is frozen while the letters are up. What the program prints meanwhile shows when they go.

## Keys while the letters are up

| Key | Does |
| --- | --- |
| a letter | Copies that thing. The bottom bar says "Copied fix/login-timeout" |
| its capital | Types it into the session, without pressing Enter, and goes back to the live screen |
| `esc` or `q` | Gives the keyboard back |
| the prefix | The same, and starts a shortcut |
| anything else | Nothing. It never reaches the program |

A click puts the letters away too. If they go by themselves, as the session closed or changed size, what you type next is held for a moment, as it was meant for a letter and not the program. A side view or a plugin's float that opens by itself waits until you're done. A letter that isn't in use says so and leaves them up.

## What it recognises

| Kind | What counts |
| --- | --- |
| Link | `http://` and `https://`, and `localhost:5173/map` |
| File | A path with a slash and an ending, with or without `:88` or `:88:3`. A full path (`/srv/recipes` or `~/recipes`) without an ending. A name on its own when its ending is one of a list (`form.ts:88`, `README.md`) |
| Branch | What git prints around one (`On branch x`, `[x 4f1c09e]`, `git:(x)`, `origin/x`, `Switched to branch 'x'`), a name starting `fix/`, `feature/` and the like, "branch x" when x has a `-`, `/`, `_` or digit in it, and the branches your open sessions are on |
| Commit | 7 to 40 hex digits with both a letter and a digit in them, or any after the word "commit" |
| Command | After a shell's prompt mark. In an agent's session also Claude's own lines for one it runs (`⏺ Bash(...)` and `⎿  $ ...`), and a paragraph whose every line starts with a known program and doesn't read as a sentence |

Links and files come from `internal/linkscan`, which the links list uses. The rest is new, in `internal/grab`, which is given text and gives back things with the cells they take. It never looks at the disk, so a path that doesn't exist gets a letter too. The branches of open sessions are already in the window.

## Our calls

- **The key is `h`** after the prefix. It was free, and it's lower case, so two presses.
- **One press takes it.** Tried both ways in a throwaway InOut. With a letter then `enter`, the bar says "Enter takes src/login/form.ts:88" first, but the colours already show that before any key, so it's one more press for nothing new. A wrong letter costs a wrong copy, the bar says what was copied, and a capital doesn't press Enter.
- **Dimming the rest** (to try), as agents' own colours and diffs could otherwise look like something lit.
- **25 letters, lowest first,** left to right along a row: `asdfghjkl` then `wertyuiop` then `zxcvbnm`. There's no `q`, which leaves. With more things than that only the lowest 25 are lit, and the bar says "25 of 31, the lowest". Two-letter labels would be slower for everything, and what's wanted is nearly always near the bottom.
- **The same text twice has the same letter,** on each row it's on.
- **A command takes its whole line.** A file inside it has no letter of its own, as one lit block inside another can't be told apart.
- **Nothing cut short:** a link or path that ends or starts with `…` has no letter, as the copy would be wrong.
- **Where there's no frame to the left** for all of a row's letters (the columns hidden and three things on one row, say) they cover the first cells of that row. With line numbers on they go over the numbers.
- **In a split,** the letters are for the pane you're in. In a float they're for the shell or session it shows. A row with several letters can cover the edge of what's to its left while they're up.
- **Scrolled back,** the letters are for the rows you're reading, and copying leaves you there.
- **No purple,** which only means a session needs you. The colours are the theme's symbol colours, less any near purple or near each other.
- **No setting.** The key can be changed in Settings like any other.
- An agent can't run it: it needs your hands.

## A link Claude wrapped itself

A row that fills the terminal runs on into the next, as copy mode has it. Claude also breaks a long link itself, a little short of the edge, and indents the rest. In an agent's session a link that runs to within six cells of the edge is joined to the first word of the next row when that word looks like part of a link (it has a `/`, `-`, `=`, digit and so on in it). If it was wrong you'd see it: the next row's word is lit too. The six is a guess until it has been tried on Claude's real output.

## A command Claude wrapped itself

Seen in a real session: Claude breaks a command between words, leaves out the space and indents the rest by five. So a row is joined to the next with a space when the next word wouldn't have fitted on it. If it would have, the break is the command's own and there's no letter for it. Nor is there when a single word was too long for a row.

One case can't be told apart: the command has its own line break, and the next line starts with a word too long for the space left above it. Those are joined with a space, and the bar shows the start of what was copied.

## Does it spend tokens without being asked?

Token use: none, on low or high. It never calls a model, adds nothing to a hook, and types into a session only when the user presses a capital, without Enter, so no turn starts. It doesn't need the token use setting's check.

## What it costs

Nothing until the key is pressed. Then it reads the rows on screen once, on the window's thread: no files, no git. It should take under 10 ms on a full screen, so it's never felt. `BenchmarkGrab` measures it: 5 ms on 24 December, on an M3 Pro.

## When my turn comes

In this order, from the worktree:

```sh
scripts/build
scripts/test ./internal/grab ./internal/linkscan ./internal/keys ./internal/acts
scripts/test ./internal/app -run '(?i)(grab|letter|capital|sametext|frozen|meanwhile|menu|help|readme|popup|copymode|lookcopy|copies|sideview|arrang)' -bench '^BenchmarkGrab$'
# only if the golden screens differ and what's drawn is right, then read the diff:
scripts/test ./internal/app -run '^(TestGrabLook|TestLookKeyPopup|TestLookPrefixMenu)$' -update
git diff internal/app/testdata
```

Then by hand, in a tmux with a socket of its own, on a throwaway with its own home, state and settings, and a `pbcopy` of its own so the user's clipboard isn't touched:

```sh
D=$(mktemp -d /tmp/gl.XXXX); mkdir $D/b $D/c $D/s $D/h
cp bin/inout $D/b/; printf '#!/bin/sh\ncat > %s/copied\n' $D > $D/b/pbcopy; chmod +x $D/b/pbcopy
echo '{"notify": false, "shell": "/bin/zsh", "improvements": {"enabled": false}}' > $D/c/settings.json
tmux -L grab -f /dev/null new-session -d -x 160 -y 45 "env -i HOME=$D/h INOUT_CONFIG_DIR=$D/c INOUT_STATE_DIR=$D/s TMPDIR=$D PATH=$D/b:/usr/bin:/bin TERM=tmux-256color COLORTERM=truecolor LANG=en_GB.UTF-8 $D/b/inout"
```

1. A made-up session's output at 160 and 100 columns: the letters, the colours, a copy, a capital, `esc`.
2. The same in a split, in a float, scrolled back and in the light theme.
3. One press against a letter then `enter`, and dimming against none.

It ends with prefix `Q` in the throwaway, then its folder and `bin/` go.

## In the prefix menu

It shares copy mode's line (`[ h  copy mode, grab`). A line of its own didn't fit at 80x24 with another plugin's keys in the menu, and half the menu dropped off.

## Left out

- Opening things: the links list does.
- Scrollback above what's on screen, columns 1 and 2, and links hidden behind other text.
- Commands over several lines, as joining them would copy a wrong one. One Claude has wrapped is joined: see below.
- Paths with spaces in them, and folders without a full path.

## Tests

- `internal/linkscan`: where each link is.
- `internal/grab`: each kind from made-up screens, what isn't one, two on a row, wrapped by the terminal and by Claude, wide characters.
- `internal/app`: the letters and colours, a letter copies, a capital goes to the right tab and nothing else does, `esc`, more things than letters, a frozen view, a session that ends under it, scrolled back, a float. A golden screen, `grab.golden`.
- By hand in a throwaway InOut: a made-up session's output, both ways of pressing, a real Claude's wrapped link, a light theme.
