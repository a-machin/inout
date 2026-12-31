package work

// Roots is, for each post, the index of the one its conversation began with:
// itself for one that answers nothing here. A post can only answer an earlier
// one, so nothing goes round in a circle.
func Roots(posts []Post) []int {
	at := make(map[string]int, len(posts))
	roots := make([]int, len(posts))
	for i, p := range posts {
		roots[i] = i
		if to, ok := at[p.ReplyTo]; ok && p.ReplyTo != "" {
			roots[i] = roots[to]
		}
		at[p.ID] = i
	}
	return roots
}

// Conversation is the posts in the same conversation as the one with id,
// oldest first, or none when there is no such post.
func Conversation(posts []Post, id string) []Post {
	roots := Roots(posts)
	for i, p := range posts {
		if p.ID != id {
			continue
		}
		var out []Post
		for j := range posts {
			if roots[j] == roots[i] {
				out = append(out, posts[j])
			}
		}
		return out
	}
	return nil
}

// ForumView is what the server answers a forum's tab: the posts after the
// newest it has, the id of the first that is new to A, "" for none, and once,
// that of a post the user went to in the window, to open.
type ForumView struct {
	Posts   []Post `json:"posts"`
	NewFrom string `json:"newFrom"`
	GoTo    string `json:"goTo,omitempty"`
	// Told is who read what each correction puts right, by the correction's id.
	Told map[string]Told `json:"told,omitempty"`
}

// Told is the open sessions that read a post before it was corrected: those
// told of the correction, those that haven't been yet, and those whose agent
// isn't given posts with its prompts, so that never are.
type Told struct {
	Told    []string `json:"told,omitempty"`
	Waiting []string `json:"waiting,omitempty"`
	Never   []string `json:"never,omitempty"`
}
