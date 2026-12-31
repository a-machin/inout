# Starting InOut: the tab on screen first, and a loading screen

The user: "If startup load time takes time to get non-laggy, a loading screen is fine for boot." With 100 tabs after a reboot, the first key took up to 143 seconds to show, because Claude tabs come back 1.5 seconds apart and the one on screen waited its turn. After an install, nothing is drawn until the old server has gone and the new one answers.

## What changes

**1. The order tabs come back in** (internal/server/comeback.go, restore.go)

- What a window shows comes back first, and the tab with the keys before the rest. Going to a tab that isn't back moves it to the front.
- Then panels and plugins' own tabs, the main harness, and the rest by when the user was last in them (the window's app.json has that), then by their place in the list.
- The first tab on screen doesn't wait for a turn. Others that are put on screen start at least half a gap apart, so holding down "next" can't start ten Claudes at once.
- While a Claude waits for its turn, tabs that need none (shells, sleeping sessions, and programs still running) come back. Another agent that carries on its conversation, such as Codex, takes a turn as a Claude does.
- A reload's Claudes take their turns from the same clock, and wait without holding up the hooks of those already running.
- Tabs that aren't started again still go in the tab history in the order of the list.
- The gap stays at 1.5 seconds, or half that once the Claude before has said its session started. On a busy Mac that takes longer than the gap, so nothing changes there. A reload keeps the full gap.
- The toast "Reopening 34 Claude tabs, one every 1.5 s" goes: the count below says it, and the gap is no longer fixed.

**2. A loading screen** (internal/app/opening.go)

- The program starts drawing before it connects. For the first 0.3 seconds the screen is empty, so a quick start never flashes anything. After that it says what InOut is waiting for, with the seconds:

```
                 ⇄  InOut

       Waiting for the old InOut to stop · 6 s
             Your sessions keep running

      12 characters kept for the tab that opens
                  ctrl+c leaves
```

- It goes when the first list of tabs comes. The window then shows, and a tab that isn't back says "Bringing this tab back…" in its place. Everything else in the window works meanwhile.
- The bottom bar says "34 of 90 tabs back" while the rest come back, if that takes over a second.

- On a computer set to light, the loading screen is still in the dark side of a light and dark theme: the server says which side it is, and hasn't answered yet. The window has the right one from the start.

**3. What's typed before the tab shows.** The user can't see yet which tab they'll land on, so text is kept (up to 4 KB) and put in that tab in one go, and enter isn't passed on: "yes" and enter mustn't answer a question they haven't seen, or run something in a shell. The window says so. If the tab is asking them something, or no tab is open, what they typed is dropped, and the window says that. ctrl+c leaves.

Once the tab shows, typing works as before: kept, enter included, until its program is back.

**4. Work nobody waits for** (improve.go): looking for hand edits to the instruction files, and the weekly improvements, start a minute after the server does.

## Ways considered

- **The loading screen stays until the tab on screen takes keys.** That hides the columns and every other tab for longer. With the tab on screen first it would only be a second or so more, and the window can say the same in the tab's place.
- **The window's own "Reconnecting…" state from the start, with no server yet.** Much of the window takes its first list as news of what to open on, so a screen in front of it is a smaller change.
- **Start Claudes only when the user looks at them.** It would save the most, but sessions work in the background and take posts, so a tab that isn't running misses them. Sleeping sessions already cover the idle ones.
- **Choose the gap from the load average.** It's a minute's average, so most of the Claudes would have started before it rose.

These are 1G1's calls, as the user has asked for things to be built first and changed after.

## Tests

- The tab on screen is first; the main harness next; then by last visit. Going to a tab moves it up. Two put on screen together aren't started together.
- A shell doesn't wait behind a Claude. The gap halves when the last Claude is up, and doesn't when it isn't.
- The loading screen shows on a slow start and not on a quick one, and says each step.
- Text typed during it reaches the tab without enter; it's dropped, and that's said, when the tab is asking something, there's none, or it's too much.
- The bottom bar's count shows only when it takes over a second.
