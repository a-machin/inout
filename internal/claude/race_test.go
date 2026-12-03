//go:build race

package claude

// The race detector makes decoding about ten times slower, so timing budgets
// meant for the real binary are scaled by this under -race.
const raceSlowdown = 10
