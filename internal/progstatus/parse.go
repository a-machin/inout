package progstatus

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The protocol's limits. A report past one is dropped whole.
const (
	// maxData is a 4096-byte sequence without the ESC ] before the data and
	// the ESC \ after it. A handler isn't told which terminator was used, so
	// with BEL, a byte shorter, the most is 4095.
	maxData = 4096 - 4

	maxKey       = 16
	maxApp       = 32
	maxID        = 128
	maxIDDepth   = 8
	maxMsgCoded  = 2732
	maxMsg       = 2048
	maxTitleCode = 256
	maxTitle     = 192
)

// clearState is the state value that removes records rather than being one.
const clearState State = "clear"

var (
	keyForm   = regexp.MustCompile(`^[a-z]+$`)
	valueForm = regexp.MustCompile(`^[A-Za-z0-9_.,+/=-]*$`)
	appForm   = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)
	idForm    = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}(/[A-Za-z0-9_.+-]{1,32})*$`)
)

func trim(s string) string { return strings.Trim(s, " \t\r\n\v\f") }

// parse reads a report's pairs. It isn't ok when the report is to be dropped.
// Every pair is checked, also one a later pair with its key replaces.
func parse(body string) (r Record, ok bool) {
	var kind Kind
	progress, hasProgress := 0, false
	for pair := range strings.SplitSeq(body, ":") {
		key, value, found := strings.Cut(pair, "=")
		key, value = trim(key), trim(value)
		if !found || !keyForm.MatchString(key) || !valueForm.MatchString(value) {
			continue
		}
		if len(key) > maxKey {
			return r, false
		}
		switch key {
		case "state":
			r.State = State(value)
		case "id":
			if len(value) > maxID || !idForm.MatchString(value) || strings.Count(value, "/") >= maxIDDepth {
				return r, false
			}
			r.ID = value
		case "kind":
			kind = Kind(value)
		case "progress":
			progress, hasProgress = percent(value)
		case "app":
			if len(value) > maxApp {
				return r, false
			}
			r.App = ""
			if appForm.MatchString(value) {
				r.App = value
			}
		case "title":
			if r.Title, ok = text(value, maxTitleCode, maxTitle); !ok {
				return r, false
			}
		case "msg":
			if r.Msg, ok = text(value, maxMsgCoded, maxMsg); !ok {
				return r, false
			}
		}
	}
	switch r.State {
	case Idle, Working, Blocked, Done, Error, clearState:
	default:
		return r, false
	}
	if r.State == Blocked && (kind == Permission || kind == Question || kind == Auth) {
		r.Kind = kind
	}
	if r.State == Blocked || r.State == Working {
		r.Progress, r.HasProgress = progress, hasProgress
	}
	return r, true
}

// percent reads a whole number from 0 to 100, in digits alone.
func percent(s string) (int, bool) {
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil || n > 100 {
		return 0, false
	}
	return int(n), true
}

// text decodes a title or msg: base64 of UTF-8, padded or not, with no
// control characters.
func text(s string, maxCoded, maxDecoded int) (string, bool) {
	if len(s) > maxCoded {
		return "", false
	}
	enc := base64.RawStdEncoding
	if strings.HasSuffix(s, "=") {
		enc = base64.StdEncoding
	}
	b, err := enc.DecodeString(s)
	if err != nil || len(b) > maxDecoded || !utf8.Valid(b) || strings.ContainsFunc(string(b), unicode.IsControl) {
		return "", false
	}
	return string(b), true
}
