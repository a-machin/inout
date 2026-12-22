package digest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// BenchmarkBuild digests about 1 GB of made-up transcripts, shaped like a
// busy week: 800 files, most of them subagents', a few of about 37 MB.
// DIGEST_BENCH_MB sets another size.
//
//	go test -bench Build -benchtime 3x -run '^$' ./internal/improve/digest
func BenchmarkBuild(b *testing.B) {
	mb := 1024
	if s := os.Getenv("DIGEST_BENCH_MB"); s != "" {
		var err error
		if mb, err = strconv.Atoi(s); err != nil {
			b.Fatal(err)
		}
	}
	root := b.TempDir()
	const files, large = 800, 6
	largeSize := mb << 20 * 37 / 1024
	smallSize := (mb<<20 - large*largeSize) / (files - large)
	output := strings.Repeat("ok  \tgithub.com/x/y\t0.4s \"cached\"\n", 300)
	total := 0
	for i := range files {
		size, parent := smallSize, ""
		if i < large {
			size = largeSize
		} else if i%7 != 0 {
			parent = fmt.Sprintf("s%d", i%large)
		}
		t := newTranscript(b, fmt.Sprintf("s%d", i), fmt.Sprintf("/work/project-%d", i%20))
		t.side = parent != ""
		t.at = week.Add(1)
		// One stretch of work, written again and again under new ids.
		turn := 0
		var body strings.Builder
		for body.Len() < size {
			t.lines = nil
			t.types(fmt.Sprintf("please look at the login page and fix problem %d in the list", turn)).says("Looking at it now.")
			for range 8 {
				t.bash("cd /work && make test").result(output, false).
					calls("Read", obj{"file_path": "/work/a.go"}).add(with(user([]obj{{"type": "tool_result", "tool_use_id": t.lastTool(), "content": output}}), "toolUseResult", obj{"stdout": output}))
			}
			t.calls("Edit", obj{}).result("<tool_use_error>File has not been read yet.</tool_use_error>", true).
				says("Done.").types("no, that's not what I asked for, do the other one")
			body.Write(t.data())
			turn++
		}
		total += body.Len()
		t.lines = []string{strings.TrimSuffix(body.String(), "\n")}
		t.save(root, parent)
	}
	writeFile(b, filepath.Join(root, "-work-project-0", "s0", "tool-results", "1.txt"), output)
	b.SetBytes(int64(total))
	b.ResetTimer()
	for b.Loop() {
		d, err := Build(b.Context(), options(root))
		if err != nil {
			b.Fatal(err)
		}
		if md := d.Markdown(); len(md) > maxBytes || d.messages == 0 {
			b.Fatalf("%d bytes, %d messages", len(md), d.messages)
		}
	}
}
