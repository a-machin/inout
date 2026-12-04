package plugin

import "slices"

// MethodPermission is every method a plugin may call, with the permission
// it needs. "" needs none: a panel is the plugin's own, and anyone may log.
var MethodPermission = map[string]string{
	"tabs/list":      "tabs.read",
	"tab/get":        "tabs.read",
	"tab/read":       "tabs.read-screen",
	"tab/open":       "tabs.write",
	"tab/update":     "tabs.write",
	"tab/close":      "tabs.write",
	"tab/send":       "tabs.input",
	"tab/decorate":   "tabs.decorate",
	"toast/show":     "ui.notify",
	"tab/flag":       "ui.notify",
	"popup/show":     "ui.popup",
	"claude/deliver": "claude.deliver",
	"panel/show":     "",
	"panel/hide":     "",
	"panel/focus":    "",
	"log":            "",
}

// OwnNotifications are what InOut tells a plugin about its own commands,
// panels and popups, and about the text it left for Claude. They need no
// permission, can't be subscribed to, and only ever go to the plugin they are
// about.
var OwnNotifications = []string{"command/run", "panel/opened", "panel/closed", "panel/focused", "popup/answered", "claude/delivered", "claude/undelivered"}

// ServerRequests are the requests InOut sends a plugin.
var ServerRequests = []string{"initialize", "mcp/call", "shutdown"}

// panelMethods are the methods whose panel param must be one of the
// caller's own.
var panelMethods = []string{"panel/show", "panel/hide", "panel/focus"}

// permitted says whether granted holds perm; "" is always held.
func permitted(granted []string, perm string) bool {
	return perm == "" || slices.Contains(granted, perm)
}
