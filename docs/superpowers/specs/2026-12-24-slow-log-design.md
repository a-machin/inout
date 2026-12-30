# A log of slow moments

When InOut was slow at 3pm, `inout perf 15:00` says what was slow and why: InOut, the computer being busy, or memory. It's always on.

## How it can tell

Each thing timed has a start and an end, and at both the process's own processor time is read. That difference is what tells the causes apart:

- **InOut was working it out:** most of the time was spent on the processor.
- **It was kept waiting:** the processor time is small. The computer was then swapping (4 MB a second or more went in or out of swap), or busy (load over twice its cores), or InOut waited for something: its server, a lock, a file, the terminal, or the program in the tab.

Every slow moment carries how much was going in and out of swap in the 2 seconds round it, not only how much swap is in use.

## What is timed

**The window.** A key, click, wheel notch or paste, from the window taking it to the terminal taking the drawing with its answer, in five parts: handling it, waiting for the answer, waiting to draw, drawing, writing. A switch is one that changed the open tab, and ends when the new tab's screen is drawn. Keys that come before the first of them has been answered are one wait, from the first (`several`), as the next rows answer that one. Also each update by message type, each drawing, how long the server's messages waited, and stretches where the window did one thing after another with no break, as a key pressed then waits.

**InOut opening.** From the computer making the window's process to the terminal taking the window, in steps, each with the processor time it used: the computer starting the program, the state folder, the settings, app.json and the themes, setting up the terminal, then what the loading screen says it's waiting for. Also how long nothing was on screen. It's slow from 1 second. One the user gave up on is written down as that.

**The server.** Requests by type, calls (hooks are one) by name, tab events, input to a tab from being queued to being written, a tab's screen from changing to being sent, each send with its size, commands it runs (the program's name only), and locks held.

**Both.** A timer due every 2 seconds, and how late it came: with nothing of InOut's in the way, that is the computer keeping a program waiting.

**The computer.** Load, memory, pressure and swap, by system call (`internal/machine`).

## The files

`perf/` in the state folder, a file an hour, a JSON object a line, and one a day for the hours' own lines. The window and the server both add to it. Nothing is written while something is being handled: a slow moment is kept and written within 2 seconds, by the timer.

- `slow`: one slow moment.
- `minute`: every figure for a minute that had one, or in which the computer was in real trouble.
- `hour`: all of the hour's figures added up, one line for the minutes with swapping and one for those without. A few days of these show whether keys are slower while the computer swaps.

Times are kept as counts in fixed ranges, so lines from different minutes can be added up. In a minute, the first 3 slow moments of each sort, by which part of them was slow, are written and then only one over twice the worst so far. Files go after 7 days, or sooner once they pass 8 MB together. The day's files of hour lines only go by age, so a bad evening leaves the days before it to compare with.

**Never in it:** typed text, screen text, prompts, commands, names or folders. A name that comes from outside (a message's type, a call) is only written if it's one InOut knows, and is otherwise `other`.

`INOUT_PERF_LOG=off` turns it off, to measure what it costs.

## Reading it

`inout perf [<time>] [--for <duration>] [--days <n>] [--json]`. Slow moments less than two minutes apart are told as one, in plain words, with figures after. A key that waited for its answer is put down to whatever the server or the window was slow at for at least half of the wait. If neither was, it's the program in the tab.

A program, a terminal, a command or a lock that kept InOut waiting is named as that, with the swapping said beside it, as this Mac swaps a little on most evenings. Only at 50 MB a second, or a load of 4 a core, does the computer get the blame for those.

## The notice

The server looks at memory every 10 seconds. After 30 seconds at `critical`, or a minute of heavy swapping, it shows a toast with what would free the most: the sessions idle for two hours or more together, or the biggest other program. At most one every four hours. `memoryNotice` turns it off.

## Approaches not taken

- **Every step logged, as the throwaway trace did.** It answers more, but writes thousands of lines a minute while sessions print.
- **Only a profile kept in memory, saved on request.** The user says it was slow afterwards, and a profile doesn't show waiting.
- **The server reading the computer for everyone.** A window whose server is stuck would then have no reading.

## What it can't see

- The time before the window takes a key, and after the terminal takes the drawing: a slow terminal is seen only when it's slow to take what's written.
- macOS squeezing memory without swapping. There's no count of it to read without cgo.
- Whether a program meant to stay quiet: one that ignores a key looks the same as one slow to answer it, once something else shows in its tab.
- A start held up before the process is made, or stopped before the log has begun. What the computer was doing before InOut's own code ran is only hinted at, by the processor time and what was read from the disk.
- What another program was doing. It says the computer was busy, not with what.
