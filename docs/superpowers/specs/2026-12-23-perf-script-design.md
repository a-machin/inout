# scripts/perf: is it faster?

`scripts/perf <inout binary>` times any build the same way, prints a table and saves it as JSON. `scripts/perf compare before.json after.json` puts two runs side by side.

- **What it runs.** A throwaway InOut for each number of tabs (10, 50, 100), with its own home, state, settings and socket in a folder under /tmp. The real window runs in a pseudo-terminal of 220x60, with a terminal emulator reading what it draws. Nothing in InOut is changed for it, so it works on any build.
- **What the tabs run.** `standin`, under the name claude: it prints numbered lines, shows what's typed, and runs `inout hook` as Claude Code does. It doesn't start `inout mcp` or `inout deliveries`, which cost memory for every real Claude, so the memory figures leave those out.
- **The tabs.** Ten at the top level, the rest in projects of ten. From the tenth on a third wait on the user, as on a long day.
- **What is timed.** From the bytes being written to the window's terminal to the end of the drawing that shows the result. Each is known by what's on screen: the letter, another tab's number, an earlier line, the row's background, the palette's own words.
- **Three states.** Quiet: nothing changes. Working: five tabs are working, so the spinner turns. Printing: those five print (the one on screen as a Claude writes, four at 200 lines a second) and each makes a tool call every two seconds.
- **Messages.** The window finds its server at a socket in its settings folder, so for this part it's given a relay's, which counts by type. It isn't in the way when anything is timed.
- **Not seen from outside.** How often the window works out a drawing. Only the drawings it sends are counted, and its processor use covers both.
- **Starts.** A window with the server running; the server restarted with the tabs running, as an install does; and, once for each size, after a reboot, when every program is gone and the saved tabs are opened again. Claudes come back 1.5 s apart, so that one takes minutes with 100 tabs.
- **Cleaning up.** `testprocs.Guard`, as the tests use: a second process stops everything started from the folder once the script ends, even by SIGKILL. The script says at the end what is left, which should be nothing.
- **Memory.** Each process's footprint as macOS counts it: its own, with compressed and swapped pages.
