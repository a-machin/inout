package projectfolder

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/work"
)

// Source is where a project is gathered from: InOut's state folder, and the
// decisions plugin's. Nothing in either is changed.
type Source struct {
	State     string // InOut's state folder
	Decisions string // the decisions plugin's folder, "" for none
	OS        string
	Version   string
	Now       time.Time
	// Branch is the branch the folder dir is on, and Remote the address of its
	// repo's origin, "" when git doesn't say.
	Branch, Remote func(dir string) string
	// MyNotes is to take the user's own notes about the project too.
	MyNotes bool
}

// Gathered is a project ready to be written, with what the user is told of it.
type Gathered struct {
	Folder
	ID string
	// HasMine is that the user has notes of their own that weren't asked for.
	HasMine bool
	// NoMine is that they were asked for, and there are none.
	NoMine bool
	// Unplaced is how many decisions were made in the project's repo by
	// sessions InOut no longer knows, so they may be this project's.
	Unplaced int
}

func (s Source) dir(id string) string { return filepath.Join(s.State, "projects", id) }

// find is the project called name, or with it as its id.
func (s Source) find(name string) (work.Project, error) {
	var all []work.Project
	data, err := os.ReadFile(filepath.Join(s.State, "work.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return work.Project{}, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &all); err != nil {
			return work.Project{}, fmt.Errorf("InOut's list of projects can't be read: %w", err)
		}
	}
	name = strings.TrimSpace(name)
	var named []work.Project
	for _, p := range all {
		if p.ID == name {
			return p, nil
		}
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			named = append(named, p)
		}
	}
	if open := slices.DeleteFunc(slices.Clone(named), func(p work.Project) bool { return p.Archived }); len(open) == 1 {
		return open[0], nil
	}
	switch len(named) {
	case 0:
		return work.Project{}, fmt.Errorf("there's no project called %q", name)
	case 1:
		return named[0], nil
	}
	var ids []string
	for _, p := range named {
		ids = append(ids, p.ID)
	}
	return work.Project{}, fmt.Errorf("there are %d projects called %q. Give one of these instead: %s", len(named), name, strings.Join(ids, ", "))
}

// checker takes passwords out of what's gathered, and keeps where they were.
type checker struct {
	left []Left
	said map[Left]bool // what's in left, as there can be very many
	seen sync.Map      // what was found in each text that's been looked at
}

type found struct {
	safe  string
	lines []int
}

func (c *checker) look(s string) found {
	if f, ok := c.seen.Load(s); ok {
		return f.(found)
	}
	safe, lines := setupfile.WithoutSecrets(s)
	c.seen.Store(s, found{safe, lines})
	return found{safe, lines}
}

// ahead looks at many texts at once, for text to have the answers: one at a
// time they take seconds in a big project.
func (c *checker) ahead(all []string) { atOnce(len(all), func(i int) { c.look(all[i]) }) }

const looksSecret = "it looked like it had a password, key or token in it"

// text is s without what looks like a password. where is what it's part of.
func (c *checker) text(where, s string) string {
	if s == "" {
		return ""
	}
	f := c.look(s)
	for _, n := range f.lines {
		at := where
		if strings.Contains(s, "\n") {
			at = fmt.Sprintf("%s, line %d", where, n)
		}
		c.add(Left{Where: at, Why: looksSecret, Secret: true})
	}
	return f.safe
}

func (c *checker) texts(where string, all []string) []string {
	var out []string
	for _, s := range all {
		out = append(out, c.text(where, s))
	}
	return out
}

func (c *checker) skip(where, why string) { c.add(Left{Where: where, Why: why}) }

func (c *checker) add(l Left) {
	if c.said[l] {
		return
	}
	if c.said == nil {
		c.said = map[Left]bool{}
	}
	c.said[l] = true
	c.left = append(c.left, l)
}

// all is the last look before anything's written: it goes through every string
// there is in v, a pointer, so that no field can be missed. What's been checked
// already comes out the same.
func (c *checker) all(where string, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			c.all(where, v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			c.all(where+", "+strings.ToLower(v.Type().Field(i).Name), v.Field(i))
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return // a setting, which is checked with its name
		}
		for i := range v.Len() {
			c.all(fmt.Sprintf("%s %d", where, i+1), v.Index(i))
		}
	case reflect.String:
		if safe := c.text(where, v.String()); safe != v.String() {
			v.SetString(safe)
		}
	}
}

// Gather is the project called name, all of it checked for passwords before
// any of it is given.
func (s Source) Gather(name string) (Gathered, error) {
	p, err := s.find(name)
	if err != nil {
		return Gathered{}, err
	}
	g := Gathered{ID: p.ID}
	c := &checker{}
	// The id is made from the first name it had, which may have had a key in it.
	name, lines := setupfile.WithoutSecrets(p.Name)
	if g.ID = work.Slug(name); g.ID == "" || len(lines) > 0 {
		g.ID = "inout"
	}
	dir, err := filepath.EvalSymlinks(s.dir(p.ID)) // the user may keep it somewhere else
	if err != nil {
		return g, fmt.Errorf("%s's folder can't be opened", name)
	}
	g.About = About{InoutProject: Version, From: From{OS: s.OS, InOut: s.Version, Saved: s.Now.Format("2006-01-02")},
		Name: c.text("the project's name", p.Name), Ticket: c.text("the project's ticket", p.Ticket), Created: p.Created, Archived: p.Archived}
	g.About.Settings = s.settings(c, dir)
	if g.Posts, err = s.posts(c, dir); err != nil {
		return g, err
	}
	if g.Cards, err = s.cards(c, dir); err != nil {
		return g, err
	}
	notes, err := readText(filepath.Join(dir, "notes.md"))
	if err == nil {
		g.Notes = c.text("notes.md", notes)
		err = readable(g.Notes)
	}
	if err != nil {
		g.Notes = ""
		c.skip("the project's notes", err.Error())
	}
	mine, err := readText(MyNotes(s.State, p.ID))
	switch {
	case !s.MyNotes:
		g.HasMine = err != nil || strings.TrimSpace(mine) != ""
	case err != nil:
		return g, fmt.Errorf("your own notes: %w", err)
	default:
		g.Mine = c.text("my-notes.md", mine)
		if err := readable(g.Mine); err != nil {
			return g, fmt.Errorf("your own notes: %w", err)
		}
		g.NoMine = strings.TrimSpace(mine) == ""
	}
	known, err := s.sessions(p.ID)
	if err != nil {
		return g, err
	}
	repo := cmp.Or(p.Repo, p.Home, p.LastRepo, known.repo())
	if repo != "" {
		g.About.Repo = &Repo{Name: c.text("the repo's name", filepath.Base(repo)), Remote: c.text("the repo's address", plainRemote(s.Remote(repo)))}
	}
	s.gatherSessions(c, &g, known, repo)
	if g.Files, err = s.files(c, dir); err != nil {
		return g, err
	}
	c.all("data/", reflect.ValueOf(&g.Folder).Elem())
	g.About.LeftOut = c.left
	c.all("what was left out", reflect.ValueOf(&g.About.LeftOut).Elem())
	return g, nil
}

// Keeps is every folder InOut and the decisions pane keep things in, with config,
// where its settings are: those, and whatever in one of them is a link to a folder
// somewhere else, such as a project's own.
func (s Source) Keeps(config string) []string {
	out := []string{s.State, config}
	if s.Decisions != "" {
		out = append(out, s.Decisions)
	}
	for _, in := range append(slices.Clone(out), filepath.Join(s.State, "projects")) {
		all, _ := os.ReadDir(in)
		for _, d := range all {
			if d.Type()&fs.ModeSymlink != 0 || in == s.State && d.Name() == "projects" {
				out = append(out, filepath.Join(in, d.Name()))
			}
		}
	}
	return out
}

// MyNotes is the user's own notes about project id, which aren't in its folder.
func MyNotes(state, id string) string {
	if id == "top" {
		id = "top_" // as the notes tab has it: top.md is the top level's
	}
	return filepath.Join(state, "notes", id+".md")
}

// readText is the text of the file at path, "" when there's none.
func readText(path string) (string, error) {
	data, err := readFile(path, maxFile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.ToValidUTF8(string(data), "\ufffd"), err
}

// readFile is the ordinary file at path, when it's no more than most bytes. A
// link isn't followed, as what it goes to may not be the project's, and a pipe
// isn't waited for. Why it can't be read has no path in it: it goes in the folder.
func readFile(path string, most int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, errors.New("it's a link to somewhere else")
	}
	var data []byte
	if err == nil {
		defer f.Close()
		var fi fs.FileInfo
		if fi, err = f.Stat(); err == nil && !fi.Mode().IsRegular() {
			return nil, errors.New("it isn't an ordinary file")
		}
	}
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(f, most+1))
	}
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		err = fmt.Errorf("it can't be read: %w", pe.Err)
	}
	if int64(len(data)) > most {
		return nil, fmt.Errorf("it's over %d MB", most>>20)
	}
	return data, err
}

func (s Source) settings(c *checker, dir string) map[string]json.RawMessage {
	path := filepath.Join(dir, "settings.json")
	if _, err := readFile(path, maxFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.skip("the project's own settings", err.Error())
		return nil
	}
	own, err := settings.ReadProject("", path)
	if err != nil {
		c.skip("the project's own settings", "its settings.json can't be read")
		return nil
	}
	out := map[string]json.RawMessage{}
	for _, v := range own.Values {
		if v.Project == nil {
			continue
		}
		raw, err := json.Marshal(v.Project)
		if err != nil {
			continue
		}
		if setupfile.LooksSecret(v.Name, raw) || c.text("the setting "+v.Name, plain(v.Project)) != plain(v.Project) {
			c.add(Left{Where: "the setting " + v.Name, Why: looksSecret, Secret: true})
			continue
		}
		out[v.Name] = raw
	}
	for _, p := range own.Problems {
		c.skip("the setting "+c.text("a setting's name", p.Key), "it isn't one a project can have, or its value won't do")
	}
	return out
}

func plain(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func (s Source) posts(c *checker, dir string) ([]work.Post, error) {
	data, err := readFile(filepath.Join(dir, "forum.jsonl"), maxData)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the forum: %w", err)
	}
	if i := bytes.LastIndexByte(data, '\n'); i < len(data)-1 && !json.Valid(data[i+1:]) {
		data = data[:i+1] // one being written now
	}
	var all []work.Post
	var texts []string
	bad, used := 0, map[string]bool{}
	in := bufio.NewScanner(bytes.NewReader(data))
	in.Buffer(nil, maxData)
	for in.Scan() {
		if len(bytes.TrimSpace(in.Bytes())) == 0 {
			continue
		}
		var p work.Post
		if json.Unmarshal(in.Bytes(), &p) != nil || !postID.MatchString(p.ID) || used[p.ID] {
			bad++
			continue
		}
		used[p.ID] = true
		all, texts = append(all, p), append(texts, p.Text, p.Summary)
	}
	if err := in.Err(); err != nil {
		return nil, fmt.Errorf("the forum: %w", err)
	}
	c.ahead(texts)
	var out []work.Post
	safe := map[string]work.Post{}
	for _, p := range all {
		where := "forum.md, post " + p.ID
		// Which tab it was says nothing anywhere else.
		p.Later = slices.DeleteFunc(slices.Clone(p.Later), func(name string) bool { return slices.Contains(p.Tabs, name) })
		if len(p.Later) == 0 {
			p.Later = nil
		}
		p.Tabs, p.From.Tab, p.From.HomeID = nil, "", ""
		p.From.Key, p.From.Title, p.From.Home = c.text(where, p.From.Key), c.text(where, p.From.Title), c.text(where, p.From.Home)
		p.Text, p.Summary = c.text(where, p.Text), c.text(where+"'s summary", p.Summary)
		if p.Wrong = c.text(where, p.Wrong); p.Wrong != "" {
			// It quotes the post it corrects, maybe a password without the words
			// before it that gave it away there. So it's kept only when it's in
			// that post as it's written out, not when that was left out either.
			// What was compared is what's kept: without what doesn't show, which could
			// have been anything.
			if fixed, err := p.Correcting(safe[p.Corrects], p.Wrong); err == nil && fixed.Wrong != "" {
				p.Wrong = fixed.Wrong
			} else {
				p.Wrong = "[redacted]"
				c.add(Left{Where: where + ", the words it corrects", Why: "it could be a password, as they aren't in the post it corrects", Secret: true})
			}
		}
		safe[p.ID] = p
		p.Affects, p.Later = c.texts(where, p.Affects), c.texts(where, p.Later)
		out = append(out, p)
	}
	if bad > 0 {
		c.skip(count(bad, "forum post"), "not as InOut writes one, or a second with the same id")
	}
	return out, nil
}

func (s Source) cards(c *checker, dir string) ([]board.Card, error) {
	data, err := readFile(filepath.Join(dir, "board.json"), maxData)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(data) == 0 {
		return nil, nil
	}
	var f boardFile
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		return nil, fmt.Errorf("the board: %w", err)
	}
	var out []board.Card
	bad, used := 0, map[string]bool{}
	for _, card := range f.Cards {
		if !cardID.MatchString(card.ID) || !slices.Contains(board.Columns, card.Column) || used[card.ID] {
			bad++
			continue
		}
		used[card.ID] = true
		where := "board.md, card " + card.ID
		card.Waiting, card.By.Tab = false, ""
		card.Title, card.Notes = c.text(where, card.Title), c.text(where+"'s notes", card.Notes)
		card.By.Key, card.By.Title = c.text(where, card.By.Key), c.text(where, card.By.Title)
		card.On, card.Was = c.text(where, card.On), c.text(where, card.Was)
		out = append(out, card)
	}
	if bad > 0 {
		c.skip(count(bad, "card"), "not as InOut writes one, or a second with the same id")
	}
	return out, nil
}

// boardFile is board.json, without the cards that were deleted.
type boardFile struct {
	Cards []board.Card `json:"cards"`
}

// notTheProjects are folders of packages and the like, never read.
var notTheProjects = []string{"node_modules", "venv", "__pycache__", "site-packages", "vendor"}

// files is the project's other markdown. What else is there is counted by its
// folder.
func (s Source) files(c *checker, dir string) ([]File, error) {
	var out []File
	var texts []string
	other := map[string]int{}
	total := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // gone since its folder was listed
			}
			if path == dir {
				return err
			}
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if err != nil {
			c.skip(c.text("a folder's name", rel)+"/", "it can't be opened")
			return fs.SkipDir
		}
		if rel == "." {
			return nil
		}
		top, _, in := strings.Cut(rel, "/")
		if !in {
			top = ""
		}
		if d.IsDir() {
			_, env := os.Stat(filepath.Join(path, "pyvenv.cfg"))
			if strings.HasPrefix(d.Name(), ".") || slices.Contains(notTheProjects, d.Name()) || env == nil {
				c.skip(c.text("a folder's name", rel)+"/", "it's hidden, or has packages in it")
				return fs.SkipDir
			}
			if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
				c.skip(c.text("a folder's name", rel)+"/", "it's a git repo of its own")
				return fs.SkipDir
			}
			return nil
		}
		if s.inOuts(dir, rel, d) {
			return nil
		}
		if rel == "commands.json" {
			c.skip("its saved commands", "they're only kept in InOut")
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			c.skip(c.text("a file's name", rel), "it's a link to somewhere else")
			return nil
		}
		if !strings.EqualFold(filepath.Ext(rel), ".md") || strings.HasPrefix(d.Name(), ".") {
			other[top]++
			return nil
		}
		if name, lines := setupfile.WithoutSecrets(rel); name != rel || len(lines) > 0 {
			c.add(Left{Where: "a file's name", Why: looksSecret, Secret: true})
			return nil
		}
		text, err := readText(path)
		switch {
		case err != nil:
			c.skip("files/"+rel, err.Error())
			return nil
		case len(out) == maxFiles || total+len(text) > maxInAll:
			c.skip("files/"+rel, "there are too many files, or too much in them")
			return nil
		}
		total += len(text)
		out, texts = append(out, File{rel, text}), append(texts, text)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the project's files: %w", err)
	}
	c.ahead(texts)
	kept := out[:0]
	for _, f := range out {
		f.Text = c.text("files/"+f.Path, f.Text)
		if err := readable(f.Text); err != nil {
			c.skip("files/"+f.Path, err.Error())
			continue
		}
		kept = append(kept, f)
	}
	out = kept
	var tops []string
	for top := range other {
		tops = append(tops, top)
	}
	slices.Sort(tops)
	for _, top := range tops {
		where := count(other[top], "file")
		if top != "" {
			where += " in " + c.text("a folder's name", top) + "/"
		}
		c.skip(where, "only markdown is written out, and nothing hidden")
	}
	return out, nil
}

// inOutsOwn are the files InOut keeps in a project's folder. What's in the first
// four goes in the folder in other ways.
var inOutsOwn = []string{"forum.jsonl", "board.json", "settings.json", "notes.md", "delivered.json", "servers.json"}

// inOuts is whether d, at rel in dir, is one of those. A disk may take capitals
// and small letters for the same, so it's the file that's compared.
func (s Source) inOuts(dir, rel string, d fs.DirEntry) bool {
	return slices.ContainsFunc(inOutsOwn, func(name string) bool {
		if rel == name || rel == name+".tmp" {
			return true
		}
		if !strings.EqualFold(rel, name) {
			return false
		}
		a, err := os.Lstat(filepath.Join(dir, name))
		b, berr := d.Info()
		return err == nil && berr == nil && os.SameFile(a, b)
	})
}

// plainRemote is a repo's address without who signs in to it, "" for one that's
// a folder on this computer.
func plainRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if !strings.Contains(remote, "://") {
		host, _, ok := strings.Cut(remote, ":")
		if !ok || host == "" || strings.Contains(host, "/") {
			return "" // a path
		}
		return remote // git@host:path
	}
	u, err := url.Parse(remote)
	if err != nil || u.Scheme == "file" {
		return ""
	}
	if u.Scheme == "ssh" && u.User != nil {
		u.User = url.User(u.User.Username())
	} else {
		u.User = nil
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// atOnce does do for 0 to n-1, 32 at a time. Opening a file can take 2ms where
// something checks each, and there can be thousands.
func atOnce(n int, do func(i int)) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(32, n) {
		wg.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// readable is why text won't do as a file to read.
func readable(text string) error {
	switch {
	case len(text) > maxFile:
		return errors.New("it's over 1 MB")
	case !validText(text):
		return errors.New("it isn't text")
	}
	return nil
}

func validText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

var (
	postID = regexp.MustCompile(`^p[1-9][0-9]*$`)
	cardID = regexp.MustCompile(`^b[1-9][0-9]*$`)
)
