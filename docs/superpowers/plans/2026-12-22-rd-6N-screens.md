# 6N plan

Checks are tasks 1 to 7 and run in parallel, each on its own throwaway. They change no code.

1. S01 to S07 and S13 (S13 first, on an empty throwaway).
2. S08 to S12 (three widths) and S14.
3. W1 to W5 panel by panel.
4. Keys page: column and list tables, with vim off.
5. Keys page: terminal, float, prefix, global tables, Focus and Mouse rules.
6. The brief's extra checks: two windows, server lost, clicks, board cards, motion, paste, esc.
7. `docs/design-guidelines.md` rules, A's 16 points, and 1F's known gaps.

Then, one at a time:

8. Fix what was found, in batches by area, test first, one commit each.
9. Re-capture the fixed screens on the new build and write the five tables.
10. `go test -race` as the brief gives it, the plugins' tests, `make lint`.
11. A fresh reviewer reads the diff against this plan; fix what it finds.
12. Final `status` to main.
