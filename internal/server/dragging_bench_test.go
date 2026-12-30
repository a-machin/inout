package server

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/app"
)

// fullScreen draws its whole screen 30 times a second, and all of it again
// when it's given a size. Each row says the size, and how many it has been given.
const fullScreen = `use POSIX (); $|=1; my ($n,$w,$h,$i)=(0,80,24,0);
sub size { my $b="\0"x8; ioctl(STDOUT, $^O eq "darwin" ? 0x40087468 : 0x5413, $b); ($h,$w)=unpack("S2",$b); $n++ }
sub show { $i++; print "\e[H", join("\r\n", map { substr("$ARGV[0]word$i $ARGV[0]size ${w}x$h given $n times row $_ " x 12, 0, $w) } 1..$h) }
size(); $SIG{WINCH}=sub { size(); show() }; print "\e[?1049h";
while(1){ show(); select(undef,undef,undef,1/30) }`

// BenchmarkDraggingAnEdge drags the edge down the middle of four panes, three
// of them drawing their whole screen 30 times a second, a cell every 4 ms for
// 25 cells and back. sizes/s is how many each program is given a second, and
// settle-ms is from the last move to all of them drawn at the size it left.
// Run it with
//
//	go test ./internal/server -run '^$' -bench 'DraggingAnEdge$' -benchtime 10x -count 3
func BenchmarkDraggingAnEdge(b *testing.B) {
	w := typingWindow(b, scene{beside: 3, script: fullScreen})
	at := w.edgeAcross(b, 10)
	const cells = 25
	var settled []time.Duration
	var dragged time.Duration
	given := 0
	b.ResetTimer()
	drawings, drawn := w.model.count.Load(), w.model.spent.Load()
	for range b.N {
		for _, by := range []int{-1, 1} {
			before := w.sizes(b)
			start := time.Now()
			w.program.Send(tea.MouseClickMsg{X: at, Y: 10, Button: tea.MouseLeft})
			for range cells {
				time.Sleep(4 * time.Millisecond)
				at += by
				w.program.Send(tea.MouseMotionMsg{X: at, Y: 10, Button: tea.MouseLeft})
			}
			last := time.Now()
			dragged += last.Sub(start)
			for {
				now, moved := w.sizes(b), true
				for i := range now {
					moved = moved && now[i].width == before[i].width-by*cells*now[i].side
				}
				if moved {
					settled = append(settled, time.Since(last))
					for i := range now {
						given = max(given, now[i].given-before[i].given)
					}
					break
				}
				if time.Since(last) > 5*time.Second {
					b.Fatalf("the panes went from %v to %v", before, now)
				}
				time.Sleep(time.Millisecond)
			}
			w.program.Send(tea.MouseReleaseMsg{X: at, Y: 10, Button: tea.MouseLeft})
			time.Sleep(50 * time.Millisecond)
		}
	}
	b.StopTimer()
	drawings, drawn = w.model.count.Load()-drawings, w.model.spent.Load()-drawn
	slices.Sort(settled)
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	b.ReportMetric(ms(settled[len(settled)/2]), "settle-p50-ms")
	b.ReportMetric(ms(settled[len(settled)-1]), "settle-max-ms")
	b.ReportMetric(float64(given), "most-sizes/drag")
	b.ReportMetric(ms(dragged)/float64(len(settled)), "ms/drag")
	b.ReportMetric(float64(drawn)/1e6/float64(drawings), "ms/drawing")
}

// drawnSize is the size a busy pane's program says it has, how many it has
// been given, and which side of the edge it's on: 1 on its right, -1 on its left.
type drawnSize struct{ width, given, side int }

func (w *typingBench) sizes(b *testing.B) []drawnSize {
	b.Helper()
	screen := ansi.Strip(w.ask(b, func(m *app.Model) string { return m.View().Content }))
	out := make([]drawnSize, 3)
	for i := range out {
		found := regexp.MustCompile(paneMark(i) + `size (\d+)x\d+ given (\d+) times`).FindStringSubmatch(screen)
		if found == nil {
			continue
		}
		out[i].width, _ = strconv.Atoi(found[1])
		out[i].given, _ = strconv.Atoi(found[2])
		out[i].side = 1
		if i == 2 { // under the one typed into
			out[i].side = -1
		}
	}
	return out
}

// edgeAcross is the column of the edge between two panes in row y.
func (w *typingBench) edgeAcross(b *testing.B, y int) int {
	b.Helper()
	for x := 60; x < 215; x++ {
		w.program.Send(tea.MouseMotionMsg{X: x, Y: y})
		if strings.Contains(w.ask(b, func(m *app.Model) string { return m.View().Content }), "◂▸") {
			return x
		}
	}
	b.Fatalf("no edge in row %d", y)
	return 0
}
