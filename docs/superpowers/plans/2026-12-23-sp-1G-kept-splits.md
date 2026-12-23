# 1G Kept splits: plan

Spec: `docs/superpowers/specs/2026-12-23-sp-1G-kept-splits-design.md`. Each step starts with a failing test.

1. **The message.** `TypeSplits`, `Splits`, `TakesSplits` in protocol.go. `TakesSplits` on client.Conn. Test: a round trip keeps tabs, places and shares.
2. **The server keeps them.** New `internal/server/splits.go`: a `splits` type like `sides` (memory, file, `saving` lock), load, take from a window, drop an ended tab, send. One case in client.go, the welcome field, the send at hello, load and `onEnded` in server.go. Tests in `splits_test.go`:
   - a split after a restart, with its shares, and before the first tab list
   - a tab that ended while the server runs, and one that ended while it was down
   - a tab held aside keeps its place, and isn't sent
   - a file that can't be read, and one with splits that make no sense
   - two windows, with `Asked` for each
   - nothing dropped while detaching
   - no file with no splits
3. **The window.** `changeSplits` in panes.go, used by `SplitBeside` and `LeaveSplit`. `TypeSplits` in `fromServer`. The reconnect in model.go (ask `main`). Tests in `keptsplits_test.go`:
   - each change is sent once, with its number, and an answer from before the latest is skipped
   - another window's change shows
   - splits sent before the first list show in the first drawing
   - a tab missing from the list leaves without a message
   - an older server is sent nothing, and the next one that keeps splits is
4. **The mark** in `drawListRow` (listdraw.go, 2F told in p80). Tests: marked in a split and not out of one, after `↻`, gone when short of room.
5. Merge split-panes, run the tests, review by a fresh subagent, post status.
