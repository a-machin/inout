# Attention with panes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A builder kept in view in a split still gets forum posts, while offers, flags and pop-ups wait for the pane Ash is typing in.

**Architecture:** `windowsOn` ("Ash is on it") and `shownInWindow` ("on screen") keep their meanings. Two small server functions join them: `heldByWindow` for wakes and `paneSeen` for desktop notifications. The window gets `paneInView`, which stops pop-ups about a pane in view, and `paneFrame` colours the title instead.

**Tech Stack:** Go, Bubble Tea and lipgloss in the window.

**Spec:** `docs/superpowers/specs/2026-12-23-sp-1C-attention-design.md`

**Waits for:** every task needs 0A merged into `split-panes`, and `split-panes` merged into `sp-attention`. Check with `git log --oneline split-panes | grep sp-layout`.

## Global Constraints

- With no split, the window draws and behaves exactly as before (decided 10). The two half-typed fixes are the only change for a single session.
- A float, a covered window and a page over the panel keep today's rules for wakes.
- Only the pane with the keys has a lit border (decided 12).
- `GOFLAGS=-buildvcs=false scripts/test ./internal/<package>`. Never the whole of `internal/server`: use `-run`.
- Leave `internal/cli/hook.go`, `hook_test.go`, `internal/mcp/instructions.go` and `server_test.go` alone. Ask `main` before editing frame.go.
- No real names, hosts or home paths in anything committed. UK English, no em-dashes. Commits end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review Focus

- An agent's goto moves the keys (not a click): the pane they left still gets its waiting post. Task 1.
- The keys go into a pane just as a wake is about to be typed, then leave again: the post still goes in. Task 1.
- A Claude suspended with ctrl+z in a pane without the keys: tried once, never in a loop. Task 1.
- Half a line typed after queuing a prompt, then the queued prompt starts: the half line still counts. Task 2.
- Ash is in the browser while a pane asks for permission: a desktop notification still comes. Task 3.

---

### Task 1: Posts wake a pane without the keys

**Files:**
- Modify: `internal/server/forum.go` (`claimWake`, `typeWake`, `stopped`, `stoppedShowing`, `shownInWindow`'s neighbour), `internal/server/scope.go` (`wakeFacts.Shown`, `errShown`, comments), `internal/server/client.go` (`showIf`)
- Test: `internal/server/panewake_test.go` (new), `internal/server/scope_test.go`

**Interfaces:**
- Consumes: 0A's `c.panes []string`, `c.hidden map[string]bool`, `c.covered`, the test helper `showPanes(on, others...)`.
- Produces: `func (s *Server) heldByWindow(id string) bool`; `func (c *client) heldLocked() []string` (`inViewLocked` less each of `c.panes` that is neither `c.focused` nor `c.base`); `func (s *Server) letGo(ids []string)`; `wakeFacts.Held` in place of `Shown`, `errHeld` in place of `errShown`.

- [ ] **Step 1: Write the failing tests** in `panewake_test.go`, each with `forumServer`, `sessionTab(…, "1B1", claude.Done)` as `id`, a second working tab `other`, and `pipeClient`. "Post" is `srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: …, Affects: []string{"1B1"}})`. "Woken" is `eventually(… typed(out) == wakeText(p)+"\n")`. "Not woken" is `inputSettled(t, srv, id)`, then `typed(out) == ""`, `len(notes(t)) == 0` and p in `srv.unseenPosts(id)`.

| Test | Steps | Want |
|---|---|---|
| `TestAPostWakesAPaneWithoutTheKeys` | `showPanes(other, id)`, post | woken |
| `TestAPaneThatFinishesIsWokenForAWaitingPost` | id working, `showPanes(other, id)`, post, `Stop` hook | woken |
| `TestAPostWaitsForThePaneWithTheKeys` | `showPanes(id, other)`, post; then `showPanes(other, id)` | not woken; then woken |
| `TestAGotoToAnotherPaneLetsAPostIn` | `showPanes(id, other)`, post, `window(srv).goTo(other)`, `c.focusedOn(other)`, `showPanes(other, id)` | woken |
| `TestAHalfTypedPaneIsntWoken` | `showPanes(id, other)`, `typeText(id, "let's")`, wait for `Draft`, `showPanes(other, id)`, post | not woken |
| `TestAPaneWithTheKeysInAnotherWindowIsHeld` | window 1 `showPanes(other, id)`, window 2 `show(id, 80, 24, id)`, post; window 2 `show(other, …)` | not woken; then woken |
| `TestAFloatOverTheSplitChangesNothing` | the show has id first (the keys' pane), an `ownedShell` of id focused over it, `other` as a pane; post to id. Then the same with `other` first and its own float, id as a pane | not woken; then woken |
| `TestAWakeThatMetTheKeysGoesInOnceTheyLeave` | hold id's queue with a gate op as `TestWakeTypesNothingIntoASessionThatStarted` does, `showPanes(other, id)`, post, `showPanes(id, other)`, open the gate, `inputSettled`; then `showPanes(other, id)` | not woken; then woken once |
| `TestASuspendedPaneIsntTriedOverAndOver` | `claudeInShell`, `suspend`, `showPanes(other, id)`, post, `drained` | nothing typed, `Starting` false, and still false 200 ms later |

Also in `scope_test.go`, rename the `Shown` row of `TestMayWake` to `Held`/`errHeld`.

- [ ] **Step 2: Run them**: `GOFLAGS=-buildvcs=false scripts/test ./internal/server -run 'Pane|MayWake'`. Expected: build failure on `Held`; with the rename alone done, the woken cases fail by timing out.
- [ ] **Step 3: Implement.**
  - `heldByWindow` is `shownInWindow`'s loop over `heldLocked()` in place of `inViewLocked()`, `c.dropping` included. Share the loop between the two rather than copying it.
  - `claimWake`, `typeWake`'s recheck, `stopped` and `letGo` use `heldByWindow`. `harness.go:97`, `projectlife.go`, `boardtab.go` and `harnesscalls.go` stay on `shownInWindow`.
  - `letGo` is the goroutine body of `stoppedShowing` moved out (each id and its `lookTab`, once each, `wakeWaiting` if not held). `stoppedShowing` calls `harnessLeft` then `letGo`.
  - `showIf`: take `heldLocked()` before anything changes and again once `c.panes`, `c.hidden`, `c.covered`, `c.focused` and `c.base` are set. After `stoppedShowing(left, baseWas)`, call `letGo` with those in the first, not in the second and not in `left`.
  - `typeWake`: only when the recheck failed because of `heldByWindow`, after `release()` run `letGo([]string{r.ID})`. Every other reason stays as it is.
- [ ] **Step 4: Run** `… -run 'Pane|MayWake|Forum|Wake|Woke|Woken|Draft|Leaving|Shown|Covered|Hidden|HeldCard|Harness|Archive|BoardTab'`. Expected: ok.
- [ ] **Step 5: Commit** `feat: a forum post wakes a Claude in a pane without the keys`.

### Task 2: Half typed stays true to what's in the box

**Files:**
- Modify: `internal/server/forum.go` (`keyTyped`, `drafting`, `claudeMoved`), `internal/server/scope.go` (`wakeFacts`), `internal/server/client.go` (`input`, `TypeKey`, `TypePaste`)
- Test: `internal/server/draftkept_test.go`

**Interfaces:**
- Consumes: `wakeFacts` from Task 1.
- Produces: `wakeFacts.Typed bool` ("text has gone in since the last enter, whatever was held with it"); `func (c *client) inputAfter(m protocol.Message, what string, before func(id string), f func(*term.Term)) string`, with `input` calling it with a nil `before`.

- [ ] **Step 1: Write the failing tests.**

```go
// Ash queues one prompt, types half of the next, and the first is taken up.
func TestAQueuedPromptStartingKeepsWhatWasTypedAfterIt(t *testing.T)
	// typeText "one\r", then "tw"; wait for Draft
	srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Working, claude.Working)
	// want srv.wakeFactsOf(id).Draft == true

// Claude set to send with ctrl+enter: no plain enter is seen.
func TestAPromptSentWithAnotherEnterLeavesNoDraft(t *testing.T)
	// typeText "one"; srv.keyTyped(id, uv.Key{Code: uv.KeyEnter, Mod: uv.ModCtrl}); Draft still true
	srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Done, claude.Working)
	// want Draft == false

// The mark is there before the key can reach the program.
func TestAKeyIsHalfTypedBeforeItIsQueued(t *testing.T)
	// a client's inputAfter with a before that records srv.wakeFactsOf(id).Draft's
	// setter having run while the tab's queue is held by a gate op: Draft is
	// true with the gate still shut and the key not yet in typed(out)

func TestAPasteIsHalfTypedBeforeItIsQueued(t *testing.T) // the same with a paste
```

- [ ] **Step 2: Run** `… -run 'Draft|HalfTyped|QueuedPrompt|AnotherEnter'`. Expected: the first fails with Draft false. The two queue tests may pass already, as today's order is a race: they are there to hold the order.
- [ ] **Step 3: Implement.**
  - Text and paste mark `Draft` and `Typed` in `before`, which `inputAfter` runs after its refusals (`isReturning`, no such tab) and just before `srv.input`. Enter and ctrl+c clear `Draft` after the key is queued, as today.
  - Whether a key answers a permission prompt is still judged before `Answered` runs.
  - Enter with any modifier, `uv.KeyKpEnter` included, clears `Typed`. Plain keypad enter clears `Draft` as plain enter does.
  - `claudeMoved` on `UserPromptSubmit` clears `Draft` only when `Typed` is false.
  - ctrl+g's `ownEditorKey` keeps running after the key is queued.
- [ ] **Step 4: Run** `… -run 'Draft|HalfTyped|QueuedPrompt|AnotherEnter|Answering|Wake|HeldCard|SendMain|NotesLine|LineInto|Improve|LastRan'`. Expected: ok.
- [ ] **Step 5: Commit** `fix: a post is never typed onto words typed after a queued prompt`.

### Task 3: What the server tells Ash about a pane

**Files:**
- Modify: `internal/server/notify.go` (`claudeNews`), `internal/server/claude.go` (`paneSeen` beside `windowsOn`), `internal/server/improve.go` (`closeImprover`), `internal/server/calls.go` (space-open), `internal/server/notestab.go` (`openNotesFrom`), `docs/plugins.md:490`
- Test: `internal/server/paneattention_test.go` (new)

**Interfaces:**
- Consumes: `c.panes`, `inViewLocked`, `s.lastInput`, `s.clock()`.
- Produces: `func (s *Server) paneSeen(id string) bool`: some window has id in `c.panes` and `inViewLocked()`, with `c.focused == c.base` (no float open), and `s.lastInput` is under `paneSeenFor = time.Minute` ago. `func (s *Server) notOnTab(id string) error`: the refusal below.

- [ ] **Step 1: Write the failing tests.** The window shows `showPanes(other, id)` unless said.

| Test | Steps | Want |
|---|---|---|
| `TestNoNotificationForAPaneInView` | `Notification` hook on id | `n.take()` empty |
| `TestAPaneNotifiesOnceAshHasGone` | the same with the server's clock 61 s after the last input, set as `update_test.go` does | one notification |
| `TestAPaneUnderAFloatNotifies` | a float of `other` open and focused | one notification |
| `TestAPaneUnderAPageNotifies` | the same show with `Covered: true` | one notification |
| `TestAFlagLightsAPaneUntilTheKeysGetThere` | `lookCall(id, "Which region?")`; then `showPanes(id, other)` | `"flagged"`, no note, `look(ts, id)` has the line; then a `TypeNote` with it, and no line left |
| `TestAnOfferWaitsForThePaneToHaveTheKeys` | `srv.offer(id, path, 0)`; then `showPanes(id, other)` | no offer message; then the offer |
| `TestAPluginInputWaitsForThePaneToHaveTheKeys` | as the existing input/show tests in `inputs_test.go`, on id; then `showPanes(id, other)` | none; then the input |
| `TestAnImproverInAPaneStaysOpen` | as `improve_test.go:120-151`, its tab a pane; `closeImprover` | still there; closed once no window shows it |
| `TestAskingForTheNotesFromAPane` | `srv.openNotesFrom(id)` | error `that tab is on screen, but the keys are in another pane`, and `window(srv)` still on `other` |

- [ ] **Step 2: Run** `… -run 'APane|ThePane|InAPane|FromAPane'`. Expected: the notification, improver and notes tests fail. The flag, offer and input tests pass already: they hold today's behaviour.
- [ ] **Step 3: Implement.**
  - `claudeNews`: `seen` is also true when `s.paneSeen(tab)`. The `newsStopped` exception still comes after it.
  - `closeImprover`: also returns when `s.shownInWindow(id)`.
  - `notOnTab(id)`: `that tab is on screen, but the keys are in another pane` when `shownInWindow(id)`, else today's `no window is showing that tab`. Both callers use it.
  - `docs/plugins.md`, after the sentence on `shown`: "In a split, only the pane with the keys counts."
- [ ] **Step 4: Run** `… -run 'Pane|Notify|Look|Offer|Input|Improver|SpaceOpen|Notes'`. Expected: ok.
- [ ] **Step 5: Commit** `feat: what Ash is told about a pane without the keys`.

### Task 4: The window's pop-ups and the pane's title

**Files:**
- Modify: `internal/app/toast.go` (`toastChanges`, `shownToast`), `internal/app/panes.go` (`paneFrame`, `paneInView`)
- Test: `internal/app/paneattention_test.go` (new)

**Interfaces:**
- Consumes: 0A's `m.otherPanes()`, `m.covered()`, `m.openTabFloat()`, `stateRight(t, now)`, `m.symbolColour(symbol, other)`, test helpers `splitWindow`, `change`, `toastShows`.
- Produces: `func (m *Model) paneInView(tab string) bool`: tab is one of `otherPanes()`, with no float open and nothing covering them.

- [ ] **Step 1: Write the failing tests**, on `splitWindow` (a has the keys, b is the pane on the right) with the clock fixed.

| Test | Steps | Want |
|---|---|---|
| `TestNoPopUpForAPaneInView` | b goes to `needs_you`; in turn `done`, and a new `Look` | `h.m.toast == nil` each time |
| `TestAPopUpGoesWhenItsTabBecomesAPane` | a and b not split, b finishes, toast shows, `SplitBeside("b", "a", layout.SideRight)` | `!toastShows(h)` |
| `TestAPopUpForAPaneUnderAFloat` | the project's float open, b goes to `needs_you` | `toastShows(h)` |
| `TestAPluginsPopUpShowsAboutAPane` | a `TypeToast` with `Tab: "b"` | `toastShows(h)` |
| `TestAPaneThatNeedsAshSaysSoInItsTitle` | b `needs_you`; flagged and stopped; a plugin's attention `◆` | b's top row starts with ` ● `, ` ✦ `, ` ◆ ` then the title, in `theme.NeedsYou`; its edges in `theme.Border` as before |
| `TestAPaneThatDoesntNeedAshKeepsItsTitle` | b `working`, then `done` | the row is the same as with no state |
| `TestTheSymbolFitsANarrowPane` | a pane at 42 columns with a long title, `needs_you` | row is 42 wide, starts ` ● `, ends its title with `…` |

- [ ] **Step 2: Run** `GOFLAGS=-buildvcs=false scripts/test ./internal/app -run 'PopUp|APane|NarrowPane'`. Expected: all but the float and plugin ones fail.
- [ ] **Step 3: Implement.** `toastChanges` skips and `shownToast` hides on `paneInView`, except for notes and plugins' toasts. In `paneFrame`, take the symbol from `stateRight`. When `symbolColour(symbol, theme.Muted)` is `theme.NeedsYou`, the title is symbol, space, title in that colour. Otherwise it's as today. The colour given to `frameRound` stays `theme.Border`.
- [ ] **Step 4: Run** `… ./internal/app` in full. Expected: ok.
- [ ] **Step 5: Commit** `feat: a pane that needs Ash turns its title purple instead of popping up`.

### Task 5: Check it as a whole

- [ ] Merge `split-panes`, then rerun every command above and `… ./internal/app ./internal/layout ./internal/protocol`.
- [ ] Try it in a throwaway InOut (temporary HOME, INOUT_STATE_DIR and INOUT_CONFIG_DIR): two panes, a post to the one without the keys, a permission ask there, a flag there. No key makes a split until 1D, so use a way in that isn't committed. Close it and its programs after.
- [ ] A fresh subagent reviews the diff against this plan and the spec for gaps. Fix what it finds.
- [ ] Read the whole diff for real names, hosts and home paths.
- [ ] Post `status` to `main`.
