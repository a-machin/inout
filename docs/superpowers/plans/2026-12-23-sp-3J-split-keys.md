# Split keys: plan

**Goal:** the ten things in the spec take one or two presses.
**Spec:** docs/superpowers/specs/2026-12-23-sp-3J-split-keys-design.md
**Tests:** `GOFLAGS=-buildvcs=false scripts/test ./internal/keys`, and `./internal/app -run <names>`.

Each task: failing test, code, passing test, commit. They share keys.go and splitkeys.go, so one builder does them in order.

- [ ] **1. Actions, keys and the menu.** keys.go: 15 actions, labels, `All`, direct keys (marked `added`), the Split group. menu_test, keys_test. popup.go: drop blank lines when that makes everything fit. Test: the whole menu at 80x24 with built-ins and another plugin, and with the decisions plugin.
- [ ] **2. `m.direct`.** keypress.go, float.go. Tests: each `ctrl+alt` key reaches the program with no split, in a float and in the decisions box; none does in a split; prefix first sends it through.
- [ ] **3. Resize, fill, even, swap, take out.** splitkeys.go, keypress.go `do`. Tests: what each does, with no split, filled, no room, at the least size.
- [ ] **4. Last tab and main agent.** Tests: side picked, no room, from another split, `M` twice, in the main agent, none open.
- [ ] **5. New shell and Claude in a pane.** tabcoming.go: `tabAsk.beside`. Tests: lands on the side with the keys, typing meanwhile goes to it, no room, pane closed meanwhile, older server.
- [ ] **6. The pane before this one.** model.go: `visited`. Tests: there and back, a board, skips tabs outside the split, straight after adding, nothing with no split.
- [ ] **7. Floats and columns.** `aboutOpenTab`, floatscope.go. Test: every new action in a float changes no split.
- [ ] **8. Help, README, golden files.**
- [ ] **9. By hand** in a throwaway InOut, reviews, merge split-panes, `status`.
