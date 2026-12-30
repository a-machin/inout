# Notes, forum and board in a split: plan

**Goal:** a project's notes, forum and board go beside a session by dragging, `ctrl+b` `s` and `ctrl+b` `-`, open or not.
**Spec:** docs/superpowers/specs/2026-12-24-sp-3K-notes-forum-board-in-a-split-design.md
**Tests:** `GOFLAGS=-buildvcs=false scripts/test ./internal/app -run <names>`

- [ ] **1. Tests first,** panepage_test.go: each way, each kind, open and not; refused, late, no room, pane closed, dropped twice; a click still opens the page; rows that can't be a pane.
- [ ] **2. Asking for a page and putting it in its pane.** panepage.go, with its wait in places.go and tabcoming.go, and a line in server.go for a refusal.
- [ ] **3. Dragging.** listblock.go, panedrop.go.
- [ ] **4. The list.** splitpick.go, two lines of palette.go.
- [ ] **5. The last tab.** splitkeys.go.
- [ ] **6. README, by hand in a throwaway InOut, a fresh review, `status`.**
