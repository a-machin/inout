package desktop

// Sandbox says what InOut is running inside: "flatpak", "toolbox",
// "distrobox", "container" (any other container), or "" on the host.
func Sandbox(getenv func(string) string, exists func(string) bool) string {
	if exists("/.flatpak-info") {
		return "flatpak"
	}
	kind := getenv("container")
	if exists("/run/.containerenv") || kind != "" {
		switch {
		case kind == "toolbox" || getenv("TOOLBOX_PATH") != "":
			return "toolbox"
		case kind == "distrobox" || getenv("DISTROBOX_ENTER_PATH") != "":
			return "distrobox"
		}
		return "container"
	}
	return ""
}
