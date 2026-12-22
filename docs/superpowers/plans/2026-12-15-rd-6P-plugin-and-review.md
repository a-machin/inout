# 6P plan

Tasks 1 and 2 can run now. Tasks 3 to 5 wait for 6N to merge into main (then merge main into rd-final).

1. Throwaway with the plugin: `git archive` of the plugin's main into `/private/tmp/inout-redesign/6P/`, own HOME, demo data and made-up decisions. Runner kept in `evidence/6P/`.
2. Walk the ways in at 200x50 with the installed plugin, then with `revamp-finish` plugin, and the narrow width once. Record `evidence/6P/plugin.md`.
3. Review: one fresh subagent each for server and protocol, the window, and the store and what's saved on disk. Verify each finding before fixing; fix with a failing test first. Record `evidence/6P/review.md`.
4. Upgrade: build bc92cf0, open projects and sessions, swap to the new build, check, swap back. Record `evidence/6P/upgrade.md`.
5. Verify: the full race run, plugins/tally and `make lint` twice on the last commit; `git merge-tree --write-tree main rd-final`; a fresh reviewer on the 6P diff; status to main.
