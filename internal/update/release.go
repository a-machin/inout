package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Releases are files on a web page per release, as GitHub has them:
//
//	<url>/latest/download/checksums.txt     the newest release's
//	<url>/download/v0.1.1/<file>            a file of one release
//
// checksums.txt has a line for each file, as sha256sum writes it, and the
// programs' names have the release's tag in them, so that one file says which
// release is newest and what its files have to be. scripts/release writes them,
// and install.sh reads them too.
const (
	sumsFile  = "checksums.txt"
	notesFile = "notes.md"
)

// lookLimit is how long a small file may take, and downloadLimit the program.
// Variables so tests can shorten them.
var (
	lookLimit     = 30 * time.Second
	downloadLimit = 15 * time.Minute
)

// The most a file may be, so that a wrong answer can't fill the disk.
const (
	smallMax   = 1 << 20
	programMax = 300 << 20
)

// ErrNoRelease is there being no release at the address.
var ErrNoRelease = errors.New("there's no release of InOut yet")

var programRe = regexp.MustCompile(`^inout-(v\d+\.\d+\.\d+)-([a-z0-9]+)-([a-z0-9]+)\.gz$`)

// release is the newest one: its tag, and the checksum of each of its files.
type release struct {
	tag  string
	sums map[string]string
}

// program is the name of its file for a kind of computer.
func (r release) program(goos, goarch string) string {
	return "inout-" + r.tag + "-" + goos + "-" + goarch + ".gz"
}

// web asks for InOut's releases. It sends nothing of the user's or their
// computer's, and never leaves https for http.
var web = &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("it was sent from address to address")
	}
	if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
		return fmt.Errorf("it was sent on to %s, which isn't https", next.URL.Host)
	}
	return nil
}}

// get copies what's at url to w, as long as it's no more than most.
func get(ctx context.Context, url string, w io.Writer, most int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "inout")
	resp, err := web.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach InOut's releases: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNoRelease
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("couldn't get %s: %s", url, resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, most+1))
	if err != nil {
		return fmt.Errorf("the download of %s was cut off: %w", url, err)
	}
	if n > most {
		return fmt.Errorf("%s is too big to be one of InOut's", url)
	}
	return nil
}

func newest(ctx context.Context, url string) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	var b bytes.Buffer
	if err := get(ctx, url+"/latest/download/"+sumsFile, &b, smallMax); err != nil {
		return release{}, err
	}
	return readSums(b.String())
}

// readSums is the release checksums.txt is from. Its programs are all of one.
func readSums(text string) (release, error) {
	r := release{sums: map[string]string{}}
	for _, line := range strings.Split(text, "\n") {
		sum, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		name = strings.TrimPrefix(strings.TrimSpace(name), "*")
		if b, err := hex.DecodeString(sum); !ok || err != nil || len(b) != sha256.Size {
			continue
		}
		r.sums[name] = strings.ToLower(sum)
		if m := programRe.FindStringSubmatch(name); m != nil {
			if r.tag != "" && r.tag != m[1] {
				return release{}, fmt.Errorf("%s has files of both %s and %s", sumsFile, r.tag, m[1])
			}
			r.tag = m[1]
		}
	}
	if r.tag == "" {
		return release{}, fmt.Errorf("%s names no release", sumsFile)
	}
	return r, nil
}

// checked gets file name of r into w and checks it against the release's
// checksum. What w has is only to be used when there's no error.
func (r release) checked(ctx context.Context, url, name string, w io.Writer, most int64) error {
	want := r.sums[name]
	if want == "" {
		return fmt.Errorf("%s has no %s", r.tag, name)
	}
	h := sha256.New()
	if err := get(ctx, url+"/download/"+r.tag+"/"+name, io.MultiWriter(w, h), most); err != nil {
		if errors.Is(err, ErrNoRelease) {
			return fmt.Errorf("%s has no %s", r.tag, name)
		}
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s isn't what the release says it is (its checksum is wrong), so it wasn't used", name)
	}
	return nil
}

// download gets r's program for this kind of computer into a file in dir, and
// is where it is.
func (r release) download(ctx context.Context, url, goos, goarch, dir string, log io.Writer) (string, error) {
	name := r.program(goos, goarch)
	if r.sums[name] == "" {
		return "", fmt.Errorf("%s has no build for %s on %s", r.tag, goos, goarch)
	}
	ctx, cancel := context.WithTimeout(ctx, downloadLimit)
	defer cancel()
	fmt.Fprintf(log, "Downloading %s\n", name)
	packed, err := os.CreateTemp(dir, name+"-*")
	if err != nil {
		return "", err
	}
	defer packed.Close()
	if err := r.checked(ctx, url, name, packed, programMax); err != nil {
		return "", err
	}
	fmt.Fprintln(log, "Its checksum is the release's.")
	if _, err := packed.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	z, err := gzip.NewReader(packed)
	if err != nil {
		return "", err
	}
	out, err := os.OpenFile(dir+"/inout", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(z, programMax+1))
	if err == nil && n > programMax {
		err = fmt.Errorf("%s is too big to be InOut", name)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return out.Name(), err
}

// Notes is what release tag says is new, "" when it can't be had.
func Notes(ctx context.Context, url, tag string) string {
	r, err := newest(ctx, url)
	if err != nil || r.tag != tag {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	var b bytes.Buffer
	if r.checked(ctx, url, notesFile, &b, smallMax) != nil {
		return ""
	}
	return b.String()
}

// Page is the web page of release tag.
func Page(url, tag string) string { return url + "/tag/" + tag }
