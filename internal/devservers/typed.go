package devservers

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/shellcmd"
)

// Known is a server as a command somebody types is compared with it.
type Known struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	// Repo is the git folder its checkouts share, and Folder where it runs in
	// any of them. With no Repo, Folder is a full path.
	Repo   string `json:"repo,omitempty"`
	Folder string `json:"folder"`
	// Root is the only checkout it runs for, "" for one they share.
	Root string `json:"root,omitempty"`
	// Port is where it answers, 0 for none.
	Port int `json:"port,omitempty"`
	// Running is that it's up now. The others are here to be told apart from.
	Running bool `json:"running,omitempty"`
}

// Typed is the running server on list that command, typed in the folder dir,
// would start another copy of, with no Name for none, and the folder it would
// run in, which a cd in command can change. What it can't tell, it takes as
// something else.
func Typed(command, dir string, list []Known) (k Known, in string) {
	return copied(shellcmd.Runs(command, dir), list)
}

// TypedWords is Typed for a program started by its words.
func TypedWords(words []string, dir string, list []Known) (k Known, in string) {
	return copied(shellcmd.RunsWords(words, dir), list)
}

// OwnCopy is the variable a session sets to run a copy of its own all the same.
const OwnCopy = "INOUT_OWN_COPY"

func copied(runs []shellcmd.Run, list []Known) (k Known, in string) {
	for _, r := range runs {
		if slices.ContainsFunc(r.Set, func(set string) bool { return strings.HasPrefix(set, OwnCopy+"=") }) {
			return Known{}, "" // said of one, it's meant for the line
		}
	}
	for _, r := range runs {
		if k := which(r, list); k != nil && k.Running {
			return *k, r.Dir
		}
	}
	return Known{}, ""
}

// which is the server on list that r starts: the one with its very words, else
// the only one that's the same but for its port and host. A running one comes
// before the rest of its name.
func which(r shellcmd.Run, list []Known) *Known {
	if r.Dir == "" {
		return nil
	}
	var near []*Known
	for i := range list {
		k := &list[i]
		own := shellcmd.RunsWords(k.Command, r.Dir)
		if len(own) == 0 || own[0].Dir == "" || !sameProgram(own[0].Words[0], r.Words[0]) || !alike(own[0].Set, r.Set) {
			continue
		}
		its, typed := own[0].Words[1:], r.Words[1:]
		// A number by itself is a port only where the entry has its own so.
		bare := len(its) > 0 && k.Port != 0 && portOf(its[len(its)-1]) == strconv.Itoa(k.Port)
		if !slices.Equal(noPort(its, bare), noPort(typed, bare)) || !k.runsIn(r.Dir) {
			continue
		}
		if slices.Equal(its, typed) && slices.Equal(own[0].Set, r.Set) {
			// One not running with the very words may be the entry of one that is.
			if i := slices.IndexFunc(near, func(n *Known) bool { return n.Name == k.Name && n.Running }); i >= 0 && !k.Running {
				return near[i]
			}
			return k
		}
		near = append(near, k)
	}
	if len(near) == 0 || slices.ContainsFunc(near, func(k *Known) bool { return k.Name != near[0].Name }) {
		return nil
	}
	return near[0]
}

// runsIn is whether dir is where k runs, in whichever checkout.
func (k *Known) runsIn(dir string) bool {
	dir = sameplace.Real(dir)
	if k.Repo == "" {
		return dir == k.Folder
	}
	root, repo := sameplace.Find(dir)
	if repo != k.Repo || k.Root != "" && !sameFile(root, k.Root) {
		return false
	}
	in, err := filepath.Rel(root, dir)
	return err == nil && in == filepath.Clean(k.Folder)
}

func sameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return a == b || errX == nil && errY == nil && os.SameFile(x, y)
}

// sameProgram is whether a and b name one program: the same path, or a name
// and a full path to it.
func sameProgram(a, b string) bool {
	inFolder := func(p string) bool { return strings.Contains(p, "/") && !filepath.IsAbs(p) }
	if inFolder(a) || inFolder(b) {
		return inFolder(a) && inFolder(b) && filepath.Clean(a) == filepath.Clean(b)
	}
	return a == b || filepath.Base(a) == filepath.Base(b) && (!filepath.IsAbs(a) || !filepath.IsAbs(b))
}

// setsPlace are the variables that change only where a server answers, whether
// it opens a browser, or where its tools are found. One like DB_HOST is another
// service's, and so is a HOST that isn't an address of this computer's.
var setsPlace = []string{"PORT", "HOST", "HOSTNAME", "BROWSER", "PATH"}

// alike is whether a program with the variables typed is the server that has
// its: any other difference could make it another site.
func alike(its, typed []string) bool {
	within := func(a, b []string) bool {
		return !slices.ContainsFunc(a, func(set string) bool {
			name, value, _ := strings.Cut(set, "=")
			place := slices.Contains(setsPlace, name) && (!strings.HasPrefix(name, "HOST") || ownHost.MatchString(value))
			return set == shellcmd.Unknown || !place && !slices.Contains(b, set)
		})
	}
	return within(its, typed) && within(typed, its)
}

var (
	portOptions = []string{"--port", "-p"}
	// hostOptions count only with an address of this computer's, as they can
	// mean other things, or name what a program connects to.
	hostOptions = []string{"--host", "--hostname", "--bind", "--addr", "--address", "-H", "-b"}
	bareOptions = []string{"--", "--host", "--open", "--no-open", "--strictPort"}

	port    = regexp.MustCompile(`^(\d{2,5}|\$\{?\w*(?i:port)\w*\}?)$`)
	address = regexp.MustCompile(`^(localhost|\d+(\.\d+){3}|\[?::1?\]?)?(:\d{2,5})?$`)
	// ownHost is this computer in HOST, which can also name what is connected to.
	ownHost  = regexp.MustCompile(`^(localhost|127(\.\d+){3}|0\.0\.0\.0|\[?::1?\]?)?$`)
	barePort = regexp.MustCompile(`^((?:localhost|[\d.]+)?:)?(\d{4,5})$`)
)

// portOf is the port in word, a port by itself or after an address, or "".
func portOf(word string) string {
	if m := barePort.FindStringSubmatch(word); m != nil {
		return m[2]
	}
	return ""
}

// saysWhere is whether option with value says only where to answer.
func saysWhere(option, value string) bool {
	switch {
	case value == "" || strings.HasPrefix(value, "-"):
		return false
	case slices.Contains(portOptions, option):
		return port.MatchString(value)
	}
	return slices.Contains(hostOptions, option) && address.MatchString(value)
}

// noPort is args less what ends them by saying only where to answer. bare is
// that a port may be there by itself.
func noPort(args []string, bare bool) []string {
	for n := len(args); n > 0; n = len(args) {
		last := args[n-1]
		option, value, _ := strings.Cut(last, "=")
		switch {
		case n > 1 && saysWhere(args[n-2], last):
			args = args[:n-2]
		case slices.Contains(bareOptions, last), saysWhere(option, value), bare && portOf(last) != "":
			args = args[:n-1]
		default:
			return args
		}
	}
	return args
}
