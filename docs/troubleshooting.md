# When it's slow

What to look at when InOut is slow, or a command starts programs without end.

## When it's slow

`inout perf` says when InOut was slow in the last hour and what it's put down to. For a time, give one: `inout perf 15:00` looks at a quarter of an hour on each side of it, `--for 2h` at more, and `--days 3` at the last three days.

```
15:02 to 15:05: Keys took up to 180 ms. InOut was kept waiting while the computer was swapping, 41 MB a second in and 12 out.
```

It tells apart InOut's window, InOut's server, a computer with too much to do, one short of memory, a slow program in the tab and a terminal that is slow or has stopped reading, as one can while the screen is off. The program in the tab is only blamed when nothing in InOut's window or server was slow, and it can also be the program that holds the tab, which the log knows nothing of, or a server that was stopped for a second or two, which the log can miss. A click or a scroll with nothing new from the program for a second or more is counted apart, as programs ignore many of them. After the words come the figures, with keys while the computer was swapping kept apart from the rest. It can't see a key before it reaches InOut, or what the terminal does with a drawing once it has it.

A Claude told that InOut is slow, or was at some time, should run `inout perf <time> --json`. Each slow moment in it has a `cause` (`inout`, `server`, `memory`, `busy`, `program`, `terminal`, `starting` when the computer, or the shell that became InOut, was slow to start it, or `not known`), a `why`, what InOut used of the processor, `tab`, the sort of tab it went to (`claude`, `codex`, `shell` or `other`), and `mac`, with how much was going in and out of swap at the time. `cutShort` says the next key or click came before that one was on screen. The clicks and scrolls counted apart are under `nothing`.

The log is always kept, in `perf/` in the state folder, for 7 days or 8 MB. It has kinds, counts, sizes and times, the sort of tab a slow key went to among them, and nothing you typed, saw or named. `INOUT_PERF_LOG=off` in the environment InOut starts in turns it off.

When memory has been very short for a while, a toast says so and what would free the most: the sessions idle for two hours or more, or the biggest other program. For sessions it points to `x` in the [Overview](window.md#overview), which lists those ready to close. It comes at most every four hours while InOut's server runs, and `memoryNotice` turns it off.

### A command that starts programs without end

A script that calls itself by mistake can start thousands of programs in a few minutes. Then the computer refuses to start any more, in any tab, and the session can't be reached as it's still inside that command. So InOut warns you well before:

- **The red line:** the bottom bar says which session it is and how many programs it has, such as "✗ 612 programs running in till", over a float and with focus mode on too. It stays until they've gone.
- **`ctrl+shift+g`** (or the prefix then `g`) goes to that session, before anything else that needs you.
- **The prefix then `k`** asks whether to stop the command, by its name, and a yes ends that one and everything it started. If it isn't running any more by then, nothing is stopped. The session's Claude or shell carries on, and so does whatever else it started. InOut never stops anything by itself. A Claude whose command you stop is told so with that command's result, in about 40 tokens and with `tokenUse` on `low` too, as otherwise it only sees that the command failed and may run it again.
- **A desktop notification** comes once, if you have those on, and not again for that session within ten minutes. When there may be no room left for the program that shows it, InOut asks the terminal to show it instead, which iTerm2, Ghostty and Warp can do.
- **The project's main agent** is told once, in the forum, unless `tokenUse` is `low`.

500 programs in one session is too many, seen on two looks two seconds apart, or 1,000 on one. The most a real one came to when it was measured was 177, with `make -j64`. A computer that allows fewer than 2,000 warns at a quarter of what it allows, and never at fewer than 200. The looks cost next to nothing: every two seconds InOut asks only how many programs there are, and which they are when that has gone up by a hundred.

Sometimes InOut can't tell what to stop, and then it warns without the key to:

- **A command that starts others and ends at once** leaves nothing to say which session it came from. All there is to go by is the folder they run in, so the line names that and each session with an agent there: "✗ 612 programs running in till, maybe from 1B1 or 1B2". They could also be from another app. When no session's agent works in that folder it gives the folder and the program's name alone: "✗ 612 programs running in till: sh loop.sh". An app's own programs aren't counted for that, as a browser can have hundreds.
- **Many small commands** rather than one big one, such as a loop typed straight into a shell. Go there and press `ctrl+c`.
