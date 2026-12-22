# 7W plan: the right thing on screen

Spec: `docs/superpowers/specs/2026-12-22-rd-7W-onscreen-design.md`. Each task is a failing test, the fix, the package's nearby tests, one commit.

Tasks 1 to 5 use files nobody else has. Tasks 6 to 10 wait for main's answer to p552 about files others are in.

- [ ] 1. **Nothing open** (spec 3). Test: `server/onscreen_test.go`, the pick, back, float order with messages let through by hand. Fix: `floatmove.go` `projectMoved`, settle in the `asked` branch when the open tab is in the project.
- [ ] 2. **Main harness from the list** (4). Test: `app/onscreen_test.go`. Fix: `goToNote`, `notelist.go`.
- [ ] 3. **Pins** (5). Tests: list, delete, copy mode, mouse copy over both harness floats; a float's shell. Fix: `pinsTab` in `pins.go`, used by `openPins`, `pinRows`, `followPins`, `openPin`, `takeRegion` and the mouse copy; the float's `does` opens the list.
- [ ] 4. **Closed harness's name** (9). Test: asking and stopped entries for both harnesses. Fix: `history.go`.
- [ ] 5. **Tests for what's already fixed**: float shell names, new window on a float shell, ctrl+t from Everything.
- [ ] 6. **Harness restart** (7). Server: `restartMain` in `harness.go` under `mainMu`: the live one, else the newest closed tab with that project and key main that has a conversation, else a fresh one in that entry's role and folder. `client.harness` uses it. Window: `noFixed` lets a project's harness through to `GoToFixed`, `land` doesn't. `claude.go` keeps the conversation on /exit.
- [ ] 7. **Popover during a search** (1). `SearchFrom` on the show; `spaces.go`, `calls.go`; window half in `findblock.go`, `spacefloat.go`, `openspace.go`.
- [ ] 8. **Goto under a float** (2). `uncover` from `Server.goTo`; the window closes through `movedUnder` or tells the server its float is still up.
- [ ] 9. **Panels** (6). Mark the panel in `reconnectedMsg`.
- [ ] 10. **Number 0** (8). `docs/plugins.md`, tally, Ask prompt.
- [ ] 11. Random orderings again over the finished branch, tracing what's left.
- [ ] 12. Captures from a throwaway, `evidence/7W/README.md`, full tests under the lock, lint, a fresh reviewer.
