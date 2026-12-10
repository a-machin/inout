# Popover follow-ups: shown-again signal, mouse under a short box, close question

This document covers three small follow-ups to the popover float (2026-12-09-dr-popover-design.md): telling a program when it is shown and hidden, keeping the mouse below a short popover's box off the popover, and naming the popover by its manifest title when closing it.

## Shown and hidden: focus reports

A popover's program keeps running while hidden, so a program that shows a list (the decisions overlay, say) has no way to know it should refresh when A opens it again. The size doesn't change, so there's no resize either.

InOut now sends focus reports, the same ones xterm, kitty and iTerm send: `ESC [ I` when a terminal is shown, `ESC [ O` when it is hidden. Only a program that asked for them with DECSET 1004 (`ESC [ ? 1004 h`) gets them, as in those terminals. The vendored emulator already checks the mode, so `Term.Focus(in bool)` in `internal/term` only calls its `Focus()` or `Blur()`.

The server decides when, in `client.show()`. A window's show says which terminal it focuses (`Focused`): the tab, or the float, popover or harness drop-down over it. When that changes the server sends the reports through the tab's input queue, so they keep their order with keys sent before and after. This covers more than popovers, which is deliberate: any program that asks for focus events gets them for plain tab switches and for space floats too. It costs nothing for programs that don't ask.

Choices:

- A page of the window's own over the tab (home, settings: a show with `Covered`) counts as hidden. A isn't looking at the tab, and it's the same rule the server already uses for waking tabs.
- Several windows: a terminal is focused while any window focuses it. It gets `ESC [ I` when the first window focuses it and `ESC [ O` when the last one stops (moves elsewhere, is covered, or closes). The alternative, reports per window, would send `ESC [ O` to a tab A is still looking at in another window, and pairs like O then I when two windows swap. The count lives on the server (`focusState` in `internal/server/focus.go`), under its own lock so two windows changing at once can't both miss or both send.
- The window losing focus to another app on A's desktop is not reported. Neither is the keys moving to a plugin's docked panel: the terminal is still shown. Either could be added later from the window's side.
- Nothing is sent when a program first turns on 1004: it gets its first report at the next change. xterm does the same.

### Contract

What a program in an InOut tab, float, popover or harness gets:

| Bytes | When |
| --- | --- |
| `ESC [ I` (`\x1b[I`) | No window had it focused, and now one does: a window went to its tab, showed its float or popover over that tab, opened it as the harness drop-down, or took a page (home, settings) off it. |
| `ESC [ O` (`\x1b[O`) | It was focused in at least one window, and now it is focused in none: the last such window went to another tab, hid the float or popover, put a float, popover or drop-down over it, opened a page over it, or closed. |

Conditions:

- Only while the program has DECSET 1004 on. Before `ESC [ ? 1004 h` and after `ESC [ ? 1004 l` it gets neither.
- Reports alternate: never two `ESC [ I` in a row from one change of focus. Do not rely on getting an `ESC [ O` before the server restarts or the program's tab is moved to a new build: after either, the next show can send `ESC [ I` again.
- A popover hidden and shown again over the same tab gets `ESC [ O` then `ESC [ I`. That's the shown-again signal.
- 1004 isn't kept in the tab's saved modes. After the server restarts, a program whose output has since gone past the holder's replay buffer has to turn it on again to keep getting reports. (The alternate screen, mouse and bracketed paste are kept; focus events could be added the same way if a program needs it.)

## Mouse below a short popover

A popover's box is only as tall as its program has drawn, but its terminal is as tall as the popover asks for. Clicks and the wheel worked out the row from the terminal's full height, so a click just below the box started a selection in the popover, and the wheel there sent a mouse report for a row A couldn't see.

Both now stop at the box's last drawn row (`termShownRows()` in `float.go`). Below the box is treated as beside any float: a click does nothing, and so does the wheel. Sending them to the tab underneath was the other option, but keys go to the popover while it shows, so a wheel that scrolled the tab under it would be the only thing that did. While A selects text the box takes all its rows, as it did already, so a drag can still reach them.

## Close question

Prefix close tab on a showing popover asks "Close <title>? Its program stops." The title is now the popover's `title` from the plugin's manifest, looked up by the space id, and the tab's name only if the plugin has gone. The tab's name starts as that title, but it doesn't follow the manifest if the plugin is updated and its title changes.
