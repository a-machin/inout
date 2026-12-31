# Working on InOut

Rules for any agent changing this repo, each here because finding it out later costs a redo.

- **Token use.** People turn off what InOut spends of their plan with one setting, `tokenUse`. So anything new that calls a model, starts a turn in a session or adds text to one asks `internal/spend` first, and goes on the list in `internal/spend/list.go` with what it does on `low`. `howTo` in `internal/spend/source_test.go` shows how. Decide that before you design it: where it's missing on `low`, the screen says `spend.Off`. A guard never gets weaker on `low`, it waits for the user instead.
- **Tests** run through `scripts/test`, never `go test`: it takes turns with other sessions on the machine. Narrow it in the big packages, with brackets round the whole pattern: `scripts/test ./internal/server -run '(?i)(spend|token)'`. It ends by saying how many tests it picked, so check that isn't 0.
- **A new setting** goes in the list in `internal/settings/list.go`, and an agent's change to it asks the user first unless it's in `atOnce` (`internal/settings/parse.go`). It asks when it starts a program, lets an agent do more, sends more to a model or could lock the user out of their keys. It also needs its row in `docs/settings.md` and `docs/settings.schema.json`. Its name and values follow "Names and values" in `docs/design-guidelines.md`.
- **A new action** needs its line in `actionWords` (`internal/keys/rows.go`): what it does in a sentence, and other words people would search for. Its name follows "Names and values" in `docs/design-guidelines.md`.
- **A test keeps out of the real InOut's folders.** Asking `internal/paths` for the state or config folder panics in a test that would get the real one. Set `INOUT_STATE_DIR` or `INOUT_CONFIG_DIR` to one of its own first (`t.TempDir()`). `XDG_STATE_HOME` changes nothing. A copy of `inout` that a test builds and runs isn't checked, so give it both, or a `HOME` of its own.
- **Made-up names only** in code, tests, samples, pictures and commits. This repo is public, so no real person, company, host, project or path.
- **Never `pkill` or `killall`.** What they match can be the user's own sessions. List what you started, check it runs from your own folder, and stop it by process id.
- **To try something by hand,** use `scripts/throwaway`, which starts an InOut of its own and stops only that one. Scripts that did it themselves have opened a tab in the user's InOut and stopped every program they had running.
- **Nothing slow in the window.** `internal/app` reads no files while drawing or taking a key: do it in the background (`fileWork`), and add no timers.
- **Docs are for people who've never seen this repo.** `README.md` is the front page and stays short. The reference is in `docs/`, and in-app help shows those pages (`guide.go`), so a new page on using InOut goes in the list there. Plans, specs and working notes stay out of the repo, even when a skill says to save them under `docs/`. In an InOut project they go in the project's folder (`project_path` gives it).

`CONTRIBUTING.md` has how to build, try and test a change.
