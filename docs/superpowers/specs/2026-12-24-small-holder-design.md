# A small program holds each tab

Every tab has a holder: a process that keeps the tab's program and its last 8 MB of output while the server is away. It was the whole of `inout`, so each took 12 MB to do a job that needs under 5.

## What happens now

- **`scripts/build` builds `cmd/inout-hold` first and puts it inside `inout`** (go build's `-overlay`, so nothing is written among the source). There's still one file to install. A plain `go build` has none inside, and works as before.
- **The server writes it to `bin/` in the state folder,** away from its own start. It goes under another name first and is run once. Only if it says this build's version does it get its real name, `inout-hold-<sum of its contents>`. Other builds' files are deleted. A holder that's running keeps its file until it ends. A reload never looks for another build's file, and an older build writes its own again when its server starts. A file that's there already is checked before any tab is brought back, as a power cut can leave one damaged.
- **New tabs start it directly.** If it can't be started, or stops before it has a socket and then doesn't run when tried again, `inout` holds the tab itself and the file is deleted, so no other tab meets it. One that left word of how its program ended isn't replaced, as the program would run twice. One that is stuck or slow isn't replaced, as the tab's program may be running.
- **`inout hold` becomes it** (exec: same process, same arguments), which is how a reload moves a tab to it. It checks the file's contents first, as past the exec there's no way back. It doesn't run it first: the file only got its name by running, and a server waits 5 s at most for a reloaded tab, which a first run on a busy Mac could use up.
- **A holder always swaps itself for the installed `inout`,** never for its own file. So going back to an older build works as it did.
- **Memory is given back** once a copy of a long history has been sent to a server. Go kept it: a busy tab's holder went from 29 to 45 MB at a restart.

## Measured

A throwaway InOut, load 17 to 22, footprint in MB:

| | Quiet | Full history |
|---|---|---|
| Build 4284302d | 12 | 29, then 45 after a restart |
| Small holder | 4.5 to 5.1 | 25 |

## What stays

One holder for each tab, so a crash of one ends one tab. The server doesn't swap old holders by itself after an install: a swap that went wrong would cost a tab its program, and Reload all tabs does it when the user chooses.
