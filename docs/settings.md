# Settings

Every setting, themes, your own shortcuts, and moving your setup to another computer.

## Settings and state

Settings are in `~/.config/inout/settings.json` (or `$INOUT_CONFIG_DIR`). A missing file gives the defaults. You can change them in Settings or by hand: InOut looks at the file every few seconds and applies what you saved, in every window.

A mistake costs only the setting it's in, and a notice says which line it's on: `settings.json line 4: tabIcon isn't a setting: did you mean tabIcons?` A bad value leaves that setting as it was, or at its default in an InOut or a window that is just starting (but `tokenUse` is then `low`, in case you had set it), a number out of range goes to the nearest end, and an unknown name is passed over. While the file isn't JSON at all, everything stays as it was, or is at its defaults after a start, with the weekly suggestions run off and `tokenUse` at `low`, in case that's how you had them. A file still being saved is left until it's whole.

[settings.schema.json](settings.schema.json) describes the file for editors that complete and check JSON. To use it, add `"$schema": "https://raw.githubusercontent.com/a-machin/inout/main/docs/settings.schema.json"` at the top of your `settings.json`.

| Setting | On the settings page | Default | Applies |
| --- | --- | --- | --- |
| `theme` | Theme | `"dark"` | now |
| `layout` | Projects list | `"full"` | now |
| `frames` | Draw a box round | `"focused"` | now |
| `topBar` | Buttons along the top | `true` | now |
| `keyHints` | Shortcuts along the bottom | `true` | now |
| `motion` | Animation | `"auto"` | now |
| `tabIcons` | Icons in notifications and history | `"emoji"` | now |
| `lineNumbers` | Line numbers beside a session | `"copy"` | now |
| `clock` | Time format | `"24h"` | now |
| `column1Width` | Width of the projects list | `32` | now |
| `column2Width` | Width of the sessions list | `37` | now |
| `vim` | Vim keys | `true` | now |
| `prefix` | First key of a shortcut | `"ctrl+b"` | now |
| `keyPopup.corner` | Where the shortcut list appears | `"bottom-left"` | now |
| `keyPopup.delayMs` | Wait before the shortcut list | `300` | now |
| `keys` | Your own shortcuts | `{}` | now |
| `wheelLines` | Mouse wheel speed | `3` | now |
| `notify` | Desktop notifications | `true` | now |
| `notifications.needsYou` | Notify when a session needs you | `true` | now |
| `notifications.finished` | Notify when a session finishes | `true` | now |
| `notifications.stopped` | Notify when a session fails | `true` | now |
| `notifications.sound` | Notification sound | `"off"` | now |
| `notifications.quiet` | Quiet hours | `"off"` | now |
| `notifications.click` | Click a notification to go there | `false` | now |
| `whenStuck` | When a session is stuck on you | `"card"` | now |
| `memoryNotice` | Warn when memory is short | `true` | now |
| `goodMoments` | Say when it's a good time to get up | `true` | now |
| `tokenUse` | InOut's token use | `"high"` | now |
| `askClosingQuestions` | Ask closing questions automatically | `false` | now |
| `agent` | Agent for new sessions | `"claude"` | new tabs |
| `model` | Model for new sessions | `""` | new tabs |
| `reopenTabs` | Bring tabs back after a restart | `true` | next start |
| `scrollback` | How far back you can scroll | `10000` | new tabs |
| `sleepAfterHours` | Put sessions to sleep | `0` | now |
| `archiveAfterHours` | Archive projects | `24` | now |
| `harness.freshAfterMinutes` | Start the harness afresh | `30` | now |
| `contextWindows` | How much a model can hold | `{}` | now |
| `shell` | Program for a shell tab | `$SHELL`, else `/bin/zsh` | new tabs |
| `view` | Program for reading files | `["nvim", "-R"]`, else `["vi", "-R"]` | now |
| `edit` | Program for editing files | `["nvim"]`, else `$EDITOR`, else `["vi"]` | now |
| `improvements.enabled` | Weekly suggestions for instructions | `true` | now |
| `improvements.day` | Day for weekly suggestions | `"monday"` | now |
| `improvements.time` | Time for weekly suggestions | `"09:00"` | now |
| `improvements.excerpts` | Weekly suggestions read your typing | `false` | now |
| `lookForUpdates` | Look for new releases | `true` | now |
| `autoUpdate` | Install updates automatically | `false` | now |
| `stopPkill` | Stop agents using pkill | `true` | now |
| `stopServerCopies` | Stop second copies of dev servers | `true` | now |
| `shareTools` | Share InOut's tools across sessions | `true` | now |
| `standingProjects` | Projects that are always there | `[]` | next start |
| `plugins` | Extra plugin settings | `{}` | now |

The page's words for a value can differ from the file's: `"frames": "focused"` is "the panel in use" there. A name with a dot is one inside an object: `"keyPopup": {"delayMs": 300}`.

With motion on, the mark of a working session turns (`◜ ◝ ◞ ◟`) in the columns and the Overview. `theme` is the window's colours (see [Themes](#themes)). `layout` `compact` keeps the projects list narrow. The palette has "Animation on or off", "Toggle light and dark" and "Wide or narrow projects list", which write these.

**Themes.** Choose "Themes" in the palette, or press `enter` on Theme in Settings: they're the same list, yours first. The window changes to each theme as you move. `enter` keeps it in every window, and `esc` puts back the one you had. A click shows a theme, and clicked again keeps it. `space` moves Settings to a strip at the bottom, to see the window in a theme. On the selected theme:

| Key | Does |
|---|---|
| `c` | changes its seven key colours. The arrows turn the hue, lightness or strength of one (`tab` goes between those, or click a dial), and `enter` types a colour such as `#88c0d0`. `r` puts one back, `f` fixes one that's hard to read and `s` saves. A theme InOut comes with is never changed: you name a copy. |
| `y` | copies it as text to send to someone |
| `p` | takes the theme on the clipboard, as pasting does. Words or a code fence round it are all right. It shows first, with a name to accept, and never replaces one of yours. |
| `a` | uses a light theme for when the computer is light, or a dark one for when it's dark (the pair below) |
| `r`, `x` | rename or delete one of yours |

When two colours are hard to tell apart, or one can't be read, the list of colours says so and `f` uses the nearest that works. In a window too small for the list, the theme you had shows until there's room again.

### Themes

`theme` in `settings.json` names one of the themes InOut comes with, or one of your own:

| Dark | Light |
|---|---|
| `dark`, `catppuccin-mocha`, `tokyo-night`, `gruvbox-dark`, `nord`, `dracula`, `rose-pine`, `high-contrast`, `colour-blind` | `light`, `catppuccin-latte`, `solarized-light`, `high-contrast-light` |

**When it applies.** At once, when you pick it or save `settings.json`. Everything that's open follows without a restart, with what you're typing left as it is: other windows, the forum, board, notes and weekly suggestions, and plugins that ask to be told. A plugin's panel that doesn't ask keeps its colours until it next starts. A change to the theme's own file, or to one it extends, applies within a few seconds of saving it. `dark` leaves your terminal's own background and every other theme paints its own.

**One for light and one for dark.** `theme` can also be a pair, `{"light": "solarized-light", "dark": "nord"}`. InOut then shows the one that matches the computer, and changes over when it does, at once or within a minute. That's macOS's light and dark mode, or on Linux what the desktop says (GNOME, KDE and others with a settings portal). Where nothing says, it's the dark one, or the one like the theme you had when you made the pair.

**"Toggle light and dark"** in the palette goes between the last dark theme and the last light one you had. With a pair it shows the other side in every window until the computer next changes, and leaves the setting alone.

A program in a tab that asks its terminal for its colours is told the theme's, so vim or a diff tool that picks colours to suit the background gets it right. With `dark` it's told black, as InOut doesn't know what your terminal shows there. One that asks to hear when light and dark change, as Neovim does, is told. What a program has already drawn stays as it is, and the 16 named colours it uses are your terminal's own: some, such as bright yellow, are hard to read when a light theme runs in a terminal set up for dark.

Your own theme, made there or by hand, is a file in `~/.config/inout/themes`, and its name without `.json` is what `theme` takes. This is `mine.json`, Nord with another accent:

```json
{
  "name": "Mine",
  "extends": "nord",
  "colours": { "accent": "#ffcc00" }
}
```

`colours` can have `background`, `text`, `accent` (what has the keys, what's open and the keys to press), `needsYou`, `working`, `done` and `error`. InOut works every other colour out from those. A colour that can't be read where it's drawn is made lighter or darker until it can, its hue kept, so the one you see can differ a little from the one you wrote. Without `extends`, `background` and `text` are needed. A file with the name of a shipped theme is used instead of it, and can extend it: `nord.json` with `"extends": "nord"`.

`overrides` sets any other colour, used exactly as you give it: `surface`, `raised`, `border`, `muted`, `selected`, `bar`, `button`, `keyCap`, `hover`, `hoverRow`, `open`, `waits`, `came`, `gone`, `plan`, `running`, `look`, `copyBadge`, `highlight`, `pluginAccent` and `symbols` (a list of 8), or `text`, `accent`, `needsYou`, `working`, `done` and `error` as they are, without being made readable. An override in the file you extend goes when you change the key colour it was made from.

A mistake keeps the theme you had (after a restart, the shipped one of that name, or `dark`), and the bottom bar and Settings say the file, the line and what's wrong. The shipped themes based on other people's colours have their licences in `internal/theme/shipped/LICENCES.txt`, which is built into InOut.

`frames` is what has a frame round it. `"focused"` frames only the place your keys go to: the rest are blocks on a slightly lighter background, with blank rows between their groups while there's room for every row. `"all"` frames every block and leaves the extra blank rows out.

`topBar` is whether the row of buttons along the top shows: Overview, Catch me up, search (the palette), how many sessions are working (main agents included, the same number as All projects has; a click shows them), notifications, Settings and help, each with its key except the working count. In a narrow window Settings is only its ⚙, with its key where that fits, and it's left out when there's no room even for that. It needs a window of 28 rows or more and goes while the columns are hidden; without it those are where they were, in the columns and the bottom bar.

What each setting does, by its name in `settings.json`:

- **`keyHints`**: whether the bottom bar lists keys. Off, it keeps notices, plugins' text, the line of a mode you've entered (copy mode, the prefix, a pop-up's own keys), the forum's and board's keys, and the key that closes a plugin's pop-up, space or panel.
- **`motion`**: whether the window moves, such as a column sliding out in a narrow window or pop-ups easing in. `"auto"` is on unless macOS Reduce motion is on, or set `"on"` or `"off"`.
- **`tabIcons`**: how each tab is marked in Closed tabs and other lists. `"emoji"`, `"symbols"` (a coloured shape per tab instead, for terminals that draw emoji badly) or `"off"`.
- **`clock`**: how InOut writes a time, `"24h"` (15:04) or `"12h"` (3:04pm). The times in your notes, and those you type in settings, stay on the 24-hour clock.
- **`column1Width`** (27 to 60) and **`column2Width`** (28 to 80): the widest the columns get. The session always keeps 80 columns, so in a window without the room the columns are narrower than that. Wider columns also leave less for a side view or panes beside the session: a window 200 characters wide has room for them at the usual widths, but not with both columns at their widest.
- **`keyPopup.delayMs`**: goes up to 2000, and a negative one gives the default 300.
- **`wheelLines`**: how many lines one step of the mouse's wheel scrolls, 1 to 20, in InOut and in full-screen programs that don't read the mouse, such as `less`. One that does, such as Claude, decides for itself.
- **`notify`**: whether InOut sends desktop notifications at all (macOS, or Linux through D-Bus). It doesn't change the notices inside InOut or the list of notifications.
- **`notifications.needsYou`**, **`notifications.finished`** and **`notifications.stopped`**: which ones you get. With only `finished` off you hear when a session is stuck but not each time one is done. The weekly suggestions' own notices have no switch here, but go by `notify`, the sound and the quiet time.
- **`notifications.sound`**: `"off"` or one of the Mac's sounds, such as `"Glass"`. macOS shows InOut's notifications as Script Editor's (or terminal-notifier's, with `notifications.click` on), so that needs sounds allowed in System Settings. On Linux any of them is the desktop's message sound.
- **`notifications.quiet`**: a time of day when nothing is sent, such as `"22:00-07:00"`, or `"off"`. It goes by the clock on the wall, so the night the clocks change it still ends at 07:00. It holds for a session that needs you too, and nothing is sent afterwards: the notifications list has what your sessions did, and those that still need you are marked as they always are.
- **`notifications.click`**: clicking a notification brings your terminal to the front and takes InOut to the session it's about. It's for a Mac with [terminal-notifier](https://github.com/julienxx/terminal-notifier) (`brew install terminal-notifier`), as the Mac's own way to show one has nothing behind a click. Turning it on sends one to try. If you don't see it, allow terminal-notifier under Notifications in System Settings: macOS drops its notifications without a word until then, so you'd get none. In Warp the click goes to the pane InOut is in, elsewhere to the terminal's app. It needs an InOut window open.
- **`agent`** and **`model`**: what a new session runs when it, its role and its project don't say (see [docs/agents.md](agents.md)).
- **`reopenTabs`**: whether tabs whose programs were lost (after a restart or a crash) start again when the server starts. Tabs whose programs still run always come back. With it off, those tabs go to Closed tabs instead, so `ctrl+shift+t` or the prefix then `H` brings back any of them, and a float's shell whose program was lost isn't started again either. A tab whose plugin space still runs is started again anyway, so that program isn't stopped.
- **`scrollback`**: how many lines each tab keeps to scroll back through, from 1000 to 100000. A change is for tabs opened from then on, and for every tab once InOut's server restarts.
- **`tokenUse`**: `low` stops what InOut spends of your plan by itself, for when you're near a limit. It's off straight away, and `high` turns it all on again without making up for what was missed. What your own sessions use doesn't change, and that's usually far more. Settings says about how much InOut's own calls come to in a day, once it has counted a full one. On `low`:
  - No session's summary is written, and no quick question's answer card. The last one stays, with the time it was written. "Summary off: token use is low" stands where one is missing, and clicking it opens the setting. `r` in the session's record writes one now.
  - No decision is checked by a model before you see it, so each says so, and one a session would have settled itself waits for you. `v` on a decision has it checked. A session that asks you something in chat isn't sent back to put it in the decisions pane: you're told of it instead.
  - No session is asked its [closing questions](sessions.md#closing-questions) by itself, even with `askClosingQuestions` on. You can still ask one by hand.
  - Sessions aren't told to record their [loose ends](sessions.md#loose-ends). Those already recorded still show, and you can still send a session back to finish them.
  - No session is asked to answer your message point by point.
  - A main agent isn't told that a session under it has [a command starting programs without end](troubleshooting.md#a-command-that-starts-programs-without-end). You still are.
  - The weekly suggestions don't start by themselves, and one InOut had started ends. `inout improve run` still starts one when you run it yourself, and that one carries on.
  - The harness and your standing projects' main agents open without their first message, and wait for yours. A main agent isn't asked to write what its project is about.
  - A session about to change what another has already changed isn't told. Both rows still get their `≈`.
  - A forum post its author marked as able to wait doesn't wake that session, and comes with its next turn however long that is. Other posts still wake the sessions they're for, as they do on `high`.
  - A session that read a forum post since corrected is told in fewer words, without the old ones.
  - Everything you ask for still goes ahead, such as improving a prompt. So does what keeps your work safe: a main agent is still told when a session under it stops part way.
  - A plugin is told the setting, and what it spends is up to whoever wrote it.
- **`askClosingQuestions`**: whether InOut asks quiet sessions their [closing questions](sessions.md#closing-questions) by itself. It spends your plan, so it's off until you turn it on, and it never asks by itself while `tokenUse` is `low`. That section has what it's reckoned to cost, and what it really cost shows beside the answers when InOut can work it out.
- **`sleepAfterHours`**: how many hours a Claude session can sit idle before InOut ends its Claude to free its memory, up to 168. 0 is never. The tab stays where it is and resumes its conversation when you open it, or when a forum post or an answered decision is for it. One whose git worktree has gone since waits for you to say where it opens. A session never sleeps while it's working, needs you, is flagged or showing, holds something half typed or runs something it started. Nor does a project's main agent.
- **`archiveAfterHours`**: how many hours a project has to be finished and quiet before it archives itself, up to 720. 0 is never. Its tabs stay open, hidden with it, and `u` in Archived brings it back. A repo's own project and standing projects never archive themselves.
- **`harness.freshAfterMinutes`**: how long the harness can sit idle before opening it starts a fresh Claude in its tab, from 0 to 1440. 0 starts it fresh every time it's opened while idle.
- **`contextWindows`**: a model's context window in tokens for the context figure, for example `{"<model id>": 400000}`. A model not listed gets 200k, or 1M for a 1M-context model.
- **`improvements.enabled`**: whether InOut starts a run each week that suggests changes to your instruction files. With it off, `inout improve run --force` still starts one. It's also off after a start while `settings.json` can't be read, or while this setting itself has a mistake in it. A run's session is in the Weekly suggestions project.
- **`improvements.day`** and **`improvements.time`**: when the run is due, in local time. If InOut isn't running then, it starts when InOut next does. With a mistake in one of them, the Weekly suggestions page and `inout improve status` say what it is rather than when the next run is.
- **`improvements.excerpts`**: whether the weekly digest of your Claude transcripts (`inout improve digest`) may quote short redacted lines of what you typed, for the weekly session to read. Off, as it is until you switch it on, the digest has only counts and labels.
- **`lookForUpdates`**: whether InOut asks GitHub every 6 hours for a new release, and asks you before it installs one. `inout update` works either way.
- **`autoUpdate`**: whether a new release it finds is installed without asking you.
- **`shareTools`**: whether one program runs InOut's own tools for every session's Claude. Off, each session has a whole one of its own, which takes about 9 MB more for each. Turning it off needs no restart: open sessions change over by themselves, also when the shared program has hung or keeps ending. A call under way then is answered with an error saying it may or may not have been done. Turned on again, a session shares from when its Claude next starts. It's also off after a start while `settings.json` can't be read. At most 16 sessions in one tab share it, and any more there have their own.

If InOut starts while `settings.json` can't be read, it neither updates nor archives by itself. The same goes for either one alone when what it's set to can't be read. A project with its own `archiveAfterHours` still goes by that. One whose own can't be read isn't archived, and in the same way its sessions aren't put to sleep while its `sleepAfterHours` can't be read.

### Your own shortcuts

Change a key in Settings, in the Keys group. It has a row for everything InOut and your plugins can do, with its direct key (any time) and its key after the prefix.

1. Go to the row and press `enter`, then the new key. That sets the direct key.
2. For the key after the prefix, press `right` on the row in the list instead of `enter`, then the key. If you're already in the row, `down` then `enter` does it.
3. If nothing else has the key, it's set at once, and it works and shows everywhere straight away.

- **While it waits,** the next key you press is the new one, even one InOut uses. A direct key needs ctrl, alt or cmd, or to be a function key. If a key can't be used, it says why and goes on waiting. `esc` or a click anywhere stops it.
- **If something else has the key,** you're told what, and can use it here, swap the two (when this one has a key to give), press a different key or leave both as they were.
- **You're also asked** when the action would lose another key of its own, and before it takes `ctrl+d` or `ctrl+z`.
- **A key that shells and Claude use** is set, and the row says what your sessions no longer get.
- **To take a key away,** press `enter` on the row, `esc` to stop it waiting, then `backspace`. `up` and `down` go between the row's keys, "Use default" puts them back and `ctrl+z` undoes the last change.
- **The prefix** is "First key of a shortcut" there. It needs ctrl or alt, and you're shown what changes before it does.
- **If you get stuck,** the prefix then `:` always opens the palette, and Settings is in it.

**In `settings.json`,** `keys` is what that writes, by the action's name:

| In `keys` | What it does |
| --- | --- |
| `{"new-tab": "ctrl+n"}` | Gives it another direct key |
| `{"new-tab": ""}` | Leaves it without a direct key |
| `{"forum": "prefix F"}` | Gives it another key after the prefix, in place of the one it had |
| `{"forum": "ctrl+n prefix F"}` | Does both |
| `{"forum": "none prefix F"}` | Takes the direct key away and changes the other |
| `{"forum": "prefix none"}` | Leaves it without a key after the prefix |

- **A direct key that's ordinary typing,** such as `g`, works when it's set in the file, but you can't type it in a session any more, and a notice says so. Modifiers go in any order, and `cmd` works for `super`.
- **A key you take from another action:** the one that has it by default then has none after the prefix until you give it one. It's still in the palette.
- **For a character shift makes,** write the character: `prefix !`, not `prefix shift+1`.
- **Keys you can't have after the prefix:** `:` is always the palette's (unless `:` is the prefix), and the prefix itself and `esc` can't be given to anything. A notice says so, and the action keeps the key it had.
- **Two of yours with the same key:** a notice says which has it. None can be the prefix.

**Action names.** The names are `new-tab`, `new-claude-tab`, `new-agent-tab`, `reopen-tab`, `go-to-needs-you`, `stuck-card`, `stop-programs`, `carry-on-at`, `finish-up`, `start-goes`, `compare-goes`, `save-command`, `usage-budget`, `closing-questions`, `loose-ends`, `tour`, `last-project`, `go-back`, `session-decisions`, `what-it-decides`, `toggle-motion`, `toggle-theme`, `change-layout`, `group-by-stage`, `notifications`, `tab-history`, `next-tab`, `prev-tab`, `next-place`, `prev-place`, `move-tab-earlier`, `move-tab-later`, `go-to-tab-1` to `go-to-tab-9`, `close-tab`, `rename-tab`, `clear-agent-notes`, `reload-tab`, `reload-all-tabs`, `carry-on`, `focus-project`, `leave-focus`, `stop-good-moments`, `copy-mode`, `grab`, `copy-menu`, `rewind`, `pins`, `pin-copied`, `side-view`, `split-pane`, `split-with-last`, `split-with-main`, `new-shell-right`, `new-shell-below`, `new-claude-beside`, `arrange-panes`, `resize-left`, `resize-down`, `resize-up`, `resize-right`, `fill-panel`, `take-out-pane`, `even-panes`, `last-pane`, `swap-pane-previous`, `swap-pane-next`, `previous-session`, `overview`, `catch-up`, `while-away`, `who-waits`, `end-wait`, `palette`, `float`, `global-float`, `zoom`, `help`, `settings`, `project-settings`, `themes`, `reload-settings`, `save-setup`, `load-setup`, `undo-setup`, `harness`, `top-harness`, `project-picker`, `move-tab`, `forum`, `board`, `notes`, `record-float`, `session-timeline`, `improve-prompt`, `project-changes`, `focus-left`, `focus-down`, `focus-up`, `focus-right`, `focus-list`, `detach` and `quit-all`. A plugin command's id (`tally.reset`) works the same way, but it can't take a key InOut has.

### Plugins' own settings

`plugins` holds each plugin's own settings by its id, for example `{"tally": {...}}`. InOut passes a plugin its entry untouched, when it starts and again whenever it changes, so a change applies without a restart. A plugin's value is only shown when the plugin says it's a switch, a number, one of a few choices or a text that may be shown, and it is one. A text that looks like a password isn't shown even then. Anything else could be a password, so Settings, the list of changes and `inout config` say "set, not shown". Changing one starts from an empty box, and `enter` on nothing keeps what it has. A number out of range shows the same way, with what it has to be, and the plugin still gets what's in the file.

### The Settings page

The prefix then `,` (or `ctrl+shift+,`, or "Settings" in the palette) opens Settings, the last tab of the global float before its shells. ⚙ in the bar along the top does too. The same key closes it. So does `esc` from its list: with vim keys on, press it twice, as the first stops the typing.

Its groups are down the left, a group's settings are in the middle, and at the right is the selected one: what it does, its choices, its default, and when a change takes effect if that isn't at once. The ones that change the look have a small picture of what you'll see. In a small window the selected one is under the list, and going into it gives it all the room.

A right click opens Settings on what it's about, in a terminal that passes right clicks on (iTerm2 keeps them for its own menu):

| Right-click | Opens |
|---|---|
| A notification popping up, one in the list, or 🔔 | Notifications |
| A project's name in the projects list | That project's own settings, on its colour |
| A shortcut in the bottom bar | That shortcut, to change its key |

Everything else gets its right clicks as before, a program in a tab included.

Start typing to find a setting, by its name, by what it does, by one of its choices or by its name in `settings.json`. Settings opens with nothing typed, on the setting you were last on, or as you left it when there's something in it you haven't saved. It finds one with a letter wrong or missing too. `esc` clears what you typed. With vim keys on, that's the second `esc`.

| In the list | |
|---|---|
| Letters | Type in the finding line |
| `up` / `down`, `ctrl+k` / `ctrl+j` | Move |
| `left` / `right` | Change the selected one: the next choice, or a step up or down. On a theme, a setup to save or load, a shortcut, a model, a project that's always there or a plugin's setting InOut doesn't know, `right` goes into it |
| `enter` | Go into it. One that's typed (a number, a name, a description) opens its box, ready to type in. In one with choices, letters are keys |
| `tab` / `shift+tab` | The next group or the one before. From what you've found, the group it's in |
| `esc` | With vim keys on, stop typing: `j`, `k`, `gg`, `G`, `ctrl+d` and `ctrl+u` then move, `i`, `a` or `/` types again, and no other letter does anything |

| Inside a setting | |
|---|---|
| Arrows (`hjkl` with vim keys) | Move between its choices. A number changes with `left` and `right` in the list, and with its `‹ ›`. With nothing to choose between, up and down go to the next setting |
| `enter` | Use that choice, or save what's typed. For one that can't be empty, `enter` on an empty box puts it back to the default |
| `shift+enter` | In a description, a new line |
| `tab` | In the empty box of a project's model or description, put it back: the model to your main settings', and the description to one nobody has written, which an agent still can. `enter` there means none |
| `u` | In one with choices, use the default. For any other there's a button |
| `space` | For one with choices to pick from, move Settings to a few rows at the bottom to see the window. `left` and `right` go on changing it, `up` and `down` go to another setting, and `space` or `esc` brings Settings back |
| `esc` | Back to the list. If something's typed and not saved it says so first, and a second `esc` leaves without it. A project's text that's being saved can be left, and if it's refused, it's in its box when you go back. With vim keys on, the first one in a line only stops the typing |

By mouse, a click on a value in the list turns over one that has two choices, and goes into any other. A click on a name only selects it, and one on "3 more" under a list shows more of it. Going anywhere else with something typed asks first, each time it's somewhere new, and closing Settings keeps what's typed. A setting that isn't what InOut comes with has a `*`, each group says how many of those it has, and Changed at the top lists them all. One with a mistake in the file has a `!`, and says what's wrong and on which line.

`ctrl+z` undoes the last change, then the one before it, whichever group it was in and whether it was one of your own settings or a project's. A wide window has the last change along the bottom with an Undo button, and a small one says it in the bottom bar.

- **What counts as one change:** pressing an arrow a few times on one setting, less than five seconds apart, is one.
- **Undoing one alone:** Changed also lists what was changed, by whom and when, and `⏎` on one undoes that one.
- **Changed again since:** if another window, an agent or an edit by hand has changed the setting since, undo leaves it as it is, says so, and offers the one before.
- **While a change is still being saved,** undo does nothing and says so. While a text box is up `ctrl+z` doesn't undo a setting.
- **"Put all back to how InOut comes"** is in Changed too. It asks first, leaves projects' own settings and your plugins' extra ones alone, and one undo brings it all back. A setting whose value isn't kept (see the next line) stays as it is and is named there, and if the file has got one since, nothing is changed and it says which.
- **Never kept:** a value that looks like a password or key isn't kept in the list, and neither is a plugin's text unless the plugin says it may be shown (see [Plugins' own settings](#plugins-own-settings)), so that change can't be undone.

The list is `setting-changes.jsonl` in InOut's state folder, not in `settings.json`. A change goes in it just before it's made, so if InOut is stopped in between you don't lose an undo. A change that was never made is taken out of the list when InOut next starts.

If you close the window while another InOut is saving settings, it waits up to 10 seconds to save yours, says so, and tells you if it couldn't.

Each change is written to `settings.json` straight away and applied in every window. Only that setting changes: the file's order and anything InOut doesn't know stay as they are. Putting one back takes it out of the file.

- **A change that can't be saved** says why beside the setting, and the old value comes back. A number out of range is refused, and so is a change that would put a mistake in the file.
- **A `settings.json` that doesn't parse** is never written. Settings shows what InOut is using and says why.
- **Shortcuts,** the prefix among them, are in the Keys group: see [Your own shortcuts](#your-own-shortcuts).
- **To see the file itself,** click "In settings.json" at the foot of a setting, where there's room for it, and it opens in the `edit` program as a new tab. No letter opens it. You don't have to: every setting can be changed in Settings. "Reload settings" in the palette applies a hand edit at once.
- **Leaving:** closing Settings keeps what you were typing, and going to another setting asks before it drops it. Once `esc` has closed Settings, another within half a second is dropped, so that one too many doesn't stop a session.
- **"How much a model can hold"** has a row for each model your open and recently closed sessions used, and each in the file. Pick 200,000 or 1,000,000 tokens, type a size such as `400k` or `2M`, or let InOut work it out. "Another model" takes one that isn't listed.
- **"Projects that are always there"** has a row for each project and one to add another, with its name, folder, role and first message. `home`, and anything else InOut doesn't show, stays in the file as it was.
- **In both,** `tab` goes to the next box or button, `enter` saves, and `esc` leaves, asking first if something isn't saved. One with a mistake in the file has its own `!`, and is put right there.
- **Each plugin** has its settings under its name. What it has in the file but doesn't declare is there too, as "set, not shown": type a new one or take it out. "Set something not listed" is for a setting only the plugin's instructions name. What's kept for a plugin that isn't installed is under its id.

"Switch with light and dark mode", beside Theme, makes `theme` a pair. Your theme goes on the side it's like, with the last one you used on the other, and each side then has its own row. Off, it's the theme that's showing.

### Asking an agent to change a setting

Tell any session what you want: "make my theme Nord", "no notifications after ten", "put sessions to sleep after a day". It changes the setting with the `settings` tool or `inout settings`, it applies as if you'd done it on the settings page, and the change is in the same list, with the session's name. "Undo that" puts it back, and so does `ctrl+z` on the settings page. An agent can also undo a change you made, but only when it gives that change's id.

These ask you first, in a box in InOut's window with the old value and the new one, because they stop agents doing something, decide which programs run, let an agent do more, send more to a model, could leave you without your shortcuts, or could hide a session that's stuck on you: `whenStuck`, `stopPkill`, `stopServerCopies`, `shell`, `view`, `edit`, `notifications.click`, `agent`, `plugins`, `standingProjects`, `lookForUpdates`, `autoUpdate`, `shareTools`, `improvements.enabled`, `improvements.excerpts`, `askClosingQuestions`, `tokenUse` (unless to `low`), `prefix` and `keys`. Undoing one asks as well. With no window open the agent is told so and nothing changes. The box guards against a mistake or an agent that has been misled. An agent that can run commands runs as you, so it could still edit the file itself.

"Put all my settings back as InOut comes" is one change, asked about once and undone by one id (`inout settings all --clear`). A setting whose value isn't kept for undo stays, and the agent says which.

"Make me a warmer Nord" works too. An agent can make a theme from another, and change, rename or delete one of yours, with the `themes` tool. Each can be undone, InOut's own themes never change, and you aren't asked first. "Show me the light one" flips a light and dark pair until the computer next changes.

A list or a table, such as `edit` or `keys`, is given whole, so an agent reads what's there first. A value that looks like a password or key isn't shown to the agent, and changing one can't be undone, which the box says. An always-there project's prompt that has a word like password, key or token in it isn't shown either, as InOut can't tell which words are the password. The agent can't write over it by giving back what it was shown or leaving it out.

A plugin may keep a password under any name, so an agent only sees a plugin's setting when the plugin says it's a switch, a number, one of a list of choices or a text that may be shown. Any other is "set, not shown", and changing one can't be undone, as the old text isn't kept. The box says so, and how long the new text is: `v` shows it, there only, and `v` again hides it.

### Moving a setup to another computer

`inout config save` writes your setup to `~/inout-setup.json`, or to a file you name: your settings, your own themes and agents, and the roles you wrote or changed. Copy it to the other computer and run `inout config load <file>` there. It shows each thing that would change with what it is now, what the file could start or tell Claude to do, and what doesn't fit that computer, and changes nothing until you say yes. `inout config undo` puts back what was there, and run again it brings the loaded setup back. Settings has all three under Setup, and the palette opens each there: "Save this setup to a file", "Load a setup from a file" and "Undo the last setup loaded". Loading and undoing show there what they would do, and `y` does it only once you've been to the end of that. `r` shows any roles in full.

- Loading joins. The file wins where both computers have something, one key, one plugin setting and one standing project at a time, and what only that computer has stays.
- Settings you never changed aren't in the file, so each computer keeps its own default shell and editor.
- What doesn't fit is left as it is there: a program or plugin that isn't installed, a standing project whose folder or role isn't there, a role for an agent that isn't there, or something that InOut is too old to know.
- An agent of yours whose program isn't installed there is loaded, and `load` says so, but new sessions keep the agent that computer has. One that would stop an agent that works there now is left out. The default model goes with the default agent: if one is left out, so is the other.
- Projects, sessions, notes, history, projects' own settings and which plugins are installed aren't in it. Nor is anything that looks like a password, key or token, or a plugin's value that Settings doesn't show, all of which `save` names. What was left out stays as it is on the computer you load the file on. An always-there project is saved without its prompt when that has a word like password, key or token in it. The file has its name under `promptsLeftOut`, and loading it keeps the prompt that computer has. The check for passwords can miss one outside a plugin's settings, so read the file before you give it to anyone.
- A setup can name programs to start, agents included, and hold roles, which tell an agent what to do. Only load one from someone you trust. A theme on its own can only set colours: copy and paste one from the list of themes instead.
- Without a terminal to ask on, `load` only shows what it would do.

What was there before a load is kept in `setups/` in the state folder.

If you keep `~/.config` in a dotfiles repo, that works too: `settings.json` and the files in `themes/`, `agents/` and `roles/` can be links, and InOut writes through them. Leave `inout.sock` out of the repo. Changes then go both ways, without the checks above.

State is in `~/.local/share/inout/` (or `$INOUT_STATE_DIR`), such as `tabs.json`, `repos.json` (each repo's colour), `work.json` (every project), a `projects/` folder with each project's own folder, a `harness/` folder (the harness's working folder, with `memory.md` and `memory-ended.md`), `notifications.json` (the notification list's history), `closed.json` (the recently closed tabs), `steps-said.json` (how much each project and session decided when InOut last heard), `plugin-calls.json` (when each plugin began calling for you on a tab), `tab-record.jsonl` (every tab that opened or closed), `tabs-copies/` (dated copies of `tabs.json`), `app.json` (what's folded in the lists, whether sessions are grouped by stage, which notifications you've read, and the last dark and light themes), `theme-side.json` (which theme of a light and dark pair shows), `server.log`, `app.log`, a `perf/` folder with the log of slow moments (see [When it's slow](troubleshooting.md)), a `plugin-<id>.log` per plugin, a `holders/` folder with one holder per tab, a `bin/` folder with the small program that holds a tab (the server writes it from inside `inout`, tries it, and deletes other builds'), a `zsh/` folder with the lines InOut starts zsh with, a `side/` folder with each session's side view, `splits.json` (the splits, while there are any), `finishing.json` (the sessions asked to finish up and stop, while there are any), and a `pins/` folder with the text of each pin open in a space tab. The server's socket is `inout.sock` in the config folder, and roles are in its `roles/` folder.

### A project's own settings

The prefix then `.` opens the settings of the project you're in, and so do `.` on its row in the projects list, a click on its name at the top of the sessions list, and "Open ...'s project settings" in the palette. It's Settings again, on the last group, This project, and the same keys work. What the project has of its own is first, with a `*`, and then what it has from the main settings. Beside each is where its value comes from, and for one of its own what it would be without it: "Use main settings", or `u` inside the setting, goes back to that. `enter` on a box you haven't changed saves nothing.

| Setting | What it is | When it's left out |
| --- | --- | --- |
| Name | What the project is called. A repo's own project is named after the repo's folder and can't be renamed | It always has one |
| What it's for (`about`) | A sentence or two on what the project is for, at most 500 characters. `enter` opens a box for it, where `shift+enter` is a new line and `enter` saves | "No description yet" |
| Colour (`colour`) | The project's colour, as `"#rrggbb"`: `←`/`→` go through a few, and `enter` mixes another: type it, or turn the dials for hue, lightness and strength under the rows (`←`/`→` turn, `tab` goes to the next, or click). A `▪` goes before the project in the projects list, and its name at the top of the sessions list takes the colour. On a repo's own project it colours the heading. It's adjusted to read in the theme you have, and the page says when it's like the colour of a state, such as needs you | It looks as it did |
| Git repo | The repo it's under in the projects list: type a repo's name or any folder in it | The one its sessions are in |
| Agent for new sessions (`agent`) | The id of the agent its new sessions run, for example `"codex"`, unless their role says. Harnesses always run Claude | The one in your `settings.json`, else `claude` |
| Model for new sessions (`model`) | That agent's model. `""` is the agent's own default | The one in your `settings.json`, unless the project has an agent of its own |
| Desktop notifications (`notify`) | Whether its sessions send desktop notifications. On here, they send even when the main setting is off | The one in your `settings.json` |
| Put sessions to sleep (`sleepAfterHours`) | How long one of its sessions sits idle before it sleeps, 0 to 168 hours. `0` is never | The one in your `settings.json` |
| Archive projects (`archiveAfterHours`) | How long it has to be finished and quiet before it archives itself, 0 to 720 hours. `0` is never. A repo's own project and standing ones never do | The one in your `settings.json` |
| When a session is stuck on you (`whenStuck`) | `"notification"`, `"card"` or `"box"` (see [How much a session decides](sessions.md#how-much-a-session-decides)). A session can have its own | The one in your `settings.json` |
| Stop project at % of account usage (`weekBudget`) | Its sessions stop once this much of your weekly Claude usage is gone, 1 to 100. `0` is never, so no budget (see [A usage budget](sessions.md#a-usage-budget)) | Never |
| How to stop at that usage (`weekBudgetStop`) | `"finish"` has each session finish its step, commit and leave a file, starting 2% before. `"now"` pauses each where it is | `"finish"` |

What's set here is kept in a `settings.json` in the project's own folder (the one `project_path` gives), with only what differs from yours, and a click on "In this project's settings.json" at the foot of one opens it. The name and repo aren't in it: they're the project's own record, the same as a rename in the projects list or `project_set_repo` changes. The top level isn't a project, so there the prefix then `.` opens the main settings and says so. A repo with no project of its own has no settings either.

`about` is what a project is for, true for its whole life, and never how far it has got. The sessions list has it under the project's name, with what the main agent is doing now under that, quieter (`Now: prefix s being fixed after review`). It's also beside the project in the project picker, under the list for a project in the palette, and on its main agent's card in the Overview. Each session in the project is told it when it starts. `project_create` takes it, for a project that has none. When a project has none, InOut asks its main agent to write one, once, along with the next prompt it gets. If you've written one by the time it answers, yours stays. Tell an agent to change it and it does. Setting it to `""` keeps it empty, and then nothing asks. A main agent that was already running when you updated InOut hasn't the `settings` tool, and reloading its tab doesn't give it one. It's asked once it has been started again: closed and reopened, or woken after sleeping.

Any session in the project can change them for you with the `settings` tool or `inout settings`, and any main agent can in every project: "make this project's colour green", "stop notifications from the kitchen timer project". The answer has the change's id, which puts the old value back. A change to the usage budget may ask you first, and so does one from a session outside the project. Changing the agent takes out the model chosen for the old one. You can edit the file by hand too: the server looks at it every few seconds. Any other setting there is ignored with a notice, `shell`, `view` and `edit` above all, because agents can write to that folder and those run commands. A bad value costs only itself. While the file isn't JSON, the project keeps the settings it had, or after a restart of InOut's server follows yours. An archived project keeps its settings.
