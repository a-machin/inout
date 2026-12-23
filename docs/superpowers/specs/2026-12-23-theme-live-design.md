# Themes live everywhere

Change theme and everything that's open follows within a second: other windows, the forum, board, notes and improvements, and plugins that ask to be told. Nothing restarts and nothing half typed is lost. A light and dark pair follows the computer.

## How it travels

1. A window saves settings.json and sends `settings-changed`, or the server's ticker (`infoEvery`, 2 seconds) finds that settings.json or a file in the themes folder has another time or size.
2. The server works the theme out once. If a colour changed, or a file broke or was put right, it goes on.
3. Each other window gets the one `settings-changed` it always got, and reads the files itself.
4. If a colour changed: each built-in program gets one `theme` message on the connection it opened with `theme-watch`, each plugin that subscribed gets `theme/changed`, and if the theme went from dark to light or back, each program in a tab that set terminal mode 2031 gets its report.

A plugin or panel started later is given the new colours as it starts.

| Program | How it follows |
|---|---|
| Forum, board, improvements | `theme-watch`. New colours replace the old, and what was kept drawn is dropped |
| Notes | Uses no colours of its own, only the window's text and background, so there's nothing to tell it |
| A plugin's process | `theme/changed`, if it subscribes |
| A plugin's panel that reads only its environment, Decisions included | Keeps its colours until it next starts |
| Any other program in a tab | Told the theme's text, background and cursor colours when it asks (OSC 10, 11, 12), and light or dark (`CSI ? 996 n`, mode 2031) |

## Calls made

- **A message, not each program looking for itself.** Each of them checking files would need a timer in each, and each working out `extends` and the contrast. The connection is idle until a colour changes.
- **One message with every colour**, by the names plugins already know. A name can be added, never taken away.
- **The server says which side of a pair shows**, so two windows never differ. It's told in `welcome` and `settings-changed` as `light`.
- **Light or dark is noticed from files.** On the same ticker the server looks at the time of the file the setting is kept in: macOS's `.GlobalPreferences.plist`, or dconf's and KDE's. When one changed, or a minute has passed, it asks (`defaults` on macOS, the settings portal then `gsettings` on Linux), holding nothing up meanwhile. With no pair set it never looks. A terminal can say too, but not all do, and one with a fixed theme gives the wrong answer.
- **"Toggle light and dark" on a pair** shows the other side in every window until the computer next changes, over a restart too (`theme-side.json`). The setting stays a pair. A pair made from one theme starts on the side that theme is like, until the computer answers. From a single theme it writes the other one's name as before, and the last dark and light themes are now kept in app.json.
- **`dark` answers black.** It leaves the terminal's own background showing, which the server doesn't know and which can differ between windows. `dark` is made for a dark terminal, and black is what InOut has always said.
- **The 16 named colours stay the terminal's.** See below.
- **The whole themes folder is looked at**, not only the files in use, as a new file can hide a shipped theme of the same name.
- **A broken file** is left alone until it's been the same at two looks. Then the windows are told once, so they can say what's wrong, and the colours stay. They're told again when what's wrong changes, a misspelt key included.

## The 16 colours

`ls`, git and most prompts use the 16 colours by name, and the terminal round InOut decides what they look like. With `light` in a terminal set up for dark, bright yellow and white are close to unreadable. The choices were to leave it, or to let a theme have an optional `terminal` block of 16 colours. Left: nobody has asked, and someone who uses a light theme all day has usually set their terminal to light. If it's wanted, the cheap way is for the window to set the outer terminal's palette (OSC 4) and put it back as it closes, which costs nothing while drawing.

## Left out

- Telling a program in a tab that the theme turned light or dark while InOut's server wasn't running. It's right again at the next turn, or when the program asks.
- Holding back answers to old questions when a tab's output is read again after a server restart. That's so today for the other colour questions, and now for light or dark too.

- Recolouring what a program has already drawn.
- Changing the Decisions plugin, which is in its own repo. Its panel would make the `theme-watch` call and swap the styles it builds in `pane/style.go`.
- A theme of its own for one window.
