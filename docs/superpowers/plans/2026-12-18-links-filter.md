# Links list filter Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Plugin lists can opt into type-to-filter and groups; the links list uses both.

**Architecture:** Two optional fields on a list (`filter`, `groups`) and one on a row (`group`) pass from manifest and `list/set` through the server to the window. The window's `visibleRows` applies the open list's query and group, so selection, clicks and drawing follow without other change.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2.

**Spec:** `docs/superpowers/specs/2026-12-18-links-filter-design.md`

## Global Constraints

- Lists without `filter` or `groups` draw and key exactly as before.
- Keep `internal/app` changes to `pluginlist.go` plus the one-line call in `keypress.go`.
- Never push.

## Review Focus

- A filter that matches nothing, then backspace: rows come back and the highlight is on the top row.
- Rows arriving (list/set) while a filter is typed: still filtered, highlight stays valid.
- Click on a row while filtered: picks the filtered row under the mouse, not the unfiltered one.
- Mark click while filtered: pins the row under the mouse.
- Esc with a filter: clears, second Esc closes.

---

### Task 1: Protocol, manifest and server carry `filter`, `groups`, `group`

**Files:** `internal/protocol/protocol.go`, `internal/plugin/manifest.go` (+ test), `internal/server/plugins.go`, `internal/server/lists.go` (+ test)

**Produces:** `protocol.PluginList.Filter bool` (`json:"filter,omitempty"`), `protocol.PluginList.Groups []protocol.PluginListGroup` (`ID, Label`), `protocol.ListRow.Group string`. Manifest `List.Filter` (`toml:"filter"`), `List.Groups []ListGroup` (`toml:"groups"`).

- [ ] Tests: manifest refuses a group with no id or label, a repeated group id, and with `filter = true` a list key that types (`"p"`, `"space"`); accepts `ctrl+t`. Server: a row's `group` must be one of its list's group ids (else -32602) and reaches the window.
- [ ] Implement, run `go test ./internal/plugin ./internal/server`.

### Task 2: The window filters

**Files:** `internal/app/pluginlist.go`, `internal/app/keypress.go:56-58`, `internal/app/pluginlist_test.go`

**Consumes:** Task 1 fields. **Produces:** `pluginList.query *Input`, `pluginList.group int` (0 = All), `pluginListKey(k, text string)`.

- [ ] Tests (in `pluginlist_test.go`): typing narrows the list; backspace widens; Tab cycles All / URLs / Files and shift+Tab goes back; no matches draws `Nothing matches "zz"`; Esc clears then closes; a list without `filter` still takes `p` as its key and j/k with vim; a click while filtered picks the filtered row; the box footer shows `[All]`.
- [ ] Implement: filter inside `visibleRows` when `m.plist` is that list; reset `sel/top` and `moved` on query or group change; title ` <Title> › <query> `; footer groups via `raisedBox`'s footer (needs `dropBox` to take a footer, or call `raisedBox` directly from `pluginListBox`).
- [ ] Run `go test ./internal/app -run PluginList`.

### Task 3: Links plugin uses it, docs

**Files:** `internal/builtin/links/inout-plugin.toml`, `rows.go`, `serve.go:338`, tests in `serve_test.go`, `rows_test.go`; `docs/plugins.md`, `README.md` if it names the pin key.

- [ ] Tests: row group is `files` for File, `urls` otherwise; manifest has `filter`, two groups, `mark_key = "ctrl+t"`; choosing with `ctrl+t` pins.
- [ ] Implement, `make build test lint`.
- [ ] Run InOut for real (a dev server, not A's), drop the list, type, Tab, ctrl+t, Esc.
- [ ] Commit.
