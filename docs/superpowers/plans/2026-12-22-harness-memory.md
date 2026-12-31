# Harness memory: build plan

Design: `docs/superpowers/specs/2026-12-18-harness-memory-design.md`.

1. **The tidy** (`internal/server/harnessmemory.go`, tests beside it).
   - `tidyMemory(memory, now, known)` is pure: it gives the new `memory.md` and the entries that ended. Only entries under `## For now` count, up to the next `#` or `##` heading.
   - `tidyHarnessMemory(dir, now, ended)` reads the file, writes `memory-ended.md` and then `memory.md`, each through a temporary file and a rename. It writes nothing when nothing changed.
   - Tests: the last day itself and the day after, an archived, an open and an unknown project, no end, an impossible date, indented lines, no `## For now` heading (same bytes, file not written), other headings untouched, a second tidy on the same day, and a failure at each of the two writes.
2. **The call**: `harnessFolder` runs it with the server's clock and projects. An error is logged and the harness still starts. Tests: a first start and a fresh start both tidy; a tidy that fails still opens the harness.
3. **The instructions**: the memory section of `harness.md`, the notes paragraph of `standing.md`, and the README's line. A test checks the shipped roles still parse (there already).
4. **Drafts for the user**, outside the repo: the new `memory.md` and the changes to the user's role files. The real ones aren't touched.
5. Fresh review of the whole diff, then `lockf -k /tmp/inout-full-tests.lock make build test lint`, then the forum post.
