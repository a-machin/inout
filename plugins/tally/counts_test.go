package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCountsSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	c := loadCounts(dir)
	if c.get("a") != 0 {
		t.Fatal("a new store isn't empty")
	}
	if n := c.add("a"); n != 1 {
		t.Errorf("add = %d", n)
	}
	c.add("a")
	c.add("b")
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	again := loadCounts(dir)
	if again.get("a") != 2 || again.get("b") != 1 {
		t.Errorf("loaded a=%d b=%d", again.get("a"), again.get("b"))
	}
	again.forget("a")
	again.reset("b")
	if again.get("a") != 0 || again.get("b") != 0 {
		t.Error("forget and reset leave counts behind")
	}
}

func TestCountsFileThatIsNotJSONStartsOver(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "counts.json"), []byte("not json"), 0o644)
	c := loadCounts(dir)
	if c.get("a") != 0 {
		t.Error("read a count from a file that isn't JSON")
	}
	c.add("a")
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	if loadCounts(dir).get("a") != 1 {
		t.Error("didn't save over it")
	}
}
