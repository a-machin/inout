# Improve a prompt while you write it

The user types "fix the flaky login test" to a Claude and presses the prefix then `W`. A float opens over the session with the draft on the left and a full brief on the right, the changes marked. Enter puts the brief in Claude's box, unsent. Esc keeps the draft as it is. It's the roadmap item the user chose on 23 December, and on 4 December the user decided that it rewrites rather than pointing out gaps.

## Reading the draft and putting the brief back

The draft is in Claude's own box, which InOut doesn't draw. Three ways were considered.

| Way | For | Against |
|---|---|---|
| Claude's own editor key (picked) | Exact text both ways. Claude does the swap itself, and its undo (`ctrl+_`) brings the draft back | Only for a Claude started with this build, as it's set up when the program starts |
| Read the screen, then clear the box and paste | Works on any Claude | Claude wraps lines itself, scrolls a long draft and shows a long paste as `[Pasted text #1 +59 lines]`, so text would be lost. Clearing is a guess |
| A box InOut draws, which sends to the session | Nothing to read back | A second place to type. A draft already in Claude's box has to be retyped |

`ctrl+g` in Claude writes the draft to a file, runs `$VISUAL` on it, and loads back what was saved. Tried on Claude 2.1.356, nothing sent:

- Wrapped lines, blank lines, trailing spaces, emoji and a 60 line paste all came back byte for byte.
- A saved file replaced the draft, and one undo brought it back whole, placeholders included.
- An editor that failed, or changed nothing, left the box as it was.
- It works while Claude is working.
- Shell mode (`!`) hands over the text without the `!`, so InOut looks for it on the screen and refuses.

So a Claude tab starts with `VISUAL` naming a small script of InOut's. The script asks the server whether an improvement is under way in this tab. If not, it runs the user's own editor with the same arguments. The script has the editor's own file name (`code`, `vi`), since Claude treats a windowed editor differently by its name, so the user's own `ctrl+g` looks and works as before. If InOut can't be reached, the user's editor runs.

### What keeps the draft safe

1. The first `ctrl+g` only reads. The file isn't touched.
2. Taking the brief is a second `ctrl+g`. The draft Claude hands over must be the same as the one that was read, or nothing is written and the float says the draft changed.
3. The file is replaced by a rename, so Claude never reads half of one.
4. Nothing is sent. InOut never presses enter.
5. If Claude doesn't run the editor within 10 seconds (a permission question is up, say), the float says so. If the editor turns up late, it changes nothing.
6. If the stand-in crashes at any point, Claude keeps the draft, as it only loads the file of an editor that ended well. If the server restarts between the key and the editor asking, the user's own editor opens on the draft.
7. An enter within a second of the brief landing is taken for a second press of the one that took it, and isn't passed on. After that, enter sends it as usual.
8. While a swap is under way, what's typed into the tab from any window waits in its input queue, until the stand-in has ended and Claude has drawn its box again.
9. A Claude started before this build has no script. The float says to close and reopen it (reloading a tab leaves its Claude running), and `ctrl+g` isn't pressed, as that would open the user's editor.

## The rewrite

It runs as session records do: `claude -p` with no tools, safe mode, nothing saved, a JSON schema, its own process group, killed at the time limit or on esc. The program is the notes plugin's setting. The model is always sonnet: tried on 11 made-up drafts, haiku added asks of its own ("tell me before changing it") and dropped the `5m` from a `/loop`, and sonnet did neither and took 4 to 8 seconds. The runner moves out of `record` into `internal/oneshot`, which both use.

It's given the draft, what the session already shows (project, repo, branch, title, InOut's summary, the last few prompts and replies, with secrets removed) and `~/.claude/CLAUDE.md` for how the user writes. It's told to keep the user's words where they work, not to invent, and to leave a short `(Question: which test?)` where something is missing. The writing rules only matter for style, so they come marked as that.

Checked in code, not left to the model:

- **A leading `/command`** stays first and only the rest is rewritten.
- **`[Image #1]` and `@file` mentions** in the draft must be in the brief. If one is missing, it fails and says so.
- **Long drafts** go with numbered lines, and the model writes `[[lines 3-62]]` for a part it keeps, which InOut fills in. A pasted log comes back exact, and quickly.
- **File names, links and ticket numbers** in the brief that aren't in anything the model was given are listed in the float as "Not in your draft or this session".

## The float

A float over the session, in the usual frame and size. It opens at once, saying "Reading your draft…", then shows the draft with "Writing the brief…". When the brief comes, words that went are marked on the left and new ones on the right. In a narrow window the brief is above the draft. The arrows, `j`/`k` and the wheel scroll both sides.

- Enter does nothing until the brief has been up for 0.4 seconds, as with a yes/no, so an enter already on its way can't take one nobody has read.
- The float closes once Claude has the brief, so what the user types next goes after it.
- Every other key is ignored while it's open. None reaches Claude.
- It stays up when an agent moves the window under it. If its session ends, it stays and says so, with the draft still on it.
- If anything fails, the draft in Claude's box is as it was and the float says why.

## Key

The prefix then `W`, "Improve prompt", under Session. No direct key.
