# 6P: the decisions plugin and the final review

## Intent

The redesign is on main. Before the user installs it, somebody who built none of it tries every way into the decisions plugin in the new InOut, reads the merged diff for bugs and checks that the user's open work survives the upgrade.

## Goals

- Every way into the plugin tried in a real run, with the plugin the user has installed and with its `revamp-finish`.
- `bc92cf0..5b1843d` read in parts by reviewers with no history, and the real faults fixed, each with a test.
- Old build to new and back again in a throwaway, with nothing lost.
- The full tests clean twice on the last commit.

## Non-goals

- Changing the decisions plugin, `internal/app/dock.go`, `internal/app/strip.go` or decision jumps. Faults there are reported.
- Live sends to a real Claude. Listed as not checked.
- New features or design changes. Anything bigger than a fix is a challenge to main.

## Approaches

1. Drive a real InOut in tmux with demo data, and use tests only to pin the faults found (picked: the faults that matter here are in how the parts meet, which unit tests already passed over).
2. Write an automated end-to-end suite for the plugin's ways in. More lasting, but it would pin a plugin another project is changing this week.

## Safety

The throwaway has its own HOME, config, state and decisions store, and a fake `claude`. The plugin is built from a `git archive` copy, so nothing is written in the plugin's repo, which the user's InOut runs from.
