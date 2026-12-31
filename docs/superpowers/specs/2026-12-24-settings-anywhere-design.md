# One place, from anywhere

Themes and moving a setup become part of the settings place, and any setting can be reached from the palette, the top bar or the thing itself. It builds on the settings place (2026-12-24-settings-place-design.md) and changes none of what themes or setups do.

## What changes for the user

- **Themes** are chosen in the room at the right of Settings, with the window changing to each one as you move. `enter` keeps it and `esc` puts back the one there was. `space` moves Settings aside, so the whole window shows over a strip. Changing colours, copying, pasting, renaming and deleting are all there, by key and by a word to click.
- **Moving a setup** is three rows at the top of Setup: save, load and undo. Loading shows everything the setup would change and could run, and nothing happens before a yes. No tab is opened.
- **The palette** finds settings, after everything it finds today. `enter` on one with a few choices lists them, with the one you have marked. Any other opens Settings on it.
- **The top bar** has Settings between Notifications and Help.
- The keys and palette rows there were for themes and setups open the right part of the place.

## Shape

- The list of themes is a `placeEditor` for the theme's rows. Its state is `Model.themes`, as before, but only while its row has been gone into: `modeThemes` and the pop-up's box go.
- The window wears a preview only while the place shows with a theme's row gone into. `themesFollow`, at the end of every Update, is the one place that decides it. So however the place is left (a key, a click, another float) the window goes back to the theme in use. Colours that aren't saved are kept for when the place is opened again.
- `internal/setups` has what `inout config` and the place both need: the words for a plan, the file's path as typed, and writing it. So the two can't say different things. `internal/setupfile` doesn't change.
- Setups are read, planned, saved and loaded behind the keys, in the queue that saves settings (filework.go). So a plan is made from settings that are already saved.
- The palette makes its rows for settings once, the first time three letters are typed, from the copy of the settings the window holds. No file is read.

## My calls

1. **`y` loads a setup, not `enter`**, and only once the end of what it would do has been in view. Someone pressing `enter` twice after the file's name would otherwise load it unread.
2. **Undoing a setup shows what it would put back first.** The command doesn't ask unless a file has been edited since, but here one key too many would be enough.
3. **Keeping a theme stays in Settings**, as choosing anything else there does. The key that opened it closes it.
4. **Nothing in the palette changes a setting on the first `enter`**, on and off included, so a slip changes nothing.
5. **Settings are found in the palette from three letters, and only when every word typed is in one.** The place also shows near misses, which here would be under every search.
6. **A setting never takes the highlight from a row that has the words typed in it.**
7. A project's action says "Open InOut's project settings", so it can't be read as the app's.

## Left out

- The other editors' rows (each shortcut, model and standing project) in the palette: over a hundred, mostly named as the actions they're for.
- A menu on right click.
