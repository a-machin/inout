# Contributing to InOut

This document gets you from a fresh clone to a change you can see running, and says what a pull request needs. If a coding agent is doing the work, it reads [CLAUDE.md](CLAUDE.md), which has the rules that are easy to miss. They apply to people too.

## From a clone to a change you can see

You need `git`, Go (the version in [go.mod](go.mod), or newer) and a Mac or Linux. You don't need Claude Code, or any other agent.

```
git clone https://github.com/a-machin/inout
cd inout
make build
```

That builds `bin/inout`. Don't run it on its own if you already use InOut, as it would open the InOut you have. Try it in a throwaway one, with its own home, settings and tabs:

```
dir=$(scripts/throwaway new)
scripts/throwaway run "$dir" inout
```

Now change something. A good first one: in `internal/app/help.go`, find `then the guide` and make it `then the docs`. Help shows that line under its list of keys. Close the window with `ctrl+b` then `d`, remove the old throwaway and start one with your change in it:

```
scripts/throwaway remove "$dir"
dir=$(scripts/throwaway new)
scripts/throwaway run "$dir" inout
```

Press `ctrl+b` then `?` for help, and search it with `/`, `then the`, enter. There's your change. Put the line back when you've seen it, as a test looks for those words.

`scripts/throwaway new` builds your checkout each time. A throwaway starts with desktop notifications, session summaries, weekly suggestions and updates off, so to try one of those turn it on in its Settings. A Claude started in a throwaway isn't signed in, as its home is empty. `scripts/throwaway run --real-home "$dir" inout` gives it yours. `list` shows what runs from a throwaway, `stop` stops that and nothing else, and `remove` stops it and deletes the folder. Never use `pkill` or `killall` for this: what they match can be your own sessions.

To try what InOut does with a Claude session without starting one, give the throwaway the repo's stand-in for `claude`:

```
scripts/throwaway stand-in "$dir"
scripts/throwaway run "$dir" inout
```

A new Claude session there is now the stand-in, which costs nothing. It answers what you type with `Done.` and runs the hooks a real turn has. From another terminal, tell it what to do by the id of its tab, which is the name of its folder in `$dir/claude`:

```
scripts/throwaway tell "$dir" <tab id> reply "All four tests pass."
scripts/throwaway tell "$dir" <tab id> hook PreToolUse '{"tool_name": "Bash"}'
scripts/throwaway tell "$dir" <tab id> tool whoami
```

The start of `scripts/throwaway` lists the rest. By itself the stand-in reads and writes only in the throwaway's folder (a tool you have it call, such as `send_to_tab`, does what that tool does). It stops when that has gone or after an hour (`--for 3h` gives it longer, up to four hours). Don't write a stand-in of your own: if this one lacks something, add it in `scripts/throwaways/standin.go`.

## Tests

Tests run through `scripts/test`, not `go test`. It runs them at low priority and in turn with other runs on the same machine.

```
scripts/test ./internal/settings
scripts/test ./internal/server -run '(?i)(spend|token)'
make test
```

The first runs one package. The second runs the tests with either word in their name: keep the brackets round the whole pattern, and check that the count it ends with isn't 0. The third runs everything, which takes a long time, as `internal/server` alone can take 25 minutes on a busy machine.

- On Linux the tests need a C compiler such as gcc, for Go's race detector.
- `scripts/test -base ./internal/app -run '^TestName$'` runs one test without your change, to see whether it failed before it.
- Twice a day, when nothing is building, it deletes what Go's build cache on your computer hasn't used for 12 hours, other projects' files too. `INOUT_TEST_TRIM=off` stops that.
- `make lint` runs `go vet`.
- `make test-linux` runs the tests in a Linux container, and needs Docker.
- Many tests in `internal/app` compare a whole screen with a file in `testdata`. When you change how something looks, read the difference first, then write the file again with `scripts/test ./internal/app -run '^TestName$' -update`.

## Running your own build every day

`make install` builds your checkout, copies it to `~/.local/bin/inout` and swaps the running server for it. Your tabs carry on. A build from your own checkout never looks for releases, and `inout update` asks before it puts one in its place. [Installing and updating](docs/install.md) has what moves to the new build by itself and what waits. The first time, run `scripts/setup` instead, which does the same and then runs `inout setup`: that connects Claude Code and checks your `PATH`.

## Releases

A maintainer makes one with `scripts/release`, which runs the tests, builds InOut for the four kinds of computer, tags `main` and puts the files on GitHub. `scripts/release --dry-run` builds the files in `bin/release` and uploads nothing. Each release needs its notes first, in `docs/release-notes-<tag>.md`, as InOut shows them when it asks about the release.

## Where things are

| Folder | What's in it |
| --- | --- |
| `cmd/inout` | The program |
| `internal/server` | The part that keeps running when the window is closed: tabs, projects, sessions |
| `internal/app` | The window |
| `internal/holder` | The small process that keeps one tab's program running |
| `internal/cli` | The `inout` commands, and `inout setup` |
| `internal/mcp` | The tools InOut gives an agent |
| `internal/keys`, `internal/settings` | Every key, and every setting |
| `internal/spend` | What InOut may use of your Claude plan |
| `internal/builtin` | The plugins InOut comes with |
| `plugins/tally` | An example plugin. [plugins.md](docs/plugins.md) says how to write one |
| `docs` | The pages people read. In-app help shows most of them |

In code comments, A is the person using InOut.

## What a change needs

- **A test** that fails without it.
- **Its docs.** Tests check that every key, setting and command in the docs is a real one, and that every key and setting is there. A setting's row is in [settings.md](docs/settings.md) and a key's in [keys.md](docs/keys.md).
- **The [design guidelines](docs/design-guidelines.md)**, when it shows on screen. There's a list to go through at the end.
- **New README pictures**, when it changes what they show. `scripts/gifs` records them all again from a real InOut in a throwaway, and `OUT=<folder> scripts/gifs <name>` records one somewhere else to look at first. Commit one only when it's right, as every version stays in the repo's history.
- **A check on what it spends.** Anything that calls a model, starts a turn in a session or adds text to one goes through `internal/spend`, so that turning `tokenUse` down stops it, or makes it shorter or wait.
- **Nothing slow in the window.** `internal/app` reads no files while it draws or takes a key.
- **The website still being true**, when it changes something the site shows. Its windows are recordings of a real InOut with a made-up project: `scripts/site-screens` makes them again, and a test in `internal/theme` keeps its themes the same as InOut's. It's the `site` folder, and opening `site/index.html` in a browser is all it takes to try it. GitHub serves it from the `gh-pages` branch, which holds that folder and nothing else. A maintainer updates it with `new=$(git commit-tree main:site -m 'The website') && git push -f origin "${new}:refs/heads/gh-pages"`, which makes that branch one commit of what's in `main`.
- **Made-up names only** in code, tests, pictures and commits. This repo is public.
- **Plain words**, in UK English, on screen and in the docs.

## Proposing something

For a small fix, fork the repo and open a pull request. For a new feature, or anything that changes how InOut behaves, open an issue first and say what you want to do and what happens today, with an example. That way you don't build something that doesn't fit.

A pull request says what was wrong or missing, what changes for somebody using InOut, and what you ran to check it.

## Reporting a problem

Open an issue with the bug form. It asks for `inout version`, your system and your terminal. `inout perf` helps when something is slow. Take out anything private before you paste it.

If it's a security problem, don't put the details in an issue: see [SECURITY.md](SECURITY.md).
