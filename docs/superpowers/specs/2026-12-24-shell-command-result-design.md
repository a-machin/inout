# How a shell's command ended

A shell's row in column 2 only says `zsh`. Start the tests in one, go and talk to a main agent, and ten minutes later there are three rows called zsh and nothing to say which one failed. The row now says what ran, whether it worked and how long it took.

## What the user sees

```
│  2 npm test                    ✗ exit 1 3m │
│  3 npm run dev                         ◌2h │
│  4 git pull                           ✓ 4s │
│  5 zsh                                     │
```

- **Running:** the command and `◌` with how long, as a working session has.
- **Ended:** green `✓` when its exit code was 0, else red `✗ exit 1` with the code, then how long it took. Under a second has no time.
- **The Session block** has the same in a line: `✓ git pull · took 4s`, `✗ npm test · exit 1 after 3m`, or `◌ running 3m` under the command itself, which was there already.
- A shell that has run nothing says `zsh`, as before. One that InOut brought back says `zsh · ran npm run dev` until something runs in it, as before.

It isn't purple, and nothing is notified, counted or listed under Needs you: a shell doesn't wait on anyone.

## How InOut knows

zsh can run a function before and after each command. InOut starts its shells with a few lines that use it to print a mark: OSC 133, which iTerm2, kitty and others use for the same thing. `C` is a command starting and `D` one ending, with its exit code.

```
OSC 133 ; C ; inout=<start, unix ms> ; <up to 4 words of the command>
OSC 133 ; D ; <exit code> ; inout=<start, unix ms> ; <took, ms>
OSC 133 ; D ; ; inout=0                  another program took the shell's place (exec)
```

- **Only marks with `inout=` count.** A shell over SSH may print its own, and so may iTerm2's or a prompt's own lines. Those are about something else, so they're ignored here.
- **The times come from the shell**, not from when InOut read the mark. A server that restarts reads the tab's saved output again, and would otherwise think everything had just happened.
- **Nothing shows on screen.** The terminal takes the marks out, so they aren't in what `read_tab` gives, and never reach Warp: InOut draws its own window and passes no output through.
- Before this InOut read only OSC 133 `A` (a new prompt), to know that an agent in a shell has gone. That's unchanged.

### Getting the lines into zsh

InOut sets `ZDOTDIR`, the folder zsh reads its files from, to `zsh/` in its state folder. That has one file, `.zshenv`, which puts `ZDOTDIR` back to what it was and reads the user's own `.zshenv`. zsh then reads the rest of their files from where it always does. None of them are changed, and a zsh started inside the shell gets nothing extra.

The functions are added at the first prompt, after the user's own files, and kept beside any hooks they have.

Tried in a real zsh 5.9, with a made-up home folder: no `ZDOTDIR`, one that was set already, one set by `.zshenv`, a `.zshrc` that clears the hooks, own hooks with `ksharrays`, and `nounset`, `noclobber`, `noglob` and `errreturn` together.

### What is kept of a command

A command can hold a password. The mark has up to four words, and InOut cuts those as it already does for "what last ran" (`ranCommand`): the program and at most two plain words, up to the first that's anything else. `mysql -u root -phunter2` is `mysql …`. That cut-down form is what's saved, as before, now with the time and exit code.

- `VAR=value` in front is skipped, so `TOKEN=abc npm test` is `npm test`.
- A `cd` that something follows is skipped: `cd app && make` is `make`.
- `echo`, `print` and `printf` keep no words after them, wherever they come (`time echo …`). What follows is often a secret on its way into a pipe.
- A name zsh doesn't know isn't given at all, as it may be a password typed at the wrong moment. The row says `zsh ✗ exit 127`.

### A command whose end isn't marked

`exec zsh` puts another zsh in the shell's place, and that one has none of InOut's lines. The hook sees an `exec` it's given, by an alias too, and clears the row. One inside a function (`omz reload`) it can't see, and hooks can be cleared by reading `.zshrc` again. So InOut also looks at whether zsh is back at its prompt while a command is said to be running. zsh says so itself: it turns bracketed paste on at the prompt and off while anything runs, `read` and `x=$(make)` included. Two such looks in a row and the row goes back to `zsh`. That's a few seconds, or up to about 20 in a tab that has printed nothing for a while. A zsh with bracketed paste turned off in its own files doesn't get this.

## Our picks

- **The result stays until the next command starts.** It's what the user comes back for.
- **A failure is red**, as `✗` is on a Claude's row. There it's "stopped part way"; here `exit 1` beside it says which it is.
- **Ctrl+C is `✗ exit 130`** and ctrl+Z `✗ exit 146`: that's the code the shell gives, and the brief is to show it.
- **A tab the user named keeps its name**, with the result at the right. The Session block says the command.
- **No setting.** To go without it, one line at the end of `.zshrc`: `precmd_functions=(${precmd_functions:#_inout_ready})`.
- **The mark doesn't turn by itself** for a running shell. It turns while a session works, and `npm run dev` would keep it redrawing five times a second all day. Its time does go up by the once-a-second tick that working sessions use (see What it may cost).
- **A row shows what was typed**, so an alias shows as itself.
- **The project float's list of shells is as it was.** Those shells have the marks, so it could say more later.

## What it may cost

- **Processor:** at most 1% of one processor more in the window, with one shell running and nothing else going on, than with that command ended. That's 0.6 s in a minute. Measured as the window's processor time over 60 s of each, in a throwaway InOut. **Measured on 24 December: 0.24 s with one running, 0 with it ended, so 0.4%.** The server's was the same for both.
- **Starting a command:** nothing you'd notice. In zsh alone, a review found no measurable time for an ordinary command and about 55 ms for one a megabyte long.

## Does it spend tokens without being asked?

Token use: none, on low and high alike. It calls no model, types nothing into a session and adds nothing to a hook. What a session reads of a shell (`read_tab`, `list_tabs`) is no longer than it was.

## Not covered

- **bash and fish.** bash has no "before a command" hook: it takes a `DEBUG` trap and `PROMPT_COMMAND`, given with `--rcfile`, which a login shell ignores, so it would have to be started another way. fish has the events (`fish_preexec`, `fish_postexec`) and could be given them with `--init-command`, which is the easier of the two.
- `sh`, a shell over SSH, one whose own files clear zsh's hooks as it starts, and shells that were open before this: they stay exactly as they were.
- A shell after `exec zsh`, or after its hooks are cleared: it goes back to how shells were.
- A command can lose its `◌` while it still runs: `vared` and `select`, which wait with zsh's prompt settings on, and rarely a full-screen program while the Mac is so busy that InOut's looks at the tab go unanswered twice in a row. How it ended still shows.
- The time includes the user's own `precmd` function, which zsh runs before any hook.
- A `DEBUG` trap runs for InOut's lines too. `set -x` shows two or three of them for each command.
- Going between commands, running one again, and a notification when one ends.
- `npm test | tee log` has `tee`'s exit code, as the shell itself does.
- A shell where an agent other than Claude has run goes on showing how that ended, as it does now.

## Tests

In order, from the worktree, each once:

1. `scripts/build`
2. `scripts/test ./internal/app -run '^TestShellRowsLook$' -update`, then read `internal/app/testdata/col2-shells.golden`.
3. `scripts/test ./internal/shellmarks ./internal/term ./internal/store ./internal/protocol ./internal/paths`
4. `scripts/test ./internal/app -run '(ShellR|AShellsCommand|RunningShell|RestoredShell|HistorySaysWhatRan|LookColumn2|TestBlockLines|SessionBlockGoldens|StateLineOfAShell|ReadmeKeys)'`
5. `scripts/test ./internal/server -run '(RanCommand|RanInShell|ShellEnv|ShellFree|ShellSaysHow|DiedInAShell|UnmarkedEnd|RestoredShell|RestoredCommandTab|ShellsOwnStart|Reconnect)'`
6. By hand, in a throwaway InOut with its own home folder: a command that passes, one that fails, a password in the arguments, `exec zsh`, a plain `sh`, a long one stopped with ctrl+C, and the processor time above.
