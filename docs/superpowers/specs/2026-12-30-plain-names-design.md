# Names that make sense

Somebody who has never used InOut should be able to read any row in Settings and know what it is and what changing it does. A fresh reader couldn't, for about half of the shortcuts.

## What changes

- Labels, menu labels, values and descriptions of shortcuts and settings. The rules are in `docs/design-guidelines.md`, "Names and values".
- "Harness" and "float" stay as names, and each description that uses one says what it is.
- No key is the value "no key", and its button is "Remove key". No value is "none".
- The two lists are the projects list and the sessions list wherever a name shows. The README says once that they're columns 1 and 2, as its longer text calls them that.
- The top of Keys says what `^`, `⇧`, `⌥` and `⌘` are, for the computer the window is on.
- A plugin with no settings says what it does (`plugins-get`'s `about`, from the manifest's `description`).

Nothing in settings.json changes, and neither do action names or plugins' commands. An old name still finds its row in Settings and the palette.

## Small faults with it

- A step from the default and one back are two changes in the history. They were one, from the default to itself ("37 characters → 37 characters").
- A role's or an agent's file keeps its small letter at the start of a line.
- What a setup would change says a theme's name. Two with one name have their ids too.
- A question that shows more with `v` has a button for it.
- Undo of a theme that has since been deleted says so and writes nothing, also when the theme is one of several put back at once. The next change offered is one of another setting. An agent's undo through the server doesn't check this.
