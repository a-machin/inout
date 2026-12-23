package said

import (
	"bufio"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

// big makes 500 conversations of about 1.5 GB between them, six of 48 MB and
// the rest much smaller, with about 2% of it said and the rest tool output, as
// in A's on 23 December 2026. SAID_BENCH_MB sets another size.
func big(b *testing.B) (x *Index, sessions []string, bytes int64) {
	b.Helper()
	mb := 1536
	if s := os.Getenv("SAID_BENCH_MB"); s != "" {
		var err error
		if mb, err = strconv.Atoi(s); err != nil {
			b.Fatal(err)
		}
	}
	const files, large = 500, 6
	largeSize := mb << 20 / 32
	smallSize := (mb<<20 - large*largeSize) / (files - large)
	dir, root := filepath.Join(b.TempDir(), "search"), b.TempDir()
	os.Mkdir(filepath.Join(root, "-work"), 0o700)
	rnd := rand.New(rand.NewPCG(1, 2))
	vocab := strings.Fields("the a session palette server window build test branch project change plan because review file looks right wrong name list open close carry on with that and then it should not wait for certificate index")
	say := func(n int) string {
		words := make([]string, n)
		for i := range words {
			words[i] = vocab[rnd.IntN(len(vocab))]
		}
		return strings.Join(words, " ")
	}
	tool := output(strings.Repeat("ok  \tgithub.com/x/y\t0.4s \"cached\"\n", 900))
	for i := range files {
		size := smallSize
		if i < large {
			size = largeSize
		}
		session := fmt.Sprintf("s%d", i)
		sessions = append(sessions, session)
		f, err := os.Create(filepath.Join(root, "-work", session+".jsonl"))
		if err != nil {
			b.Fatal(err)
		}
		w := bufio.NewWriter(f)
		for n := 0; n < size; {
			at := start.Add(time.Duration(n) * time.Millisecond)
			for _, l := range []string{user(at, say(20)), tool, reply(at, say(110)), tool} {
				w.WriteString(l)
				n += len(l)
			}
		}
		if i == files/2 {
			w.WriteString(reply(start, "The CloudFront certificate has to be in us-east-1."))
		}
		w.Flush()
		f.Close()
		bytes += int64(size)
	}
	return Open(dir, claude.NewReader(root)), sessions, bytes
}

// BenchmarkSaid is the first read of everything (without the rests), a read
// with nothing new, and a search of it all.
//
//	scripts/test -run '^$' -bench Said -benchtime 5x ./internal/said
func BenchmarkSaid(b *testing.B) {
	x, sessions, size := big(b)
	x.rest = 0
	update := func(b *testing.B) {
		if _, err := x.Update(context.Background(), sessions); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("first", func(b *testing.B) {
		b.SetBytes(size)
		b.ReportAllocs()
		for b.Loop() {
			os.RemoveAll(x.dir)
			x.loaded = false
			update(b)
		}
	})
	b.Run("nothing-new", func(b *testing.B) {
		for b.Loop() {
			update(b)
		}
	})
	about := map[string]string{}
	for _, s := range sessions {
		about[s] = "a session of a project"
	}
	for _, q := range []string{"CloudFront certificate", "certificate", "nowhere to be found"} {
		b.Run(q, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := x.Search(Words(q), about); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(x.st.Size)/(1<<20), "MB-of-text")
		})
	}
}
