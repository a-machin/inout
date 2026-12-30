package holder

// ProcessCwd is the folder process pid is in now. It asks the system and
// starts no program.
func ProcessCwd(pid int) (string, error) { return processCwd(pid) }
