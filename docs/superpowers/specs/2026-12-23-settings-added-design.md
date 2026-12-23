# The other missing settings

Everyday things InOut fixes in code become settings. With nothing changed, everything stays as it is, apart from days of the month under 10, which are now written one way.

| Setting | Default | What it changes |
|---|---|---|
| `keys`, with `"prefix x"` | none | The key after the prefix for an action or a plugin's command |
| `clock` | `"24h"` | `15:04` or `3:04pm`, everywhere InOut writes a time |
| `wheelLines` | 3 | Lines for each step of the wheel, 1 to 20 |
| `column1Width`, `column2Width` | 32, 37 | The widest each column gets |
| `archiveAfterHours` | 24 | When a finished, quiet project archives itself, 0 for never. A project can have its own |
| `autoUpdate` | true | Whether InOut looks for a new release and installs it by itself |

Column 2's folded headings are kept in app.json, as column 1's are. That isn't a setting.

## Keys after the prefix

One table, `keys`, and no second one. A value is a direct key (`"ctrl+n"`), a key after the prefix (`"prefix F"`), or both (`"ctrl+n prefix F"`). Naming one leaves the other as it was, and `""` still means no direct key.

- The action's old keys after the prefix stop working, as its old direct keys do. They're free for a plugin or another action.
- Taking another action's default key is allowed and isn't a mistake. That action has no key after the prefix until it's given one, and stays in the palette.
- The palette is how everything is reached, so prefix `:` is always its own and whoever wants it is told. (First it was kept only when the palette had no other key, but a cmd key the terminal keeps, or a plugin given the last one, still left no way in.)
- Refused, with a notice, the action keeping the keys it had: the prefix itself, `esc`, and a key two of the person's own entries ask for.
- The menu, help, hints and notices read the keymap. A menu line for two actions ("next, previous") becomes a line each once one of them has no key.

## Clock

`internal/clock` has the functions that write a time. Each program says once which clock it uses, and again when the setting changes. Times in files InOut writes (notes, logs) and `improvements.time` stay on the 24-hour clock, as they are read back.

Following the computer is left out: reading it needs a program run on macOS and has no equivalent on Linux, to save one press.

## Forum, board, notes and improvements

They're programs of their own. `settings.Live` reads settings.json for them, again only when the file's time or size changed, as the board already did for `vim`. The forum looks when a message comes, never while drawing.

## Columns

A setting, not dragging the edge. Dragging would need a place to grab between two columns whose edges already take clicks, would be stored per window or per person with no obvious answer, and wouldn't be found by searching the settings. The session keeps its 80 columns whatever these are, so a narrow window looks the same with any value.

## Left out

- Copying as soon as the mouse is let go: a mouse selection exists only to copy. Without it, each drag would leave you in copy mode.
- Asking before closing a shell: what would help is not asking when nothing runs in it, which InOut can't tell yet. A plain off switch would put `x` one slip from ending running work.
- The side view's share: `z` already fills the main area with it, and the session's 80 columns decide the rest.
