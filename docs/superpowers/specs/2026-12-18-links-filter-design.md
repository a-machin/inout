# Links list: filter by typing, and URLs / Files groups

A short design for a follow-up to the links plugin (prefix then `l`).

## What A asked for

1. Groups in the links list: URLs and Files, so it shows only web links or only file paths. All by default.
2. Typing while the list is open filters it as you go, on the link's text.

Keys that already do something (pin, Enter, moving) have to keep working beside typing. The list is drawn by InOut for any plugin, so this is built as a list feature other plugins can switch on, and lists that don't look and behave as before.

## Approaches

- **In the window, from rows it already has (chosen).** The window filters the rows the server already sent, so typing waits on nothing, as opening the list already does. Each row says which group it's in.
- **The plugin filters.** Each keystroke goes to the plugin with `list/query` and it sends rows back. Lets a plugin search things it hasn't sent, but every key waits on a round trip and every plugin writes its own matching. Not needed for links.
- **Links only, in the links plugin's own space.** No change to the shared list, but A asked for it to be shared if the list is shared, and it is.

## The design

Manifest, on `[[lists]]` (both optional, an addition at API level 1):

- `filter = true`: typing filters the rows on their text.
- `groups = [{ id = "urls", label = "URLs" }, { id = "files", label = "Files" }]`: Tab and shift+Tab cycle All, then each group. A row says its group with `group` in `list/set`. A row with no group shows only under All.

With `filter` on, a list key that types (one printable character, or `space`) is refused, since typing would never reach it. ctrl+p, normally refused as a move key, is allowed (d363, pin key, is open: ctrl+t first, then found it opens a new tab everywhere else).

Keys in a list with `filter` (d361 is open; built as its recommendation meanwhile):

| Key | Does |
| --- | --- |
| letters, digits, space, punctuation | add to the filter |
| backspace, ctrl+u, ctrl+w, alt+backspace | take from the filter |
| Tab / shift+Tab | next / previous group (only with `groups`) |
| arrows, ctrl+n / ctrl+p, pgup / pgdown, home / end | move, as before; j/k type even with vim on. A list that filters may take ctrl+p as one of its keys, and then it doesn't move |
| Enter | the list's Enter, as before |
| Esc | clear the filter if there is one, else close |
| the list's own keys | as before (links' pin becomes ctrl+p) |

Matching is case-insensitive substring on the row's text, keeping the plugin's order (newest first for links). Changing the filter or the group puts the highlight back on the top row.

Drawing: the filter goes in the title (` Links › pull `), the groups in the box's bottom edge with the one showing in brackets (` [All]  URLs  Files `). Rows keep their place, so clicks and the pin column are unchanged. With rows but none matching, the list says `Nothing matches "pull" in Files` (or the parts that apply). With no rows at all it says the list's `empty` as before. The bottom bar adds `⇥ <next group>`, and while the filter is empty the title says ` Links › type to filter `.

Links plugin: `filter = true`, groups URLs (web links, pull requests, artifacts) and Files, pin on ctrl+p, each row's `group` from its kind.

## Calls I made

- Pull requests and artifacts count as URLs.
- The filter and group start fresh each time the list opens.
- Substring, not the palette's fuzzy match: with URLs, fuzzy matches nearly everything on two letters.

## Not doing

Clicking a group in the bottom edge, and searching the URL behind a shortened link's text.
