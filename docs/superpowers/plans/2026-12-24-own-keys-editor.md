# The shortcuts editor

What it does: in Settings, under Keys, everything InOut can do is a row with its keys. Pick one, press a new key, and it's set, or you're told what has that key and what you can do. What a change would do is worked out by internal/keys/change.go. This is only the screen over it.

Pictures: a4 (a row), a4b (waiting), a4c (a clash) and acant (a key that won't do), in the project's evidence/settings-place/pictures. Branch from 1E1's posted commit of settings-place, with own-keys 9e0080f2 merged in.

## Files

- `internal/app/keyeditor.go`: the editor (`placeEditors["keys"]`) and the prefix's (`placeEditors["prefix"]`, with no rows of its own).
- `internal/app/keyeditorview.go`: how it's drawn, and its words.
- `internal/app/keyeditor_test.go`.
- `internal/app/place*.go`: only the hook below, and the prefix's old capture taken out.

## Where you can be

| State | What's shown | Keys |
|---|---|---|
| In the list | The row's two keys and its default | `enter` waits for an any-time key, `→` for one after the prefix, letters find |
| In the row | The same, one line picked | `↑/↓` pick a line, `enter` does it, `x` no key on that line, `^z` undo, `esc` to the list |
| Waiting | "Press the new key" | The next key is the new one, whatever it is. `esc` goes back to the row |
| Asking | What it would cost, and the ways out | `↑/↓` pick, `enter` does it, `esc` leaves it as it was |

- A free key that costs nothing is set at once, and the row says so. Anything that takes a key from something, the action's own other keys included, asks first.
- Waiting ends without a key: Cancel, a click anywhere, or leaving the row. Settings changing meanwhile doesn't end it.
- Everything is one `changeInPlace` with the whole `keys` table, made from `asWritten` with only `Way.Edits` changed.

## The hook it needs from the place

The place doesn't tell an editor it has been gone into, or by which key. An optional interface, so other editors needn't have it:

1E1 agreed to it (forum p317). `Entered` is called once the row is selected and gone into, so `p.inside` is already true. The selected row is `m.rowNow()`.

```go
// placeEntered is an editor that starts on something as it's gone into: k is
// "enter", "right" or "" for a click.
type placeEntered interface{ Entered(m *Model, k string) }
```

`right` in the list goes into a row whose editor has it. The bar's words for the list come from the editor too: `⏎ press a new key · → after ^b`.

## Words

`^b` stands for the prefix as it's set, `^t` and `t` for the keys.

**A row**
- `Any time   ^t   works wherever you are` / `After ^b   t   ^b, let go, then t`, each with `change` and, when it has one, `none`.
- With none: `Any time   none`.
- `Use default: ^t any time, t after ^b`, only when it's changed.
- Under it: `A key that works any time needs ctrl, alt or cmd, or it'd get in the way of typing. After ^b, any key will do.`

**Waiting**
- `Press the new key for New shell` / `Press the key to follow ^b for New shell`
- `The next key you press is the new one, even if InOut uses it for something. It won't do what it normally does.`
- `It stays ^t until you've pressed one.` / `It has no key until you've pressed one.`
- `Nothing happens when you press it? The Mac or your terminal is keeping that key for itself, so pick another.`
- `Cancel   or esc, which can't be a key itself`

- In the bar: `press the new key · esc cancel`

**A key that won't do** (it goes on waiting)

| Why | Words |
|---|---|
| ordinary typing | `g on its own can't be used here. You'd open a shell each time you typed a g. Add ctrl, alt or cmd, or use g after ^b instead.` with a button, `Use g after ^b`. For other actions: `You couldn't type a g in a session any more.` |
| `ctrl+c` | `^c can't be used. It's how you stop a program that's running.` |
| the prefix | `^b can't be used. It starts InOut's other shortcuts.` |
| `:` after the prefix | `: after ^b always opens the search, so there's always a way back.` |
| has it already | `New shell has ^t already.` |
| anything else | `InOut can't use that key.` |

**Asking**
- `^⇧t already does Reopen closed tab`
- `Use it for New shell`, under it `Reopen closed tab still has ^b then u` or `Reopen closed tab will have no key. It's still in the search.`
- `Swap them`, under it `Reopen closed tab gets ^t`
- `Press a different key`, under it `Nothing has changed yet`
- `Leave both as they were`, under it `New shell stays on ^t`
- The action's own other keys: `^⇧← stops working for this too.` It's above the choices, so it's read first. With no clash the heading is `^n would be the only any-time key for this`.
- A plugin that isn't here: `^n is set for gone.cmd, from a plugin that isn't on.`

**A key your sessions use.** An any-time key that's plain ctrl and a letter stops reaching sessions, even when nothing in InOut has it. It's set at once all the same, and the row then says so, with Undo beside it:
- `Your sessions don't get ^r any more. Shells and Claude use it to search what you've typed before. ^b then ^r still sends it.`
- One not in the table: `Your sessions don't get ^p any more. ^b then ^p still sends it.`
- The last sentence is left out when `^r` after the prefix does something else.
- `^d` and `^z` ask first: `Use ^z for Zoom`, `Press a different key`, `Leave it as it was`.
- Not for the keys an action comes with, nor for one that was already a direct key of something else: sessions didn't get that one before either.

| Key | Used for |
|---|---|
| `^a` | Shells and Claude use it to go to the start of the line. |
| `^d` | It closes a shell, and pressing it twice leaves Claude. |
| `^e` | Shells and Claude use it to go to the end of the line. |
| `^g` | Claude uses it to open what you're typing in your editor. |
| `^j` | Claude uses it to start a new line. |
| `^k` | Shells and Claude use it to delete to the end of the line. |
| `^l` | It clears a shell's screen, and redraws Claude's. |
| `^o` | Claude uses it to show or hide the details of what it did. |
| `^r` | Shells and Claude use it to search what you've typed before. |
| `^u` | Shells and Claude use it to delete what's typed on the line. |
| `^v` | Claude uses it to paste a picture. |
| `^w` | Shells and Claude use it to delete the word before. |
| `^z` | It pauses a program, Claude included, and goes back to the shell. |

Checked on 24 December: zsh's own keys (`bindkey -M emacs`), bash's (`bind -p`), and Claude Code's docs (interactive-mode and keybindings). zsh with vi keys differs: there `^a`, `^e` and `^k` do nothing special.

**Default, when something has the key now:** `^t now does Zoom`, then `Take it back` and `Leave it with Zoom`.

**The prefix** always asks, as it moves everything:
- `^a instead of ^b`
- `Every shortcut that starts with ^b starts with ^a. ^b then t becomes ^a then t.`
- `New shell loses ^t. It still has ^a then t.` for each it costs.
- What sessions lose, from the same table: `Your sessions don't get ^a any more. Shells and Claude use it to go to the start of the line. Pressing ^a twice still sends it.` And what they get back: `They get ^b again.`
- `Use ^a` / `Leave it as ^b`
- Once set: `If you get stuck: ^a then : opens the search, and Settings is in it.`
- One you've given to something: `You've given ^a to Zoom. Change that first.` with a button, `Go to Zoom`.
- No ctrl or alt: `It needs ctrl or alt, as ^b has. Some terminals keep cmd for themselves.`

At 80x24 the heading, the costs and the choices come first, and what explains goes when there's no room.

## Tests, written first

1. Every action in `keys.All()` and every plugin command is a row, under its group's heading. A name in the file that is no action is a row with its line.
2. A free key: enter, press, set. One change in the list, and one undo puts it back.
3. Each key that is something else's reaches the editor while waiting: the prefix, a direct key, ctrl+z, enter, tab, an arrow, the key that closes Settings. `esc` doesn't set anything.
4. A clash and each way out: use, swap (one undo for both), another key, leave.
5. The arrows are said to go before Focus left is set, and not at all if it's left.
6. Each key that won't do, with its words, and `Use g after ^b`.
7. None for either key, then a new one: `none prefix T` in the file.
8. Default, with and without something else having the key.
9. The prefix changed and changed back. One that's given to something, and going to that action. Prefix `:` works after.
10. The menu, help and the bar show the new key straight after.
11. Another entry with a mistake in it is left as written, and setting the action it's on fixes it.
12. Ways out of waiting: click elsewhere in the place, click outside, the float closing, another tab of the float. Coming back isn't waiting.
13. Settings or plugins arriving while waiting or asking: waiting goes on, and asking is worked out again.
14. A save that fails puts the old key back and says why.
15. `View` is exactly the size asked for, from 0 by 0 up, wide and narrow, with the longest names. It allocates the same with nothing changed.
16. Every choice can be clicked, and the words fit at 48 by 13.

17. A key sessions use: `^r` is set at once with its line and Undo, `^d` and `^z` ask, `^t` moved from New shell to something else has no line, nor has an action's own default. The last sentence goes when `^r` after the prefix is taken, and pressing it there really reaches the program.
18. Every letter in the table has words, and they fit at 48 wide.

## Then

By hand in one throwaway, dark and light, 160x45 and 80x24. A fresh agent changes the key for a new tab, makes it clash and puts it back. Another job for it: "you've set a key and now something in your terminal doesn't work. Find out why and put it back." Two reviews, the first also reading the last six fixes in change.go.
