package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPicks(t *testing.T) {
	names := []string{"TestAlpha", "TestBeta", "TestGamma", "TestGammaRay"}
	for _, c := range []struct {
		run, skip string
		want      int
	}{
		{"", "", 4},
		{"Alpha", "", 1},
		{"Alpha|Beta", "", 2},
		{"(?i)alpha|beta|gamma", "", 1}, // as Go has it
		{"(?i)(alpha|beta|gamma)", "", 4},
		{"Gamma$", "", 1},
		{"Alpha/one|Beta/two", "", 2},
		{"", "Gamma", 2},
		{"Gamma", "Ray", 1},
		{"", "Gamma/one", 4}, // only a part of it is skipped
		{"Nothing", "", 0},
	} {
		n, err := picks(names, c.run, c.skip)
		if err != nil || n != c.want {
			t.Errorf("-run %q -skip %q picks %d (%v), want %d", c.run, c.skip, n, err, c.want)
		}
	}
	if _, err := picks(names, "(", ""); err == nil {
		t.Error("a pattern that can't be read gave no error")
	}
}

func TestParseArgs(t *testing.T) {
	for _, c := range []struct {
		args string
		want asked
	}{
		{"./a ./b -run X", asked{run: "X", narrowed: true, packages: []string{"./a", "./b"}}},
		{"-race -run=X/y -count 1 ./a", asked{run: "X/y", narrowed: true, packages: []string{"./a"}}},
		{"-tags inouttest ./a --test.run X -skip=Y -v", asked{run: "X", skip: "Y", tags: "inouttest", narrowed: true, packages: []string{"./a"}}},
		{"./a -skip Y -args -run Z", asked{skip: "Y", narrowed: true, packages: []string{"./a"}}},
		{"./a -race", asked{packages: []string{"./a"}}},
	} {
		got := parseArgs(strings.Fields(c.args))
		if got.run != c.want.run || got.skip != c.want.skip || got.tags != c.want.tags || got.narrowed != c.want.narrowed || !slices.Equal(got.packages, c.want.packages) {
			t.Errorf("%s: %+v, want %+v", c.args, got, c.want)
		}
	}
}

func TestTestsIn(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a_test.go")
	src := `package a
func TestMain(m *testing.M) {}
func TestOne(t *testing.T) {}
func Test(t *testing.T) {}
func Test_two(tt *testing.T) {}
func Testament(t *testing.T) {}
func FuzzThree(f *testing.F) {}
func BenchmarkFour(b *testing.B) {}
func (s *suite) TestFive(t *testing.T) {}
func TestHelper(t *testing.T, n int) {}
`
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := testsIn([]string{file})
	if want := []string{"TestOne", "Test", "Test_two", "FuzzThree"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%v (%v), want %v", got, err, want)
	}
}
