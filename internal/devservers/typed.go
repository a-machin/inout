package devservers

import (
	"path/filepath"
	"regexp"
	"slices"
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
	// Running is that it's up now. The others are here to be told apart from.
	Running bool `json:"running,omitempty"`
}

// Typed is the name of the running server on list that command, typed in the
// folder dir, would start another copy of, or "". What it can't tell, it takes
// as something else.
func Typed(command, dir string, list []Known) string {
	return copied(shellcmd.Runs(command, dir), list)
}

// TypedWords is Typed for a program started by its words.
func TypedWords(words []string, dir string, list []Known) string {
	return copied(shellcmd.RunsWords(words, dir), list)
}

func copied(runs []shellcmd.Run, list []Known) string {
	for _, r := range runs {
		if k := which(r, list); k != nil && k.Running {
			return k.Name
		}
	}
	return ""
}

// which is the server on list that r starts: the one with its very words, else
// the only one that's the same but for its port and host.
func which(r shellcmd.Run, list []Known) *Known {
	if r.Dir == "" {
		return nil
	}
	var near []*Known
	for i := range list {
		k := &list[i]
		own := shellcmd.RunsWords(k.Command, r.Dir)
		if len(own) == 0 || !sameProgram(own[0].Words[0], r.Words[0]) || !alike(own[0].Set, r.Set) {
			continue
		}
		its, typed := own[0].Words[1:], r.Words[1:]
		if !slices.Equal(noPort(its), noPort(typed)) || !k.runsIn(r.Dir) {
			continue
		}
		if slices.Equal(its, typed) && slices.Equal(own[0].Set, r.Set) {
			return k
		}
		near = append(near, k)
	}
	if len(near) == 1 {
		return near[0]
	}
	return nil
}

// runsIn is whether dir is where k runs, in whichever checkout.
func (k *Known) runsIn(dir string) bool {
	dir = sameplace.Real(dir)
	if k.Repo == "" {
		return dir == k.Folder
	}
	root, repo := sameplace.Find(dir)
	if repo != k.Repo {
		return false
	}
	in, err := filepath.Rel(root, dir)
	return err == nil && in == filepath.Clean(k.Folder)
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

// setsPlace is a variable that changes only where a server answers, or whether
// it opens a browser.
var setsPlace = regexp.MustCompile(`^(\w*_)?(PORT|HOST|HOSTNAME|BROWSER)$`)

// alike is whether typed, the variables set for a program, leave it the server
// that has its: any other one could make it a different site.
func alike(its, typed []string) bool {
	for _, set := range typed {
		name, _, _ := strings.Cut(set, "=")
		if !setsPlace.MatchString(name) && !slices.Contains(its, set) {
			return false
		}
	}
	return true
}

var (
	placeOptions = []string{"--port", "-p", "--host", "-H", "--hostname", "--bind", "-b", "--addr", "--address"}
	bareOptions  = []string{"--", "--host", "--open", "--no-open", "--strictPort"}
	portWord     = regexp.MustCompile(`^([\w.\[\]:-]*:)?\d{4,5}$`)
)

// noPort is args less what ends them by saying only where to answer.
func noPort(args []string) []string {
	for n := len(args); n > 0; n = len(args) {
		last := args[n-1]
		option, _, valued := strings.Cut(last, "=")
		switch {
		case n > 1 && slices.Contains(placeOptions, args[n-2]) && !strings.HasPrefix(last, "-"):
			args = args[:n-2]
		case slices.Contains(bareOptions, last), portWord.MatchString(last), valued && slices.Contains(placeOptions, option):
			args = args[:n-1]
		default:
			return args
		}
	}
	return args
}
