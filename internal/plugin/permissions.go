package plugin

import (
	"maps"
	"slices"
)

// MethodPermission is every method a plugin may call, with the permission
// it needs. "" needs none: a panel, space or list is the plugin's own,
// and anyone may log.
var MethodPermission = map[string]string{
	"tabs/list":              "tabs.read",
	"tab/get":                "tabs.read",
	"tab/read":               "tabs.read-screen",
	"tab/links":              "tabs.read-screen",
	"tab/open":               "tabs.write",
	"tab/update":             "tabs.write",
	"tab/goto":               "tabs.write",
	"tab/notes":              "tabs.read",
	"tab/close":              "tabs.write",
	"tab/send":               "tabs.input",
	"tab/decorate":           "tabs.decorate",
	"toast/show":             "ui.notify",
	"tab/flag":               "ui.notify",
	"tab/attention":          "ui.notify",
	"decides/steps":          "ui.notify",
	"strip/say":              "ui.notify",
	"popup/show":             "ui.popup",
	"input/show":             "ui.popup",
	"claude/deliver":         "claude.deliver",
	"claude/takeBack":        "claude.deliver",
	"claude/questionSettled": "claude.events",
	"dock/size":              "",
	"dock/card":              "",
	"dock/leave":             "",
	"panel/show":             "",
	"panel/hide":             "",
	"panel/focus":            "",
	"space/open":             "",
	"space/close":            "",
	"space/hide":             "",
	"list/set":               "",
	"list/close":             "",
	"log":                    "",
}

// MethodAlsoPermitted is a second permission that lets a plugin call a
// method: tab/send with tabs.type and no tool call asks A whether the
// plugin may type into a tab, any tab (the server checks which way it was
// called).
var MethodAlsoPermitted = map[string]string{"tab/send": "tabs.type"}

// OwnNotifications are what InOut tells a plugin about its own commands,
// panels, popups, lists, inputs and settings, and about the text it left
// for Claude. They need no permission, can't be subscribed to, and only ever
// go to the plugin they are about.
var OwnNotifications = []string{"command/run", "panel/opened", "panel/closed", "panel/focused", "popup/answered", "list/chosen", "list/opened", "input/answered", "claude/delivered", "claude/undelivered", "settings/changed", "tokenUse/changed", "decides/set"}

// ServerRequests are the requests InOut sends a plugin.
var ServerRequests = append([]string{"initialize", "mcp/call", "shutdown"}, slices.Sorted(maps.Keys(AskPermission))...)

// AskPermission is every request InOut sends only to a plugin that says it
// answers it, with the permission that takes.
var AskPermission = map[string]string{"claude/question": "claude.events"}

// panelMethods are the methods whose panel param must be one of the
// caller's own.
var panelMethods = []string{"panel/show", "panel/hide", "panel/focus", "dock/size", "dock/leave", "dock/card"}

// spaceMethods are the methods whose space param must be one of the
// caller's own.
var spaceMethods = []string{"space/open", "space/close", "space/hide"}

// listMethods are the methods whose list param must be one of the
// caller's own.
var listMethods = []string{"list/set", "list/close"}

// permitted says whether granted holds perm; "" is always held.
func permitted(granted []string, perm string) bool {
	return perm == "" || slices.Contains(granted, perm)
}
