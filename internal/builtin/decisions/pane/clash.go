package pane

import (
	"path/filepath"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

// repoHash is the end store.RepoKey puts on a repository's folder name.
var repoHash = onuse.Pattern(`-[0-9a-f]{8}$`)

// listID is how a list names d: its id, after its repository's name when
// another repository in the list has the same id.
func (d Decision) listID() string {
	if d.repo == "" {
		return d.ID
	}
	return d.repo + " " + d.ID
}

// nameClashes marks the decisions of s whose ids are shared by folders.
func nameClashes(s *Snapshot) {
	var all []*Decision
	each := func(ds []Decision) {
		for i := range ds {
			all = append(all, &ds[i])
		}
	}
	each(s.Decisions)
	for _, p := range s.Every {
		for _, t := range p.Tabs {
			each(t.Decisions)
		}
	}
	for i := range s.Calls {
		all = append(all, &s.Calls[i].Decision)
	}
	if o := s.Overlay; o != nil {
		for _, g := range o.Groups {
			each(g.Decisions)
		}
		for i := range o.Calls {
			all = append(all, &o.Calls[i].Decision)
		}
	}
	folders := map[string]string{}
	clash := map[string]bool{}
	for _, d := range all {
		if f, ok := folders[d.ID]; ok && f != d.Folder {
			clash[d.ID] = true
		}
		folders[d.ID] = d.Folder
	}
	for _, d := range all {
		d.repo = ""
		if clash[d.ID] {
			d.repo = repoHash().ReplaceAllString(filepath.Base(d.Folder), "")
		}
	}
}
