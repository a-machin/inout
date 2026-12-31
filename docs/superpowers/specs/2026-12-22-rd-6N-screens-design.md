# 6N Screens and keys

Every screen on the canvas is reached in a real InOut and looks as drawn, and every key on the Keys page does what its row says. The brief is `briefs/6N-screens.md` in the project folder.

## What wins when two disagree

The user's words, then main's forum decisions, "Round two" in `decided.md`, `docs/design-guidelines.md`, the later changes listed in `common.md` under "Since 22 Dec", then the canvas.

## Approaches

1. One session drives one throwaway through everything in order. Simple, but slow, and the context fills with screen captures.
2. **Picked:** several subagents, each with its own throwaway and a copied binary, check one area each and change no code. Faults are then fixed one batch at a time in the worktree, test first, and re-captured on the fixed build.
3. Turn every board into a golden test. Goldens can't show that a real InOut reaches the screen, which is what the brief asks for.

## Constraints

- Nothing outside the working tree but `evidence/6N/`. Throwaways have their own HOME, so the decisions plugin never reads the real `~/.claude`.
- The decisions plugin is built from a copy of its `main`. Faults in it, `dock.go`, `strip.go` or decision jumps go to main in the forum and aren't fixed here.
- A fault bigger than a fix goes to main as a `challenge`.

## Outputs

`evidence/6N/`: `screens.md`, `keys.md`, `wireframes.md`, `guidelines.md`, `feedback.md`, with captures beside them. Each fix has a test.
