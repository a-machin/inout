# Reading back Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Scroll, select and copy in one pane of a split while the others stay put.

**Architecture:** `m.scroll` stays the place of the terminal with the keys. `m.parked` (`map[string]*scrollback`) holds the other panes' places. Fetching, replies and drawing work on a `*scrollback`, so both use the same code. A place is parked at the end of `Update` when the keys have gone to another pane, and taken up in `setFocus`.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2.

**Spec:** `docs/superpowers/specs/2026-12-23-sp-1H-reading-back-design.md`

The tasks share scroll.go, so one builder does them in order.

## Global Constraints

- `GOFLAGS=-buildvcs=false` in front of every go command; tests through `scripts/test ./internal/app -run <names>`.
- With no split, `m.parked` is empty and nothing draws or behaves differently.
- No new keys. UK English, no em-dashes, made-up names only.
- Commits end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review Focus

1. A history reply for one pane arrives after the keys have moved: it lands in the right pane's rows (Task 1).
2. A simple click in a live pane while it prints doesn't leave it one line back (Task 3).
3. A pane that closes, changes size, or is reattached doesn't keep an old place (Task 2).
4. A float showing a tab that's also a pane (Task 2).

## Task 1: a pane without the keys scrolls

Files: `scroll.go`, `model.go` (the field), `server.go`, `shellmouse.go`, `panes.go`, `gutter.go`, test `panescroll_test.go`.

- [ ] Failing tests: the wheel over b scrolls b only, and its title says how far; a program that wants the wheel gets it, keys unmoved; output in b leaves its rows still; typing in a leaves b; two panes at different places; line numbers with `copy`; replace `TestAWheelOverAnotherPaneScrollsNothing`.
- [ ] `scrollback` gains `w, h`, the program's size when the place was taken. `window`, `fetch`, `askMissing`, `historyReply`, `dropSpan` and `historyFailed` take or find the `*scrollback`.
- [ ] `paneWheel(tab, msg)`, `parkedChanged(tab)`, `scrolledRows(sb, h)`.
- [ ] `blockWheel` calls `paneWheel` for a pane without the keys, unless a selection is being dragged. `paneLayers` and `paneFrame` draw the place.
- [ ] Tests pass, commit.

## Task 2: places follow the keys

Files: `scroll.go`, `model.go` (`Update`, `setFocus`, reconnecting), `copymode.go`, test `panescroll_test.go`.

- [ ] Failing tests: `ctrl+shift+l` and prefix with an arrow leave a where it was and b keeps its own; copy mode ends and leaves a on its lines; the keys move out of copy mode towards a pane only; adding a pane beside b keeps a's place and drops b's; going outside the split, a window resize, a new `Gen` and a reconnect drop places.
- [ ] `parkPlace(from, was)` and `dropPlaces()` at the end of `Update`, `takePlace(id)` in `setFocus`.
- [ ] Tests pass, commit.

## Task 3: clicking, selecting, copying and searching in one pane

Files: `selection.go`, `copymode.go`, test `panescroll_test.go`.

- [ ] Failing tests: a click on scrolled-back b gives it the keys and keeps its place; a click on a live b that prints between press and release leaves it live; a drag past b's edge copies only b's text; a wheel over a during a drag in b scrolls b; copying in a while b prints; a search in a while b prints and is scrolled back.
- [ ] `copyMode.back`: a click that selects nothing leaves the view scrolled back.
- [ ] Tests pass, commit.

## Task 4: hand over

- [ ] Merge `split-panes`, run the pane, scroll, copy, search, gutter, wheel, mouse and pace tests, vet.
- [ ] A fresh agent reviews the diff against this plan. Fix what it finds.
- [ ] Check the diff for private names and paths. Post `status`.
