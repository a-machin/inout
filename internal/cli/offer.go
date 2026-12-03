package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// offerWait is how long inout offer waits for A's pick unless
// INOUT_OFFER_WAIT says otherwise (in seconds).
const offerWait = 10 * time.Second

// offerEvery is how often it checks for the pick.
const offerEvery = 250 * time.Millisecond

// offerArgs is what the offer op is sent.
type offerArgs struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// Offer is `inout offer <file> [--line N]`, which Claude runs to show A a
// file rather than opening it behind their back. The tab offers the file
// in a pop-up (View, Edit, Copy full path, Don't open), and Offer prints
// what A picked: "viewed", "edited", "copied" or "not opened", or "still
// waiting" when A hasn't picked within INOUT_OFFER_WAIT seconds (10 unless
// set). It never starts a server. Outside an InOut tab, or with no server
// taking the offer, it prints the file's full path on stdout, so Claude can
// give it to A another way, says so on stderr and returns 1.
func Offer(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout offer: "+why)
		return 1
	}
	file, line, ok := offerFlags(args)
	if !ok {
		return fail("give one file: inout offer <file> [--line N]")
	}
	path, ok := paths.RegularFile(file)
	if !ok {
		return fail("no file at " + file)
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" || env("FLOATTERM_TAB_ID") != "" {
		fmt.Fprintln(stdout, path)
		return fail("not running in an InOut tab, so it couldn't be offered: give the user the path above")
	}
	var id string
	ctx, cancel := context.WithTimeout(context.Background(), lookWait)
	err := call(ctx, "offer", tab, offerArgs{Path: path, Line: line}, &id)
	cancel()
	if err != nil || id == "" {
		fmt.Fprintln(stdout, path)
		return fail("InOut didn't take the offer: give the user the path above")
	}
	wait := offerWait
	if s, err := strconv.ParseFloat(env("INOUT_OFFER_WAIT"), 64); err == nil && s >= 0 {
		wait = time.Duration(s * float64(time.Second))
	}
	deadline := time.Now().Add(wait)
	for {
		var result string
		ctx, cancel := context.WithTimeout(context.Background(), lookWait)
		err := call(ctx, "offer-result", "", struct {
			ID string `json:"id"`
		}{id}, &result)
		cancel()
		if err == nil && result != "" {
			fmt.Fprintln(stdout, result)
			return 0
		}
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		time.Sleep(min(offerEvery, left))
	}
	fmt.Fprintln(stdout, "still waiting")
	return 0
}

// offerFlags reads one file and an optional --line N (or --line=N, with one
// dash or two) from args.
func offerFlags(args []string) (file string, line int, ok bool) {
	var files []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || a == "-" {
			files = append(files, a)
			continue
		}
		if name != "line" {
			return "", 0, false
		}
		if !hasValue {
			if i+1 >= len(args) {
				return "", 0, false
			}
			i++
			value = args[i]
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return "", 0, false
		}
		line = n
	}
	if len(files) != 1 {
		return "", 0, false
	}
	return files[0], line, true
}
