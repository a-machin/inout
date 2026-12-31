package pane

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
)

// Each panel program edits the same <id>.draft.json beside the decision, with
// its pasted images in <id>.draft-images.
// Keep the reason with the option it explains. Option zero is free text.
func reasonName(a Action) string {
	n := a.Option
	if a.Do == "text" {
		n = 0
	}
	return "reason:" + strconv.Itoa(n)
}

func decisionBoxKey(d Decision, b answerBox) string {
	switch b.kind {
	case "condition":
		return conditionField(b.option) + ":" + pendingKey(d.Folder, d.ID)
	case "withdraw":
		return "withdraw:" + pendingKey(d.Folder, d.ID)
	case "overrule":
		return overruleKey(d)
	case "reason":
		if b.pending != nil {
			return reasonName(*b.pending) + ":" + pendingKey(d.Folder, d.ID)
		}
		return reasonKey(d)
	}
	return answerKey(d)
}

// The part before the absolute folder is the field name. It can itself
// contain a colon, e.g. condition:2.
func draftFile(key string) (path, kind string, ok bool) {
	kind, rest, found := strings.Cut(key, ":/")
	i := strings.LastIndex(rest, "/")
	if !found || i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return filepath.Join("/"+rest[:i], rest[i+1:]+".draft.json"), kind, true
}

func readDrafts(path string) (map[string]string, bool) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// No file after a send means clear the cached copy too. If the
		// store itself is unavailable, leave local typing alone.
		_, err = os.Stat(filepath.Dir(path))
		return map[string]string{}, err == nil
	}
	var fields map[string]string
	ok := err == nil && json.Unmarshal(b, &fields) == nil && fields != nil
	return fields, ok
}

// imagesPrefix starts the key that lists a field's pasted images, beside the
// field's own. The list is JSON in a string, so the file is still text by name
// for a program from before images were kept.
const imagesPrefix = "images:"

// draftImage is one image of a field, in the order of its [Image #N]. File is
// the draft's own copy, in <id>.draft-images. Name is the image in the plugin's
// images folder, which the box and what is sent go by, as the draft's copy goes
// with the draft.
type draftImage struct {
	File string `json:"file"`
	Name string `json:"name"`
}

func imagesDir(path string) string { return strings.TrimSuffix(path, ".json") + "-images" }

// imageList is a field's images and the text they were listed for. A program
// from before images were kept changes only the text, and may show another
// image as the same [Image #N], so a list for other text counts for nothing.
type imageList struct {
	Text   string       `json:"text"`
	Images []draftImage `json:"images"`
}

func listedImages(fields map[string]string, name string) []draftImage {
	var list imageList
	json.Unmarshal([]byte(fields[imagesPrefix+name]), &list)
	if list.Text != fields[name] {
		return nil
	}
	return list.Images
}

// dropStale takes out the lists whose text has gone, and says if there were any.
func dropStale(fields map[string]string) bool {
	n := len(fields)
	maps.DeleteFunc(fields, func(k, _ string) bool {
		of, isImages := strings.CutPrefix(k, imagesPrefix)
		return isImages && fields[of] == ""
	})
	return len(fields) < n
}

// readDraft is the text of each field in the draft at path and the images each
// shows, put back in the images folder under data if they have gone from it.
func readDraft(path, data string) (texts map[string]string, pics map[string][]string, ok bool) {
	fields, ok := readDrafts(path)
	if !ok {
		return nil, nil, false
	}
	if dropStale(fields) {
		// Left as they are, the row would say "draft" with nothing typed.
		changeDraft(path, func(f map[string]string) { dropStale(f) })
	}
	texts, pics = map[string]string{}, map[string][]string{}
	for name, text := range fields {
		if strings.HasPrefix(name, imagesPrefix) {
			continue
		}
		texts[name] = text
		for _, p := range listedImages(fields, name) {
			at := ""
			if p.Name != "" {
				at = images.Restore(data, p.Name, filepath.Join(imagesDir(path), filepath.Base(p.File)))
			}
			pics[name] = append(pics[name], at)
		}
	}
	return texts, pics, true
}

// copyImages puts the draft's own copy of each of a field's images in dir, and
// lists them. had is the list before, whose copies are already there.
func copyImages(dir, name string, pics []string, had []draftImage) []draftImage {
	var list []draftImage
	for i, p := range pics {
		if p == "" { // a label with no image of its own
			list = append(list, draftImage{})
			continue
		}
		img := draftImage{File: strings.ReplaceAll(name, ":", "-") + "-" + strconv.Itoa(i+1) + strings.ToLower(filepath.Ext(p)), Name: filepath.Base(p)}
		to := filepath.Join(dir, img.File)
		_, err := os.Stat(to)
		if err != nil || i >= len(had) || had[i] != img {
			if err = os.MkdirAll(dir, 0o700); err == nil {
				err = images.Copy(to, p)
			}
			if err != nil {
				img.File = "" // it lasts as long as the images folder keeps it
			}
		}
		list = append(list, img)
	}
	return list
}

// writeDraft merges a single field and its images, and says whether the draft
// now has them. Images are copied before the draft lists them and deleted after
// it stops, so it never lists one that isn't there. No text is no images.
func writeDraft(key, text string, pics []string) bool {
	path, name, ok := draftFile(key)
	if !ok {
		return true // a box with no draft on disk
	}
	return changeDraft(path, func(fields map[string]string) {
		had := listedImages(fields, name)
		delete(fields, name)
		delete(fields, imagesPrefix+name)
		if text != "" {
			fields[name] = text
			if list := copyImages(imagesDir(path), name, pics, had); len(list) > 0 {
				b, _ := json.Marshal(imageList{text, list})
				fields[imagesPrefix+name] = string(b)
			}
		}
		dropStale(fields)
	})
}

// KeepWords saves what the user typed in an answer taken back as the decision's draft,
// for every view's boxes. Something typed there since is left alone.
func KeepWords(folder, id, text, reason string, option int) {
	changeDraft(filepath.Join(folder, id+".draft.json"), func(fields map[string]string) {
		for name, words := range wordFields(text, reason, option) {
			if words != "" && isBlank(fields[name]) {
				fields[name] = words
			}
		}
	})
}

// DropWords takes out what KeepWords saved. Words changed since are left alone.
func DropWords(folder, id, text, reason string, option int) {
	changeDraft(filepath.Join(folder, id+".draft.json"), func(fields map[string]string) {
		for name, words := range wordFields(text, reason, option) {
			if fields[name] == words {
				delete(fields, name)
			}
		}
		dropStale(fields)
	})
}

func wordFields(text, reason string, option int) map[string]string {
	return map[string]string{"answer": text, reasonName(Action{Option: option}): reason}
}

// changeDraft changes the draft at path under the store's per-folder lock, and
// says whether it is now as change left it. Atomic replacement keeps the other
// process from reading a half-written draft.
func changeDraft(path string, change func(fields map[string]string)) bool {
	dir := filepath.Dir(path)
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		return false
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	fields, ok := readDrafts(path)
	if !ok {
		return false
	}
	was := maps.Clone(fields)
	change(fields)
	if maps.Equal(fields, was) {
		return true
	}
	if !saveDraft(path, fields) {
		return false
	}
	keepImages(imagesDir(path), fields)
	return true
}

// saveDraft is whether fields are now what the draft at path holds. With none
// there is no file.
func saveDraft(path string, fields map[string]string) bool {
	if len(fields) == 0 {
		err := os.Remove(path)
		return err == nil || os.IsNotExist(err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".draft-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(fields)
	return f.Close() == nil && err == nil && os.Rename(f.Name(), path) == nil
}

// keepImages deletes the draft's copies that fields don't list, and the folder
// with the last.
func keepImages(dir string, fields map[string]string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	listed := map[string]bool{}
	for k := range fields {
		if of, isImages := strings.CutPrefix(k, imagesPrefix); isImages {
			for _, p := range listedImages(fields, of) {
				listed[p.File] = true
			}
		}
	}
	for _, e := range entries {
		if !listed[e.Name()] {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	os.Remove(dir) // only when empty
}

// sameImages is whether a box holding have needs nothing from a draft listing
// pics. One listing none may be from before images were kept.
func sameImages(have, pics []string) bool { return len(pics) == 0 || slices.Equal(have, pics) }

// draftBox is a box holding a draft and its images.
func draftBox(d Decision, key, text string, pics []string) field {
	f := newBox(key, text)
	if isEdit(d) && (key == "answer" || key == answerKey(d)) {
		f = editBox(d, text)
	}
	f.images = pics
	return f
}

// Re-read when returning from the other program. Preserve the cursor in an
// unchanged box.
func (m Model) loadDecisionDrafts(d Decision) Model {
	path, _, ok := draftFile(answerKey(d))
	if !ok {
		return m
	}
	texts, pics, ok := readDraft(path, m.data)
	if !ok {
		return m
	}
	for key := range m.drafts {
		if p, name, ok := draftFile(key); ok && p == path && texts[name] == "" && !m.unsaved[key] {
			delete(m.drafts, key)
			delete(m.boxes, key)
		}
	}
	for name, text := range texts {
		key := name + ":" + pendingKey(d.Folder, d.ID)
		if m.unsaved[key] || text == m.drafts[key] && sameImages(m.boxes[key].images, pics[name]) {
			continue
		}
		m.drafts[key] = text
		delete(m.boxes, key)
		if len(pics[name]) > 0 {
			if m.boxes == nil {
				m.boxes = map[string]field{}
			}
			m.boxes[key] = draftBox(d, key, text, pics[name])
		}
	}
	return m
}

func (m Model) loadDrafts() Model {
	for _, d := range m.snap.Decisions {
		if isWaiting(d) || d.State == "ready" {
			m = m.loadDecisionDrafts(d)
		}
	}
	return m
}

// A parked panel can be older than an edit in the strip. Restore the
// current text on opening and on focus, even with a box still open.
func (m OverlayModel) loadPanelDrafts() OverlayModel {
	if m.panel == nil {
		return m
	}
	v := *m.panel
	path, _, ok := draftFile("ask:" + pendingKey(v.Folder, v.ID))
	if !ok {
		return m
	}
	fields, pics, ok := readDraft(path, m.data)
	if !ok {
		return m
	}
	d, _, _ := m.panelDecision()
	boxes := map[string]field{}
	for name := range m.drafts {
		if m.unsaved[name+":"+pendingKey(v.Folder, v.ID)] {
			fields[name] = m.drafts[name]
			boxes[name] = m.openField(name)
		}
	}
	for name, f := range m.boxes {
		if f.draft() == fields[name] && sameImages(f.images, pics[name]) {
			boxes[name] = f
			fields[name] = f.draft()
		}
	}
	for name, text := range fields {
		if _, ok := boxes[name]; !ok {
			boxes[name] = draftBox(d, name, text, pics[name])
		}
	}
	m.drafts, m.boxes = fields, boxes
	if v.Box != "" {
		v.Draft = fields[fieldName(v)]
		m.panel = &v
	}
	return m
}

func (m Model) clearSentDraft(d Decision, act Action) Model {
	switch act.Do {
	case "condition":
		return m.dropField(conditionField(act.Option) + ":" + pendingKey(d.Folder, d.ID))
	case "text":
		return m.dropField(answerKey(d)).dropField(orderKey(d))
	}
	return m
}
