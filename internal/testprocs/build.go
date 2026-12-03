package testprocs

import (
	"fmt"
	"os/exec"
	"path/filepath"
)

// BuildFakePlugin builds the fake plugin (internal/testprocs/fakeplugin)
// into dir and returns the program's path.
func BuildFakePlugin(dir string) (string, error) {
	bin := filepath.Join(dir, "fakeplugin")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/AaronMachin/inout/internal/testprocs/fakeplugin").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build fakeplugin: %v\n%s", err, out)
	}
	return bin, nil
}
