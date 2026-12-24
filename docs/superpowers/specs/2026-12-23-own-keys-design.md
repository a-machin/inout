# Your own keys

What changes: the Keys group of settings lists everything InOut can do with its keys. Pick one, press a new key, and it's set. If something has that key already, you're told what, and what you can do about it. No JSON file.

The look is evidence/settings-place/pictures a4, a4b, a4c and acant in the project's folder. The frame it's drawn in is forum p163, p165, p168 and p197.

## What the file says

`none` stands for no key, which lets one entry take the direct key away and change the one after the prefix:

| Entry | Direct key | After the prefix |
|---|---|---|
| `"ctrl+n"` | ctrl+n | as it was |
| `""` | none | as it was |
| `"prefix T"` | as it was | T |
| `"ctrl+n prefix T"` | ctrl+n | T |
| `"none prefix T"` | none | T |
| `"prefix none"` | as it was | none |
| `"none prefix none"` | none | none |

`none` wasn't a key before, so no file that works reads differently.

## What a change would do (internal/keys/change.go)

`Setup.Try` makes the change on a copy of the settings, builds the keymap the window would build, and compares the two. So what it says is what will happen, plugins' keys included, and there are no rules of its own to fall out of step.

- `Why`: it can't be, and why. The same rules give the notice for a hand edit.
- `Holder`: what has it now.
- `Use`: the entries to write to take it. `Loses` is what others lose, with the keys they still have. `Drops` is the action's own other keys that go too.
- `Swap`: the holder gets the key this one gives up. Only offered when the holder would otherwise have none of that kind.
- "Press another key" and "leave both" change nothing, so the editor has them without asking.

`Setup.Default` puts an action back, and says so when one of its keys has gone to something else since. `Setup.TryPrefix` is the same for the prefix. `Setup.Rows` is the list.

The file is left with only what differs: an entry that says what would be so without it isn't written, so swapping twice leaves nothing.

## Calls

- One key of each kind for an action. Setting one replaces what it had of that kind, and the editor says first which others go (the arrows, for moving between blocks).
- Help, settings and the global float have several names for one press, as terminals differ. They count as one key.
- A direct key that's ordinary typing, or ctrl+c, is refused in the editor. In the file it works as before, and a notice says what it costs.
- The prefix needs ctrl or alt. cmd alone won't do, as many terminals keep those keys. It can't be a key you gave to something else until you move that.
- Prefix `:` always opens the palette, and Settings is in it. (Only a file that makes `:` itself the prefix has no such key, and the editor refuses that.) That's the way back from any change to the keys.

## The editor (internal/app/keyeditor.go, keyeditorview.go)

In Settings, under Keys, everything InOut and its plugins can do is a row with its two keys. You press a new key and it's set, or you're told what has it and what you can do about it.

- `enter` waits for an any-time key and `right` for one after the prefix. `esc`, Cancel or a click anywhere stops it, and "No key" takes the key away, as `backspace` does on the row. No letter does anything on a row, for someone who thinks they're typing.
- A free key that costs nothing is set at once. Anything that takes a key from something else asks first, and so do `ctrl+d` and `ctrl+z`, which close or pause what's running in a session.
- A row whose key is one that shells and Claude use says that sessions don't get it, for someone who finds later that it does nothing there.
- Undo on a row takes back the change made on that row, whatever else has changed since.
- Typing a key in Settings puts what has it first. The row you're changing stays selected when it no longer matches what's typed.
- When several entries in the file have one key, only one has it. When that one lets go, one other gets it and the rest lose their entry for it, and the row says who has it now.

**A save never writes over a hand edit.** If the file's shortcuts aren't what the window had, nothing is saved and the row says why. A hand edit in the instant between looking and writing can still be lost.

**What could be a password isn't shown or kept.** An entry that isn't a shortcut, or a slip in one (`ctlr+g`), isn't quoted anywhere or kept in the list of changes. While one is in the file, changes to shortcuts can't be undone, and the row says which entry to put right. `keyname.Nearly` decides both.

## Left out

- A second direct key for an action. It needs a list in the file, and can be added later.
- Keys inside lists and pages.
