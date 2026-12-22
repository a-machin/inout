# Drawing speed: plan

Spec: `docs/superpowers/specs/2026-12-23-sp-0B-drawing-speed-design.md`

1. `BenchmarkTyping` in `internal/server/typing_bench_test.go`: a key to its drawing, with 0, 1, 2 and 4 busy tabs, streaming and flat out. Run it on the code as it is.
2. Guard tests in `internal/app/gather_test.go`, with no clock in them, seen failing first:
   - 160 waiting screens from four tabs make one drawing, and each tab ends on its last rows and cursor
   - any other message, and a screen that names the focused tab, keeps its place and ends the batch
   - the last screens before the connection ends still show
3. `listen` gathers waiting screens (`server.go`), `serverMsg.before` and its loop in `update` (`model.go`, agreed with 0A).
4. Benchmark before and after in turns, three rounds, load average beside each. `BenchmarkOutput` before and after, for the window with no split.
5. `scripts/test ./internal/app`, and the joined window and server tests in `internal/server`.
6. Post how to run the benchmark as a `contract` for 3I.
7. **Needs 0A:** merge `split-panes`, make the benchmark's window split for real, and measure one pane against two.
