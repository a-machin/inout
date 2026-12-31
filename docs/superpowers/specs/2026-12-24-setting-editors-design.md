# No setting needs its file

Model sizes, the projects that are always there and plugins' settings can be changed in Settings. Before, their rows said "none" and sent you to `settings.json`.

## What changes for the user

- **Model sizes.** A row for each model your sessions have used. Pick 200,000 or 1,000,000 tokens, or type `400k` or `2M`.
- **Projects that are always there.** A row for each, and one to add another: name, folder, role, first message. It says before you save that InOut starts a session for it each time it starts, and that this uses some of your plan.
- **Plugins.** Each plugin's settings are under its name. What it has in the file but doesn't declare is a row too, as "set, not shown", which you can replace or take out. "Set something not listed" takes one that only the plugin's instructions name.
- **A mistake in the file** has its `!` on the row it belongs to, and is put right there.

## How it works

- Each is a `placeEditor` in a file of its own (`editmodels.go`, `editstanding.go`, `editplugins.go`). They share one form, `placeform.go`.
- **Only the one entry is changed** (`settings.WithEntry`, `WithItem`). The rest of the table stays as it's written, names InOut doesn't know and mistakes included.
- A save goes through `changeInPlace`, so it has the same checks, list of changes and undo as any other setting.
- **A hand edit isn't written over.** Just before it saves, InOut looks at the table in the file again. If it has changed, nothing is saved, the row says so, and what was typed is still there to save again.
- **A project is known by its name, not its place in the list**, so what's half typed for one stays when others are added or removed.
- **Save on a project is kept when the window closes** while its folder is still being looked for. If the folder isn't there, that's said in the terminal. Cancelled before that, it isn't saved.
- **A form whose save was refused comes back with what was typed.** If you have pressed something since, it waits until you are not typing, looking for a setting or inside one.
- **From the list, only `→`, enter and a click go into an editor.** With vim keys on, `h` and `l` do nothing on its row, so typing "close" there can't set a shortcut.
- **With vim keys, `j` and `k` go down a form and back up**, and `i` types in the field you stop at. First message has no vim keys of its own, so they go over it until `i`. `tab` and the arrows come to a field ready to type in.
- **No letter changes anything**, for someone who thinks they're typing. A digit on a model starts a size.
- The roles and the models seen are read once, off the keys, as Settings opens (`placefacts.go`). A folder and a role are looked for off the keys too.
- The list of changes names the row: "Size of claude-opus-5-5, from InOut works it out to 1,000,000 tokens".

**Two marks for a plugin's text**, in `[[settings]]`: `shown` (its value may be shown, kept and undone) and `runs` (it's a program, so it's shown whole before anyone says yes to a loaded setup). With neither, it's "set, not shown". A `shown` text that looks like a password is still hidden.

## Calls made

- A model's size has to be from 1,000 to a billion tokens. `200` is asked about: "Did you mean 200k?"
- Agents' short model names, such as `opus`, aren't offered, as a size for one does nothing.
- A standing project's `home` isn't shown. It stays as it was in the file.
- A role or folder that isn't there is refused, as InOut would skip that project at its next start.
- Removing a standing project leaves the project and its session.
- What's typed is kept when Settings is closed and opened again. Esc and Cancel leave it out, and esc asks first.
- A mistake is said before what the setting is, so a small window doesn't cut it.
- The notes plugin now declares its `claude` setting, marked `runs`, so it has a row.

## Left out

- A tool for agents to change settings: "Agents can do anything in InOut" does that.
- Starting a newly added project straight away. It starts when InOut next does, as before.

## Known gaps

- If the project being changed is renamed or removed in the file, or by another window, what was typed for it goes.
- With a server from before this, Settings can say no plugins are installed.
- The file is looked at and then written, so an edit made by hand in the instant between is lost.
