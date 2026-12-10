// Tally counts Claude's turns on each tab. It is an example InOut plugin:
// `tally serve` is the plugin's process, `tally pane` is its panel,
// `tally peek` is its test popover.
package main

import (
	"fmt"
	"log"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: tally serve | tally pane | tally peek")
		os.Exit(2)
	}
	log.SetFlags(0)
	log.SetPrefix("tally: ")
	var err error
	switch os.Args[1] {
	case "serve":
		err = run(os.Stdin, os.Stdout, os.Getenv("INOUT_PLUGIN_DATA"))
	case "pane":
		err = runPane(os.Getenv)
	case "peek":
		err = runPeek(os.Getenv)
	default:
		fmt.Fprintf(os.Stderr, "tally: no command %q (serve, pane or peek)\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
