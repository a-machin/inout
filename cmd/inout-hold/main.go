// Command inout-hold is a tab's holder, and what passes on its Claude's InOut
// tools (internal/toolrelay), so that what each tab has takes little memory. scripts/build puts it inside inout, which
// starts it (see internal/holderbin). It's never installed or run by hand.
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/AaronMachin/inout/internal/holdcmd"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/version"
)

func main() {
	// What a holder keeps is the tab's output. By default Go lets what has
	// been finished with grow to as much again before it's cleared.
	debug.SetGCPercent(20)
	switch {
	case len(os.Args) == 2 && os.Args[1] == "version":
		fmt.Println(version.Version)
	case len(os.Args) > 1 && os.Args[1] == "hold":
		if err := holdcmd.Run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "inout-hold:", err)
			os.Exit(1)
		}
	case len(os.Args) == 2 && os.Args[1] == "tools":
		if err := toolrelay.Main(); err != nil {
			fmt.Fprintln(os.Stderr, "inout mcp:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "inout-hold is part of inout, which starts it for each tab.")
		os.Exit(2)
	}
}
