# Settings and themes saved in the background

Changing a setting used to rewrite settings.json and read every theme's file before the window drew. Now no key and no click waits for a file: what's changed shows at once, and the files are written behind it.

## How it works

- **A copy in memory** (`files`, internal/app/filework.go): settings.json and the person's own themes as last read. Everything that shows or changes a theme or a setting reads the copy. It's replaced whole, never changed in place.
- **A change** (`changeSetting`) is made to the copy, and the window takes it. The same change is then made to the file as it is by then, so what was written there by hand meanwhile stays.
- **One queue** (`later`) does the work on the files, one thing at a time and in the order asked. After each it reads the files again. When they're the same as the copy, nothing is worked out or drawn.
- The files are also read again as the settings page or the list of themes opens, on "Reload settings", after a reconnect, and when the server says they changed.
- **Saving, renaming or deleting a theme** waits for its answer in the pop-up. Keys and pastes meanwhile are kept and used after it, or dropped if it failed.

## The rules

- The server is told after the write, never before.
- An answer isn't taken while a later change is waiting, so an old one can't put a value back.
- A save that fails says so, under the settings page's rows or in the strip, and what the file has comes back.
- A settings.json that won't read is never written over. The change is refused and the line is said.
- What's waiting is written as the window ends: the person leaving it, or its terminal closing. When it's left the server is told; when the terminal closes it finds the change by its own look at the file.
- A bare Model in a test does the work at the end of each Update. `NewPaced`, the real program, does it in the background.

## Left as it is

Two windows writing settings.json at the very same moment can lose one of the two changes, as before. Nothing locks the file between them. The window that lost shows what the file has once it reads it again.

app.json has its own saver (statesave.go), which can wait and says nothing.
