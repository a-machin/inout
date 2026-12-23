# A lighter server

The server sends each window the list of tabs whenever one changes. With 100 tabs and five working that was 462 KB about five times a second.

## The tab list

1. `TabInfo.Command` is cut to 200 characters in what windows are sent. It names where copied text came from, which needs no more. A Claude started with a role has the role's instructions on its command line, 4 to 29 KB of them. The server keeps the whole line.
2. A window whose hello says `takesTabChanges` is sent only the tabs that differ from the last list written to it. That list has `changes: true`. It leaves out `projects` and `topbar` when they are as they were. `project` and `asked` are always there.
3. A list is sent whole when a tab opened, closed or moved, when `projects` or `topbar` became empty, first on a connection, and after one that couldn't be written.

The comparison is made as the list is written, against what was last written, so lists that replaced each other in the queue are joined up. The window's connection (`internal/client`) puts the whole list back together, so nothing in `internal/app` changes. An older window says nothing in its hello and gets whole lists. An older server ignores the field.

A list with no changes is still sent: a window may be waiting for one after asking for something.

## Finding a tab's repo

Git finds a tab's repo with a 2 s limit. One that ran out was asked again every 2 s, by every tab in the folder. Now tabs in one folder share one lookup, and a folder git couldn't answer for waits 4 s, then twice as long each time up to 2 minutes. At most four lookups run at once. A tab keeps the repo it's known to be in while git can't say.

## Quiet tabs

Every tab was refreshed (its program, folder, branch and session record) every 2 s. One whose screen hasn't changed for 10 s now has its holder asked for its program and folder every 10 s. Its branch and record are still read every 2 s, as they can change with nothing on its screen.

## Memory

The terminal emulator's buffer for long escape sequences grows as it's needed. See `third_party/x-vt/PATCHES.md`. Each tab still keeps two full screens, one of them hidden: about 1.35 MB each at 200x60. Packing the hidden one is left for later.

The server collects garbage once it reaches half of what's in use, where Go waits for as much again.
