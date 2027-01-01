package cli

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every flag a command's own source reads is in the flags its help lists, so
// one added to a parser without a line in the help fails here. plugin.go is
// left out, as it has git's flags in it too.
func TestEveryFlagReadIsInTheHelp(t *testing.T) {
	for file, us := range map[string][]usage{
		"act.go":            {actUsage},
		"config.go":         {configSaveUsage, configLoadUsage, configUndoUsage},
		"deliveries.go":     {deliveriesWatchUsage, deliveriesAckUsage},
		"improve.go":        {improveDiffUsage, improveApplyUsage},
		"improve_digest.go": {improveDigestUsage},
		"improve_run.go":    {improveRunUsage, improveReadyUsage, improveStatusUsage},
		"look.go":           {lookUsage},
		"offer.go":          {offerUsage},
		"perf.go":           {perfUsage},
		"report.go":         {reportUsage},
		"setup.go":          {setupUsage},
		"tab.go":            {tabNewUsage, tabClosedUsage, tabReopenUsage},
		"update.go":         {updateUsage},
	} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var listed []string
		for _, u := range us {
			listed = append(listed, flagNames(u.flags)...)
		}
		read := regexp.MustCompile(`"(--[a-z][a-z-]*)=?"`).FindAllStringSubmatch(string(src), -1)
		if len(read) == 0 {
			t.Errorf("found no flags in %s", file)
		}
		for _, m := range read {
			if m[1] != "--help" && !slices.Contains(listed, m[1]) {
				t.Errorf("%s reads %s, which its help doesn't list", file, m[1])
			}
		}
	}
}

// The README, the install page and the script itself have the same line.
func TestTheInstallLineIsOne(t *testing.T) {
	const line = "curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh"
	for _, file := range []string{"README.md", "docs/install.md", "install.sh"} {
		b, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), line) {
			t.Errorf("%s doesn't have %q", file, line)
		}
	}
}
