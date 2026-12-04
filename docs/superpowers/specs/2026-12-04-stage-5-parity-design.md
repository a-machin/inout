# Stage 5: Parity

This document covers what stage 5 builds now: the settings page, the two settings the floatterm had that InOut lacks (the tab bar's width and reopening tabs on start), and the small gaps a sweep through the floatterm found. Bigger gaps go into the roadmap. Branch `stage5-parity`.

A asked on 4 December to finish the roadmap. A switched to InOut early, so this stage is about the floatterm features still missing, not a switch-over date.

## Not in this stage

- The overview of every Claude tab. The Projects and harness session builds it as part of its home page (agreed with that session on 4 December, decision d61). The roadmap says so.
- The InOut skill for Claude. It needs notes and Asks, which the Notes and Asks session is building as plugins. Left as a roadmap note for when they're on main.
- Anything in stage 3 (the Stage 3 early session is finishing it).

## Two new settings

| Setting | Default | What it does |
| --- | --- | --- |
| `tabBarWidth` | `28` | The full tab bar's width in columns, border included, 16 to 60. Out of range is clamped on load. |
| `reopenTabs` | `true` | Whether tabs whose program was lost come back with a new program when the server starts. |

**Tab bar width.** `layout.FullBarCols` becomes the default of a width passed in. `layout.BarCols(cols, width, rail, zoom)`: the full bar shows when the window is at least `width + 72` columns (100 at the default, as today), a rail below that down to 60, nothing below 60. Everything that uses `FullBarCols` (the rail slide in `motion.go`) uses the setting. The rail stays 4. Only the app reads it.

**Reopen tabs on start.** In the floatterm, on meant starting nvim in a folder brought back last time's tabs (Claude tabs resuming, shells fresh), and off meant nothing was saved or asked. InOut tabs keep running when the window closes, so this only matters when the programs themselves are gone: after a Mac restart or a crash. With `reopenTabs` off, `Start` still reattaches every tab whose holder answers, and still holds aside ones it can't speak to, but a tab whose holder has gone without an exit file is not started again. It goes to the front of the tab history (`closed.json`) instead, as if it had just closed, so `ctrl+shift+t` or the prefix then `H` brings back any of them. Floats and panels whose tab went are dropped as now. Decision d62.

## The settings page

A page over `settings.json` inside InOut, so changing a setting doesn't mean finding the file and restarting. It looks and moves like the notification list and the tab history: dropped from the top centre of the tab area in the raised box, with the same keys and vim keys.

```
╭ Settings ───────────────────────────────────────────────────────╮
│ Vim keys                 ‹ on ›   off                            │
│ Prefix                   ctrl+b                                  │
│ Tab bar width            ‹ 28 ›                                  │
│ Reopen tabs on start     ‹ yes ›  no                             │
│ Top bar                  ‹ shown ›  hidden                       │
│ Tab icons                ‹ emoji ›  symbols  off                 │
│ ...                                                              │
│ Shell                    /bin/zsh                                │
│ Keys                     2 set                                   │
│──────────────────────────────────────────────────────────────────│
│ The full tab bar's width in columns, 16 to 60.                   │
╰ h/l change   enter edit   e settings.json   j/k move   esc close ╯
```

**Opening it.** The prefix then `,`, or "Settings" in the palette. The action is `settings` in `keys`, with `ctrl+shift+,` (and `ctrl+<`) as its direct key, as in the floatterm. The prefix then `,` again, or Esc, closes it. A click outside closes it.

**Rows**, in this order, one per setting:

| Row | Setting | Kind |
| --- | --- | --- |
| Vim keys | `vim` | on / off |
| Prefix | `prefix` | a key: Enter, then press the key |
| Tab bar width | `tabBarWidth` | number 16 to 60, step 2 |
| Reopen tabs on start | `reopenTabs` | yes / no |
| Top bar | `topBar` | shown / hidden |
| Tab icons | `tabIcons` | emoji / symbols / off |
| Line numbers | `lineNumbers` | copy / always / off |
| Key popup corner | `keyPopup.corner` | bottom-left / bottom-right / top-right / top-left |
| Key popup delay (ms) | `keyPopup.delayMs` | number 0 to 2000, step 100 |
| Motion | `motion` | auto / on / off |
| Desktop notifications | `notify` | on / off |
| Shell | `shell` | text |
| Scrollback lines | `scrollback` | number 1000 to 100000, step 1000 |
| View program | `view` | text, split on spaces |
| Edit program | `edit` | text, split on spaces |
| Keys | `keys` | shown only: "2 set", edited in the file |
| Context windows | `contextWindows` | shown only |
| Plugins' settings | `plugins` | shown only |

The rows come from one table (`settingsRows` in `internal/app/settingspage.go`), so a later setting is one entry. The Projects session will add its `harness.freshAfterMinutes` row there.

A choice shows every value with the current one in `‹ ›` and the others muted, as in the floatterm; when they don't fit, only the current one shows, in `‹ ›`. A number shows its value, in `‹ ›` when selected. A line under the rows describes the selected row in a sentence, and says when it takes effect ("Applies to tabs opened from now on").

**Keys.** The arrows (`j`/`k`, `gg`, `G`, `ctrl+u`/`ctrl+d` with vim on) move. `←`/`→` (`h`/`l` with vim on) change the value: the next choice that way, stopping at the ends, or a step, clamped. Enter cycles a choice round, flips on/off, and opens a text box in place of the value for a number or text (the same vim-editing `Input` the rename uses); Enter in the box saves, Esc leaves it. A typed number out of range is refused with a strip notice ("Tab bar width must be 16 to 60") rather than changed. On Prefix, Enter shows "Press the new prefix" and the next key is the prefix; it must have ctrl or alt in it, else the strip says so and nothing changes. `e` opens `settings.json` with the `edit` program as a new tab after this one and closes the page. A click on a row selects it; a click on one of a choice's values picks it.

**Saving.** Each change is written to `settings.json` straight away. Only that key changes: the file's other keys, their order and values it doesn't know (a later setting, or one a plugin reads) stay as they are. The top-level object is read key by key in order, the changed value is replaced in place (or added at the end), and the file is written indented by two spaces, to a temporary file then renamed over it. A missing file is created with only the changed key. A file that doesn't parse is never written: the page shows the defaults, its description line says "settings.json can't be read: <error>. e to fix it", and changing a value is refused with the same notice.

**Applying.** After a save, the window loads `settings.json` again and applies it: vim keys, prefix and `keys` (rebuilding the keymap), top bar, tab icons, line numbers, the key popup, motion and the tab bar's width (resizing the tab as rail and zoom do). It then sends `settings-changed` to the server. The server loads the file again and swaps its settings (shell and scrollback for new tabs, view and edit, tab icons for new tabs, notifications, context windows), then sends `settings-changed` to every other window, which loads and applies it the same way. The server's settings become an `atomic.Pointer` read through one accessor, so the swap is safe under `-race`. Plugins' own settings still need `inout restart`, as the README says, and their row says so.

"Reload settings" in the palette does the same apply-and-tell-the-server for a hand edit of the file. The file is not watched.

## Parity sweep

A sweep through every floatterm file (keys in `init.lua` and `~/.config/nvim/lua/mappings.lua`, the tab bar's keys, every setting, both commands) against the README and roadmap. Most of it InOut already has or the roadmap already places in stage 3 or 4. The floatterm's own placement keys (moving and docking the float inside nvim, `:FloatTerm left|…`, `start_position`) and its saved sets per nvim folder don't apply, since InOut is the whole window and one server holds every tab.

Built here, as they're small:

- **Tab bar keys.** `q` leaves the bar as Esc does. `h`/`l` move the highlight up and down as `k`/`j` do (the floatterm's previous and next) and `H`/`L` move the tab as `K`/`J` do. With vim off they're ordinary letters the bar ignores, as now.
- **Key aliases.** `ctrl+shift+\` is also next tab, and `ctrl+alt+up`/`ctrl+alt+left` and `ctrl+alt+down`/`ctrl+alt+right` also move the tab earlier and later. The floatterm's `alt+i` for the float is left out: it's ordinary typing in some programs, and InOut never takes those.
- **The settings page's key.** `ctrl+shift+,` opens it as in the floatterm, plus `ctrl+<` for terminals that send that instead, as well as the prefix then `,`.
- **Key hints.** A `keyHints` setting (default `true`, the floatterm's `hints`) hides the strip's key hints when false. Counts, notices and plugins' strip text still show.
- **A Claude tab whose conversation has gone.** Restore and reopen check the transcript exists (`~/.claude/projects/*/<session>.jsonl`) before `claude --resume`; when it doesn't, the tab starts a fresh `claude` in its folder rather than a resume that exits at once.
- **What a restore did.** When the server starts and starts programs again (not when it only reattaches), one toast once it finishes: "Reopened 7 tabs", with "· 2 started fresh, their conversation had gone" when that happened. With more than one Claude tab to start, a toast first: "Reopening 5 Claude tabs, one every 1.5 s".

Put in the roadmap instead (bigger, or waiting on other stages):

- A restored shell tab showing what last ran in it (the floatterm's `last_command`): needs the command recorded per tab and a place in the row.
- A resume that exits straight away kept and tried once more at the next start before it's dropped.
- The tab bar along the top (`tabbar = "top"` in the floatterm).
- A size setting for the floating space (the floatterm's docked sizes).
- From the notes plugin: `ctrl+enter` typing a note's line into the tab's prompt, unsent. Plugins can only type into a tab while answering a Claude tool call today, so it needs a new permission.
- From Asks: an Ask offering a tab or closed session to go to (`floatterm-offer-tab`), and the summary run flagging a tab when Claude should have and didn't.

## Approaches considered

- **The page as a plugin** (a plugin popup over the settings file). Plugins can't rebuild the window's keymap or change its layout, so every change would need a restart, and it's InOut's own file. Built in instead.
- **Open settings.json in the editor and reload on save** (watching the file). Cheap, but it's not a page, you still need to know the names and values, and watching a file adds a moving part. Kept as `e` on the page plus "Reload settings".
- **A centred popup like the palette** rather than dropped from the top. The notification list, tab history and pins all drop from the top centre, and A asked for consistency with the notification list, so it drops.

## Left to the builder

Exact wording of each row's description line, the footer's short form when it doesn't fit, and the page's width (at least the toast's 60, at most 80 or the tab area less 4).
