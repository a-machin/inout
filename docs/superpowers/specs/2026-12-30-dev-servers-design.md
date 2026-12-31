# One place for dev servers

Each project has a list of the programs it needs running, such as its site. InOut starts each one once. A session that needs one asks for it and gets the one that's there, with its address and which folder and commit it runs from. The user sees them in the sessions list, under SERVERS.

The moment it's for: three sessions have each started their own copy of the site on three ports, the Mac is crawling, and nobody knows which one has the fix in it.

Token use: one line as a session starts (and again after it's cleared, compacted or resumed), only in a project with a server the user has agreed to, at most 60 tokens on high and none on low, where SERVERS says it's off. Nothing is typed into a session, no model is called and no turn is started. It's on the token-use list as "stops": a session on low can still run `inout dev`.

## The limits, set before building

| What | Limit | How it's measured |
|---|---|---|
| InOut's own processor use with 3 servers up and nothing changing | no more than 0.1% of one processor over the same InOut with none | the server's processor time over 5 minutes each way, in a throwaway InOut |
| `inout dev start web` when web is up, the whole command | half of them under 150 ms, none over 500 ms | 50 runs in the same throwaway InOut |
| Text added to a session | 60 tokens on high, 0 on low or with no list | characters divided by 4, for a list of three |

**Measured** on 30 December in a throwaway InOut with 30 or so stand-in sessions, on a Mac busy with other work: 0.06% more of a processor with 3 up (0.71% and 0.78%, against 0.69% and 0.68% with none, 270 seconds each, turn about). `inout dev start` with it up: half under 45 ms, the slowest 92 ms, of 50. The line is 33 tokens for one server and 60 at most, by characters divided by 4.

**Tried** there with two stand-in sessions in two worktrees of a made-up recipe site:

| What was done | What happened |
|---|---|
| Both asked for the site at once | One started. Both had its address, folder and commit, and the one in the other worktree was told its code isn't in it |
| The other session restarted it from its own worktree | The user's question named who was using it. A no left it running, a yes moved it |
| InOut restarted | The same process carried on, and the next ask got it |
| The site was ended from outside | It says the status it ended with and the last it wrote |
| Something else had the port | Nothing was started, and it said which program, process and folder |
| The command was changed in the file | The next start showed the new command, and a no ran nothing |
| It was taken off the list while running | It still shows, and says it's off the list |

## The commands

| Command | What it does |
|---|---|
| `inout dev` | Lists the project's servers: whether each is up, where, from which folder and commit, and who started it |
| `inout dev start web` | Gives the one that's running. If none is, starts it from the checkout the caller is in and waits until it answers, up to a minute |
| `inout dev restart web` | Stops it and starts it from the checkout the caller is in |
| `inout dev stop web` | Stops it |
| `inout dev add web --port 5173 [--folder site] [--url http://...] -- npm run dev` | Puts it on the list, once the user has said yes |
| `inout dev remove web` | Takes it off the list, when it isn't running |

`inout server` was taken: it runs InOut's own server.

What `start` says when it's there already:

```
web is up at http://localhost:5173. It was running already, so nothing was started.
It runs from ~/recipe-tags (branch tag-filter), started at commit 1a2b3c4 by 1B1 Tag filter.
That isn't your checkout, which is ~/recipe (main), so your changes aren't in it.
"inout dev restart web" would run it from yours. 1B1 Tag filter is using it, so the user would be asked first.
```

## How it works

**The list** is `servers.json` in the project's folder, which InOut writes and anyone can read:

```json
{"servers": [{"name": "web", "command": ["npm", "run", "dev"], "folder": "site", "port": 5173}]}
```

`folder` is inside the checkout, unless it's a full path. `url` is for a site that isn't at `http://localhost:<port>`.

**What the user agreed to** is kept apart, in `dev-servers.json` in the state folder: each entry exactly as it was when they said yes. InOut starts an entry only when it's the same now. One that was changed in the file is put to them, with the command and folder, at the next start. That's a guard against a mistake, as InOut's other questions are, and not a wall: an agent with a shell runs as the user.

**The program** runs in an ordinary command tab at the end of the project, in a group called Servers, started by the user's shell so it finds what a shell of theirs would. The tab is how they read its output and close it. Its record says which server it is, so no session's own call counts as the user's from there. It carries on while InOut restarts, as any tab does. If its program has gone when InOut comes back, it stays stopped rather than coming back as a shell.

**One at a time.** Looking for a running one and starting one are done under one lock for each server, so two sessions asking at once get the same one. While InOut is still bringing tabs back after a restart, a server's tab counts as there.

**One that's off the list but running** still shows, and can be stopped. A server's tab InOut has nothing noted about, as it restarted just as one was started, is noted again from the tab.

**A port that's taken.** If something else answers on the port, nothing is started. The answer says which of InOut's servers has it, or which program, its process id and its folder, where that can be told. Without this, many dev servers quietly take the next port, which is how the three copies come about.

**Whether it's up.** With a port, it's up when something accepts a connection there. InOut looks once a second while it starts, for two minutes at most, and then only when someone asks. With no port, it's up while its program runs. When the program ends, InOut hears it from the tab and keeps the exit status and the last lines it wrote.

**Who is using it** is every session that has asked for it since it started and is still open.

**Who may stop or restart it**: any session in the project when no other is using it, and the user always. Otherwise the user is asked, and told who is using it.

## What the user sees

In the sessions list, over SESSIONS, only for a project with a list:

```
SERVERS 2
✓ web :5173              tag-filter
  1a2b3c4, by 1B1 Tag filter
✗ api                       stopped
  exited with status 1
```

`✓` up, `◌` starting, `✗` stopped by itself or not answering, `○` not running. Each has two rows whatever it's doing, so the sessions under them don't move. Enter or a click goes to its tab, which is under SESSIONS in the group Servers. `x` and `r` stop and restart it, as do `×` and `↻` at the end of its second row.

## Approaches

1. **Each server in a command tab, with a list of its own** (this one). Starting, holding, output, closing and lasting through a restart are all there already.
2. **A program held without a tab.** Nothing extra in the sessions list, but it needs its own way to save, find again, show and close it. More code for the same result.
3. **A hook that refuses a session's own `npm run dev`.** The strongest at stopping duplicates, and a wrong match blocks real work. It needs 1 first, so it's stage 3.

## Not in stage 1

- **Stage 2:** one server for each worktree: `2026-12-31-dev-servers-per-worktree-design.md`.
- **Not planned yet:** `inout wait server web`.
- **Stage 3:** a session about to run a listed command itself is told of the one that's there.

## Our calls

They're in the plan, `C09-plan.md` in the project's folder, for the user to change.

## What a yes covers (added after the merge reader's findings)

- **Command and real folder together.** Links are followed first, so the question shows where it really runs. Each worktree is asked about once: it holds different code, and being asked once for each is cheap next to running code nobody agreed to. The other way, one yes for all of a repo's worktrees, was set aside because a project with no repo has no way to tell a worktree from a folder a session made.
- **The yes carries what was shown.** The server keeps the entry, the folder, the tab that closes and who uses it with the answer, compares them as it acts, and drops them after. Nothing the caller sends picks between them.
- **Words go to the shell as arguments** (`exec "$@"`, or `$argv` in fish), never as text it reads.
- **A tab says itself which server it runs.** Stop and restart close only a tab with that mark, whatever `dev-servers.json` says.
- **A folder that has gone, or has become a link, starts nothing**, also when the tab is reloaded.
- **Kept with a taken port.** The yes is kept once given, whether or not the server then starts.

Left as it is: `dev-servers.json` isn't protected. A program that runs as the user can edit it, and InOut believes it when it next restarts. A key to sign it with would be readable by the same programs, so the README says this instead. The files in an agreed folder can change too.

A second reader, asked only what could run or close without a yes, led to these:

- **Adding one always asks**, in the user's own shell too, as a Makefile or a git hook could be what runs `inout dev add`.
- **Who uses it** is every session that asked for it with `start` or `restart`, and the user if they did. They stay noted through a crash, a restart that fails and a session being reopened. When InOut lost track, it asks. Listing servers isn't using one.
- **Its tab** is asked about before any agent closes it while others use it, and stays in its project, as archiving another project would close it.
- **The folder is looked at once more by the program that holds the tab**, which goes into it and asks the kernel where it is. Swapping the path as it starts gets nothing in.

"Is it up" was measured again after these: half under 65 to 77 ms, and none of 150 over 422 ms, on a busy Mac. One of an earlier 100 took 542 ms while the tests ran. Processor use wasn't measured again: nothing was added that runs by itself.

## Stop and restart from the row (added 31 December)

- **The window asks InOut's server, which asks back in that window only.** What the question says, and when there is one, is decided in one place for the row and for `inout dev`. Stopping from the row always asks, as one key does it.
- **It's about the checkout the server ran from**, not the session that's open.
- **A server whose tab can't be reached** is ended by process id. InOut notes the program's process id and start time as it starts one. Before each signal it checks both, that the program leads its own group, that its parent is the holder of that very tab, and that it's in the folder it was started in. `dev-servers.json` alone is never enough, as the parent and the folder come from the system. It's sent a hang-up, and killed after three seconds. A holder that's stuck is ended after it, as it holds nothing then.
- **Not covered:** a server started by an older InOut, as nothing was noted of it, and one whose program has moved to another folder.

Token use: none.
