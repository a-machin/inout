# 3J plan

Spec: `docs/superpowers/specs/2026-12-15-rd-3J-integration-design.md`. Tasks 2 and 3 can run at the same time; the rest are in order.

1. **Merge main.** Done when the links list and a file link work in a real run, and the prefix popup shows the key.
2. **Remove the old layout's code** (`internal/app`, then settings, keys, layout, server messages). Order: cut the live call sites; move live helpers out of `tabbar.go`, `topbar.go`, `bartree.go` and `tabpopup.go`; delete the files and the four modes; then `tabBarWidth` and `topBar`, the `TabBar`, `FocusPanel` and `Home` actions, the unused `internal/layout` functions, `project-details` and `open-pr`. `listStubs` and the duplicate name helpers go too. Each step builds, vets and passes `go test ./internal/app`. No golden of the new layout changes.
3. **Leftovers.** One commit each, test first: the client starts a server again when its first gives up waiting for the lock; a failed save of the closed tabs or history is tried again; move acts on the open session; esc in search; the state line's label; d on the record then esc. Measure drawing with 150 sessions.
4. **Merge `redesign`** once 1G is in it.
5. **README** outside the key sections, and `docs/plugins.md` where it describes the old layout.
6. **Check**: full race suite, Tally, lint, merge test against main, a real run with captures, a fresh review of the diff.
