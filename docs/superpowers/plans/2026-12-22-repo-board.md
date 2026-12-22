# Plan: the board is the repo's

Spec: `docs/superpowers/specs/2026-12-22-repo-board-design.md`. Test first in each step, one commit each.

1. `internal/board`: `Card.Was`, `MoveTo`, `Lane`, `Lanes`, `LastChange`. Tests: next id, notes and author kept, `was`, nothing lost when either file can't be written or read, two boards moved between both ways at once.
2. `internal/server/repoboard.go`: `boards.json`, the repo's projects for a board, lane order, archived counts, target of an op, the three new ops, `project` and `repo` on the old ones, sending to the lane's own main agent.
3. `internal/server/boardtab.go`: one tab per repo that moves to where it's opened, extras closed on opening and after restore.
4. `internal/mcp`: the new arguments, and the instructions' line on ids.
5. `internal/boardview`: lanes, headings, folding, picker, done limit, archived, search, mouse, hints. Existing tests stay as they are for a single project, apart from the fake server's signatures. Goldens at 160 and 80 columns, and an empty lane.
6. README, whole-diff review by a fresh subagent, a run in an isolated state folder, full suite under the lock, forum post.
