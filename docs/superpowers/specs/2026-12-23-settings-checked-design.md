# Every setting checked

## What changes for the user

- Save settings.json in any editor and InOut applies it within a few seconds, in every window.
- A mistake costs only the setting it's in, and InOut says the line: `settings.json line 4: tabIcon isn't a setting: did you mean tabIcons?`
- The settings page has every setting, in an order that goes together, with units ("30 minutes", "0, never").
- What the page and README say is what happens. The ones that were wrong are in the project's `evidence/settings-checked.md`.

## The shape

- `internal/settings/list.go` is the one list: name, sentence, kind, range, when it applies. The page, the checks, the README's test and `docs/settings.schema.json` come from it. A setting missing from any of them fails a test.
- `read.go` reads the file a setting at a time. `Load` is for a start (a bad setting takes its default), `Reload` for a running InOut (it keeps what it was). What was wrong is in `Settings.Problems`.
- `internal/server/settingswatch.go` looks at the file's time and size on the ticker the forum already uses, so there's no new timer. A file that isn't JSON, or has gone, is left until it's found the same twice, as it may be half saved.
- `internal/app/settingsproblems.go` puts new mistakes in the strip and beside the setting on the page.
- `internal/keyname` is the naming of keys, taken out of `internal/keys` so the settings can check one.

## Approaches

- **One list that everything reads** (picked): a new setting is one entry, and a test fails if it's half added.
- Keep the page's rows, the README and the checks apart, with a test comparing them: less to change, but three places to edit for each setting.
- Generate the page and README from the JSON schema: one source too, but what a setting does in Go doesn't fit in a schema.

## My calls

- No renames. The names are fine, and a rename costs everyone who has one written down. Old names are supported for when one is needed.
- An out-of-range number goes to the nearest end, as before, but is now said.
- With `improvements.enabled` unreadable the weekly run is off at a start, as the user may have switched it off.
- Two actions with the same key: one has it, always the same one, and it's said. Taking a key from another action's default isn't a mistake.
- `$schema` isn't added to the user's file. The README says how.
- A dotted name at the top of the file (`"keyPopup.corner"`) isn't read: InOut says which object it goes inside.
- A window opened while a setting is wrong uses that setting's default, though the windows already open keep what they had.
- `agent` and `model` have no rows yet. They're read as every project's default, and only a value that won't do is called a mistake.
- An object given twice (`improvements`, `keyPopup`, `harness`) is read as one, as it always was, so a run switched off in the first stays off. InOut says to put them together. For anything else given twice, the last counts.
- The Improvements page and `inout improve status` can't know what the server kept, so with a mistake in the run's settings they say the mistake rather than a day.
- Without nvim, `view` and `edit` fall back to `vi` (`$EDITOR` first for `edit`).

## Left out

- Headings on the settings page: the page's redesign has the groups to use.
- Writing `keys`, `contextWindows` and `standingProjects` from the page.
- The Decisions plugin: it has its own repo, and declares no settings.
