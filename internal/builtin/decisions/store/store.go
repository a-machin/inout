// Package store reads and writes decisions, a JSON file each. "The mod" here and
// in the other packages is the older decisions add-on for Claude Code, from
// before InOut had this plugin. It keeps the same files, so this writes them
// exactly as it does and the two share them. Fields this package doesn't know are kept
// and written back, because the mod has more fields than are listed here and
// adds more over time.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

// Extra holds the fields of a JSON object this package has no field for.
type Extra map[string]json.RawMessage

// Option is one way to settle a decision.
type Option struct {
	ID             int      `json:"id"`
	Label          string   `json:"label"`
	Changes        string   `json:"changes,omitempty"`
	Pros           []string `json:"pros,omitempty"`
	Cons           []string `json:"cons,omitempty"`
	NotChosen      string   `json:"notChosen,omitempty"`
	Why            string   `json:"why,omitempty"`
	WhyNot         string   `json:"whyNot,omitempty"`
	FromDiscussion bool     `json:"fromDiscussion,omitempty"`
	// Run is the one-line command or action the option will carry out.
	Run string `json:"run,omitempty"`

	Extra Extra `json:"-"`
}

// Source is a file path or a URL a decision rests on.
type Source struct {
	Label string `json:"label"`
	Path  string `json:"path"`

	Extra Extra `json:"-"`
}

// Answer is what the person chose or said.
type Answer struct {
	Option     *int   `json:"option,omitempty"`
	Text       string `json:"text,omitempty"`
	Condition  string `json:"condition,omitempty"`
	AnsweredAt string `json:"answeredAt"`
	// OverruleReason is why the person went against Claude's pick.
	OverruleReason string `json:"overruleReason,omitempty"`
	// Order is an order's items as the person left them, by the number Claude
	// gave each. Text says the same in words.
	Order []int `json:"order,omitempty"`
	// Says is a few words for a list on an edit or an order, whose Text is long:
	// "edited, 3 lines changed".
	Says string `json:"says,omitempty"`
	// Kept is what the person had typed or moved on an edit or an order when
	// they sent Claude's own instead, for u to bring back. Claude isn't shown it.
	Kept string `json:"kept,omitempty"`

	Extra Extra `json:"-"`
}

// InBrief is the answer's own words as a list shows them.
func (a *Answer) InBrief() string {
	if a.Says != "" {
		return a.Says
	}
	return a.Text
}

// ThreadEntry is one line of a decision's discussion.
type ThreadEntry struct {
	Who        string `json:"who"`
	Text       string `json:"text"`
	At         string `json:"at"`
	Revision   *int   `json:"revision,omitempty"`
	Via        string `json:"via,omitempty"`
	SeenByMain bool   `json:"seenByMain,omitempty"`

	Extra Extra `json:"-"`
}

// Revision is an earlier version of a decision. Before is the decision as it
// was (without its own revisions and thread), kept as the JSON the mod wrote.
type Revision struct {
	At      string          `json:"at"`
	Summary string          `json:"summary"`
	Before  json.RawMessage `json:"before"`

	Extra Extra `json:"-"`
}

// Recommendation is the option Claude would pick, and why.
type Recommendation struct {
	Option int    `json:"option"`
	Reason string `json:"reason"`

	Extra Extra `json:"-"`
}

// ReopenedBy is set when a decision this one depends on changed its answer.
type ReopenedBy struct {
	ID  string  `json:"id"`
	At  string  `json:"at"`
	Was *Answer `json:"was,omitempty"`

	Extra Extra `json:"-"`
}

// HeldFor says which tab and session a decision is being held for, what it
// was sent as (answer, question or overrule) and the claude/deliver entry
// carrying it.
type HeldFor struct {
	Tab      string `json:"tab"`
	Session  string `json:"session"`
	At       string `json:"at"`
	As       string `json:"as,omitempty"`
	Delivery string `json:"delivery,omitempty"`
	Titled   bool   `json:"titled,omitempty"` // the message gave its title, as older builds' didn't

	Extra Extra `json:"-"`
}

// Context is a copy of the decision's session record when it was added, so the
// decision still says what it was part of once the session is gone.
type Context struct {
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
	Now     string `json:"now,omitempty"`
	Step    string `json:"step,omitempty"`
}

// Outcome is something done as a result of the decision, with the commits and
// files it touched.
type Outcome struct {
	At      string   `json:"at"`
	Did     string   `json:"did"`
	Commits []string `json:"commits,omitempty"`
	Files   []string `json:"files,omitempty"`
}

// Decision is one decision file, d<number>.json.
type Decision struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
	Number  int    `json:"number"`
	Group   string `json:"group,omitempty"`
	Section string `json:"section"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	// Short is the title in a few words, for a tab.
	Short     string   `json:"short,omitempty"`
	Problem   string   `json:"problem,omitempty"`
	ProblemBy string   `json:"problemBy,omitempty"`
	Checked   string   `json:"checked,omitempty"`
	IfNothing string   `json:"ifNothing,omitempty"`
	ForWhom   string   `json:"forWhom,omitempty"`
	FollowsUp string   `json:"followsUp,omitempty"`
	Scenario  string   `json:"scenario"`
	Options   []Option `json:"options"`
	// Draft is the text an edit is about, and Items what an order puts in order.
	Draft          string          `json:"draft,omitempty"`
	Items          []string        `json:"items,omitempty"`
	Recommendation *Recommendation `json:"recommendation,omitempty"`
	Sources        []Source        `json:"sources"`
	DependsOn      []string        `json:"dependsOn"`
	Blocks         string          `json:"blocks,omitempty"`
	Supersedes     string          `json:"supersedes,omitempty"`
	SupersededBy   string          `json:"supersededBy,omitempty"`
	IsTask         bool            `json:"isTask,omitempty"`
	ReopenedBy     *ReopenedBy     `json:"reopenedBy,omitempty"`
	State          string          `json:"state"`
	ParkedReason   string          `json:"parkedReason,omitempty"`
	ParkedAt       string          `json:"parkedAt,omitempty"`
	Answer         *Answer         `json:"answer,omitempty"`
	// TakenBack is the answer the person last took back before it went, while
	// the decision waits for them again. It is no answer: Claude isn't shown it.
	TakenBack *Answer       `json:"takenBack,omitempty"`
	Thread    []ThreadEntry `json:"thread"`
	Revisions []Revision    `json:"revisions"`
	CreatedAt string        `json:"createdAt"`
	UpdatedAt string        `json:"updatedAt"`
	SentAt    string        `json:"sentAt,omitempty"`
	Session   string        `json:"session,omitempty"`
	MovedFrom string        `json:"movedFrom,omitempty"`
	// AddedAs is the section it was added to, which a check or an update can
	// change. "" on one from before this was kept.
	AddedAs string `json:"addedAs,omitempty"`
	// TakenAt is when it was settled as Claude's call, kept when the user overrules it.
	TakenAt string `json:"takenAt,omitempty"`

	// Fields the plugin adds. The mod ignores them (and keeps them, as it does
	// any field it doesn't know).

	// Impact is easy-to-undo, changes-outcome, hard-to-undo or leaves-machine.
	Impact  string `json:"impact,omitempty"`
	Project string `json:"project,omitempty"`
	// ProjectID is the InOut project it was added in, "" at the top level.
	// Project is its repository.
	ProjectID string `json:"projectId,omitempty"`
	// AskStep is the step a session asks for with this decision, 0 for any other.
	AskStep   int      `json:"askStep,omitempty"`
	Tab       string   `json:"tab,omitempty"`
	DecidedBy string   `json:"decidedBy,omitempty"`
	Step      *int     `json:"step,omitempty"`
	Overruled bool     `json:"overruled,omitempty"`
	AgreedAt  string   `json:"agreedAt,omitempty"`
	HeldFor   *HeldFor `json:"heldFor,omitempty"`
	ToldAt    string   `json:"toldAt,omitempty"`
	// ToldTo is the Claude session the pointer was handed to.
	ToldTo string `json:"toldTo,omitempty"`
	// Checking is set while a decision under the step is checked before
	// it is taken as Claude's call. Until then it waits for the user.
	Checking bool `json:"checking,omitempty"`
	// Clarity is "" (not checked yet or passed), "not-checked" (the check
	// couldn't run), "no-model" (InOut's token use was low, so none ran) or
	// "flagged" (the check passed it with a concern).
	Clarity string `json:"clarity,omitempty"`
	// ClarityReason is what the check said about a flagged decision.
	ClarityReason string `json:"clarityReason,omitempty"`
	// WithdrawnBy is "check", "person" or "claude": who withdrew it.
	WithdrawnBy string `json:"withdrawnBy,omitempty"`
	// WithdrawnReason is why it was withdrawn, as "<field>: <reason>" when the
	// check did it, "" when no reason was given.
	WithdrawnReason string `json:"withdrawnReason,omitempty"`
	// ImpactRaisedFrom is the impact Claude gave, when the check found it
	// higher.
	ImpactRaisedFrom string `json:"impactRaisedFrom,omitempty"`
	// ImpactChecked is the impact a check found to be right, "" when none has.
	// It is cleared when what the decision would do changes.
	ImpactChecked string `json:"impactChecked,omitempty"`
	// ImpactNoModel is that InOut's token use was low when the impact would have
	// been checked, so a call of Claude's waits for the person. Checking its
	// clarity afterwards doesn't change it.
	ImpactNoModel bool `json:"impactNoModel,omitempty"`
	// Waiting is "blocked" or "carrying-on" as Claude said, or empty when Claude
	// didn't say. What is blocked is in Blocks.
	Waiting  string    `json:"waiting,omitempty"`
	Context  *Context  `json:"context,omitempty"`
	Outcomes []Outcome `json:"outcomes,omitempty"`

	Extra Extra `json:"-"`
}

const (
	// StateClarityCheck is the state while the clarity check reads a new decision.
	StateClarityCheck = "clarity-check"
	// ClarityNotChecked is Clarity when the check couldn't run.
	ClarityNotChecked = "not-checked"
	// ClarityNoModel is Clarity when InOut's token use was low, so only the
	// plain rules checked it.
	ClarityNoModel = "no-model"
	// ClarityFlagged is Clarity when the check passed it with a concern.
	ClarityFlagged = "flagged"
	// WithdrawnByCheck is WithdrawnBy when the clarity check withdrew it.
	WithdrawnByCheck = "check"
	// WithdrawnByPerson is WithdrawnBy when the person marked it not needed.
	WithdrawnByPerson = "person"
	// WithdrawnByClaude is WithdrawnBy when the session that added it took it back.
	WithdrawnByClaude = "claude"
)

// The unknown-field handling is the same for every type above: UnmarshalJSON
// files what the struct has no field for under Extra, and MarshalJSON writes it
// back after the known fields.

func knownKeys(t reflect.Type) map[string]bool {
	keys := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		keys[strings.Split(tag, ",")[0]] = true
	}

	return keys
}

func extraOf(data []byte, t reflect.Type) (Extra, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	known := knownKeys(t)
	var extra Extra
	for k, v := range all {
		if !known[k] {
			if extra == nil {
				extra = Extra{}
			}
			extra[k] = v
		}
	}

	return extra, nil
}

func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func withExtra(plain any, extra Extra) ([]byte, error) {
	out, err := encode(plain)
	if err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out = out[:len(out)-1] // the closing brace
	for _, k := range keys {
		name, err := encode(k)
		if err != nil {
			return nil, err
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(out, name...)
		out = append(out, ':')
		out = append(out, extra[k]...)
	}

	return append(out, '}'), nil
}

type (
	plainOption         Option
	plainSource         Source
	plainAnswer         Answer
	plainThreadEntry    ThreadEntry
	plainRevision       Revision
	plainRecommendation Recommendation
	plainReopenedBy     ReopenedBy
	plainHeldFor        HeldFor
	plainDecision       Decision
)

func (v *Option) UnmarshalJSON(b []byte) (err error) {
	var p plainOption
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Option(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Option) MarshalJSON() ([]byte, error) { return withExtra(plainOption(v), v.Extra) }

func (v *Source) UnmarshalJSON(b []byte) (err error) {
	var p plainSource
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Source(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Source) MarshalJSON() ([]byte, error) { return withExtra(plainSource(v), v.Extra) }

func (v *Answer) UnmarshalJSON(b []byte) (err error) {
	var p plainAnswer
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Answer(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Answer) MarshalJSON() ([]byte, error) { return withExtra(plainAnswer(v), v.Extra) }

func (v *ThreadEntry) UnmarshalJSON(b []byte) (err error) {
	var p plainThreadEntry
	if err = json.Unmarshal(b, &p); err == nil {
		*v = ThreadEntry(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v ThreadEntry) MarshalJSON() ([]byte, error) { return withExtra(plainThreadEntry(v), v.Extra) }

func (v *Revision) UnmarshalJSON(b []byte) (err error) {
	var p plainRevision
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Revision(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Revision) MarshalJSON() ([]byte, error) { return withExtra(plainRevision(v), v.Extra) }

func (v *Recommendation) UnmarshalJSON(b []byte) (err error) {
	var p plainRecommendation
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Recommendation(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Recommendation) MarshalJSON() ([]byte, error) {
	return withExtra(plainRecommendation(v), v.Extra)
}

func (v *ReopenedBy) UnmarshalJSON(b []byte) (err error) {
	var p plainReopenedBy
	if err = json.Unmarshal(b, &p); err == nil {
		*v = ReopenedBy(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v ReopenedBy) MarshalJSON() ([]byte, error) { return withExtra(plainReopenedBy(v), v.Extra) }

func (v *HeldFor) UnmarshalJSON(b []byte) (err error) {
	var p plainHeldFor
	if err = json.Unmarshal(b, &p); err == nil {
		*v = HeldFor(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v HeldFor) MarshalJSON() ([]byte, error) { return withExtra(plainHeldFor(v), v.Extra) }

func (v *Decision) UnmarshalJSON(b []byte) (err error) {
	var p plainDecision
	if err = json.Unmarshal(b, &p); err == nil {
		*v = Decision(p)
		v.Extra, err = extraOf(b, reflect.TypeOf(*v))
	}
	return
}
func (v Decision) MarshalJSON() ([]byte, error) { return withExtra(plainDecision(v), v.Extra) }

var fileName = onuse.Pattern(`^d(\d+)\.json$`)
var idPattern = onuse.Pattern(`^d\d+$`)

// Store is one repository's folder of decisions.
type Store struct {
	dir string
	mu  sync.Mutex // adds in this process run one at a time
}

// Open returns the store for a folder, which needn't exist yet.
func Open(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// normalise gives the lists the mod always writes as [] rather than null.
func normalise(d *Decision) {
	if d.Options == nil {
		d.Options = []Option{}
	}
	if d.Sources == nil {
		d.Sources = []Source{}
	}
	if d.DependsOn == nil {
		d.DependsOn = []string{}
	}
	if d.Thread == nil {
		d.Thread = []ThreadEntry{}
	}
	if d.Revisions == nil {
		d.Revisions = []Revision{}
	}
}

func marshalFile(d *Decision) ([]byte, error) {
	normalise(d)
	compact, err := encode(d)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}

// Write replaces a decision's file, stamping updatedAt. It writes a temporary
// file in the same folder and renames it, so a reader never sees half a file.
func (s *Store) Write(d *Decision) error {
	if !idPattern().MatchString(d.ID) {
		return fmt.Errorf("not a decision id: %q", d.ID)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	d.UpdatedAt = now()
	data, err := marshalFile(d)
	if err != nil {
		return err
	}

	return s.replace(d.ID, data)
}

func (s *Store) replace(id string, data []byte) error {
	tmp, err := s.temp(id, data)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path(id)); err != nil {
		os.Remove(tmp)
		return err
	}

	return nil
}

// temp writes data to a new file in the folder, named so the mod's listing
// (d<number>.json only) ignores it, and returns its path.
func (s *Store) temp(id string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(s.dir, ".tmp-"+id+"-")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}

	return tmp.Name(), nil
}

// Add gives a new decision the next number (the highest in the folder plus
// one) and writes it. The whole file is written to a temporary one first and
// then linked to its final name, which fails if that name exists, so the
// number is claimed with the content already in place: no reader ever sees an
// empty file, even if this process dies part way, and another process adding
// at the same moment takes the next number instead.
func (s *Store) Add(d *Decision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	// A lock on the folder makes adders in the plugin (this process or another)
	// take turns, so they don't spend their five tries on each other. The mod
	// takes no lock, so a clash with it is still settled by the link below.
	lock, err := os.OpenFile(filepath.Join(s.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	number, err := nextNumberFn(s)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 5; attempt++ {
		d.Version = 1
		d.Number = number
		d.ID = "d" + strconv.Itoa(number)
		if d.State == "" {
			d.State = "open"
		}
		if d.Section == "" {
			d.Section = "needs-you"
		}
		d.CreatedAt = now()
		d.UpdatedAt = d.CreatedAt
		data, err := marshalFile(d)
		if err != nil {
			return err
		}
		tmp, err := s.temp(d.ID, data)
		if err != nil {
			return err
		}
		err = os.Link(tmp, s.path(d.ID))
		os.Remove(tmp)
		if errors.Is(err, os.ErrExist) {
			// Someone else took this number (the mod, which takes no lock):
			// look again for the next free one.
			if number, err = nextNumberFn(s); err != nil {
				return err
			}
			continue
		}

		return err
	}

	return errors.New("could not allocate a decision id after five tries")
}

// nextNumberFn is a variable so a test can make every number clash.
var nextNumberFn = (*Store).nextNumber

func (s *Store) nextNumber() (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	highest := 0
	for _, e := range entries {
		if m := fileName().FindStringSubmatch(e.Name()); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > highest {
				highest = n
			}
		}
	}

	return highest + 1, nil
}

// Read returns one decision by id ("d7").
func (s *Store) Read(id string) (*Decision, error) {
	if !idPattern().MatchString(id) {
		return nil, fmt.Errorf("not a decision id: %q", id)
	}

	return readFile(s.path(id))
}

func readFile(path string) (*Decision, error) {
	data, err := ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Decision
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	return &d, nil
}

// all reads every decision in the folder, oldest first, and counts the files
// that couldn't be read. A folder that isn't there is empty.
func (s *Store) all() ([]*Decision, int, error) {
	entries, err := ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var out []*Decision
	unreadable := 0
	for _, e := range entries {
		if !fileName().MatchString(e.Name()) {
			continue
		}
		d, err := readFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			unreadable++
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })

	return out, unreadable, nil
}

// ForSession returns the decisions one session added, oldest first, and how
// many files couldn't be read. Decisions with no session belong to nobody.
func (s *Store) ForSession(session string) ([]*Decision, int, error) {
	all, unreadable, err := s.all()
	if err != nil {
		return nil, 0, err
	}
	var out []*Decision
	for _, d := range all {
		if session != "" && d.Session == session {
			out = append(out, d)
		}
	}

	return out, unreadable, nil
}

// Folders is every repository's store folder beside this one, and this one, less
// the mod's scratch folders (tmp- and replay-), by name.
func (s *Store) Folders() []string {
	root := filepath.Dir(s.dir)
	entries, _ := os.ReadDir(root)
	out := []string{s.dir}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if e.IsDir() && dir != s.dir && !strings.HasPrefix(e.Name(), "tmp-") && !strings.HasPrefix(e.Name(), "replay-") {
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

// Shares is whether session has a decision numbered id in another repository as
// well as this one, so the number alone doesn't say which is meant. One that can't
// be read may be the session's.
func (s *Store) Shares(id, session string) bool {
	if session == "" {
		return false
	}
	for _, dir := range s.Folders() {
		if dir == s.dir {
			continue
		}
		d, err := Open(dir).Read(id)
		if err == nil && d.Session == session || err != nil && !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

// Located is a decision with the key of the repository folder it was found in.
type Located struct {
	Repo     string
	Decision *Decision
}

// Every returns every decision in every repository folder under
// ~/.claude/decisions, skipping the mod's scratch folders (tmp- and replay-),
// and how many files couldn't be read.
func Every(home string) ([]Located, int, error) {
	root := Root(home)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var out []Located
	unreadable := 0
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "tmp-") || strings.HasPrefix(name, "replay-") {
			continue
		}
		ds, bad, err := Open(filepath.Join(root, name)).all()
		if err != nil {
			return nil, 0, err
		}
		unreadable += bad
		for _, d := range ds {
			out = append(out, Located{Repo: name, Decision: d})
		}
	}

	return out, unreadable, nil
}

// CarryOver moves the decisions of a session that which says yes to (every one
// when it is nil), whatever their state, to a new session id, recording the old
// one in movedFrom, for /clear and for resuming a conversation. It returns the
// ids moved.
func CarryOver(st *Store, from, to string, which func(*Decision) bool) (moved []string, err error) {
	if from == "" || to == "" || from == to {
		return nil, nil
	}
	ds, _, err := st.ForSession(from)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if which != nil && !which(d) {
			continue
		}
		d.Session = to
		d.MovedFrom = from
		if err := st.Write(d); err != nil {
			return moved, err
		}
		moved = append(moved, d.ID)
	}
	carrySessionRecord(st.dir, from, to, len(moved) > 0)

	return moved, nil
}

// carrySessionRecord copies from's session record to to, unless to already
// has one. With moved, from having none still gives to one, as its
// continuedFrom says whose decisions to's are. A record that can't be read or
// written is left; the decisions have already moved.
func carrySessionRecord(dir, from, to string, moved bool) {
	if existing, err := ReadSession(dir, to); existing != nil || err != nil {
		return
	}
	r, err := ReadSession(dir, from)
	if err != nil || r == nil && !moved {
		return
	}
	if r == nil {
		r = &SessionRecord{Version: 1, UpdatedBy: "decisions"}
	}
	r.Session = to
	r.ContinuedFrom = from
	r.UpdatedAt = now()
	_ = WriteSession(dir, r)
}

// Dir is the folder the store keeps its decisions in.
func (s *Store) Dir() string { return s.dir }

// All returns every decision in the folder, whichever session added it,
// oldest first, and how many files couldn't be read.
func (s *Store) All() ([]*Decision, int, error) { return s.all() }
