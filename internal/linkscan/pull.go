package linkscan

import (
	"net/url"
	"regexp"
	"strings"
)

// AskedPull is a pull request, or a merge request, to look for.
type AskedPull struct {
	// URL is its own page, "" when only its number was given.
	URL              string
	host, repo, numb string // host and repo "" when they weren't given
}

// pullURL is a pull request's page, without what comes after it (/files).
var pullURL = regexp.MustCompile(`https?://[A-Za-z0-9.:-]+/[A-Za-z0-9_.~/-]+/(?:pull|merge_requests)/[0-9]+`)

// pullNumber is a pull request typed as its number, "#51", with its repo in
// front or not. GitLab writes "!51". A word and a space in front is a sentence.
var pullNumber = regexp.MustCompile(`^(?:([\w.-]+(?:/[\w.-]+)+)\s*|([\w.-]+))?[#!](\d+)$`)

// AsksPull is the pull request that text is a link to, on whichever of its
// pages, or the number of.
func AsksPull(text string) (AskedPull, bool) {
	text = strings.TrimSpace(text)
	if host, repo, num, ok := pullOf(text); ok {
		return AskedPull{URL: pullURL.FindString(text), host: host, repo: repo, numb: num[1:]}, true
	}
	if m := pullNumber.FindStringSubmatch(text); m != nil {
		return AskedPull{repo: m[1] + m[2], numb: m[3]}, true
	}
	return AskedPull{}, false
}

func pullOf(rawURL string) (host, repo, num string, ok bool) {
	if strings.ContainsAny(rawURL, " \t\n") || !pullURL.MatchString(rawURL) {
		return "", "", "", false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", "", false
	}
	repo, num, ok = prParts(u)
	return u.Host, repo, num, ok
}

// In is what text calls the pull request, "example/shelf #51", where a link to
// it is anywhere in text; else "".
func (a AskedPull) In(text string) string {
	if !strings.Contains(text, "/"+a.numb) {
		return "" // most text, and quicker
	}
	for _, raw := range pullURL.FindAllString(text, -1) {
		host, repo, num, ok := pullOf(raw)
		if !ok || num[1:] != a.numb || a.host != "" && !strings.EqualFold(host, a.host) {
			continue
		}
		have, want := strings.ToLower(repo), strings.ToLower(a.repo)
		if want == "" || have == want || a.host == "" && strings.HasSuffix(have, "/"+want) {
			return repo + " " + num
		}
	}
	return ""
}

// LastPull is the last pull request linked to in text, "" for none.
func LastPull(text string) string {
	all := pullURL.FindAllString(text, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}
