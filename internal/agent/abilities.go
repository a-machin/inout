package agent

import "fmt"

// Ability is something InOut can do with some agents and not others.
type Ability string

const (
	FirstMessage Ability = "firstMessage" // start with a message
	Roles        Ability = "roles"        // take a role, one way or another
	RolePlugins  Ability = "rolePlugins"  // turn off the plugins a role doesn't use
	Instructions Ability = "instructions" // take text beside its own instructions, if only in the first message
	Models       Ability = "models"       // start on a chosen model
	Folders      Ability = "folders"      // work in more folders than its own
	Tools        Ability = "tools"        // have InOut's tools
	SessionName  Ability = "sessionName"  // be told its tab's name
	PicksSession Ability = "picksSession" // InOut picks the session's id, so it's known from the start
	Resume       Ability = "resume"       // carry on a session, once its id is known
	State        Ability = "state"        // say when it's working or waiting
	Conversation Ability = "conversation" // have its conversation read
)

// cant is what to say of an agent, by name, without each ability.
var cant = map[Ability]string{
	FirstMessage: "%s can't be started with a message",
	Roles:        "%s can't be given a role",
	RolePlugins:  "%s can't turn off the plugins a role doesn't use",
	Instructions: "%s can't be given extra instructions",
	Models:       "%s can't be started on a chosen model",
	Folders:      "%s can't be given more folders",
	Tools:        "%s doesn't have InOut's tools",
	SessionName:  "%s can't be told its tab's name",
	PicksSession: "%s picks its own session ids",
	Resume:       "%s can't carry on an earlier session",
	State:        "%s doesn't tell InOut when it's working or waiting",
	Conversation: "%s doesn't share its conversation with InOut yet",
}

// Can is whether InOut can do a with this agent. It's false for anything it
// isn't sure of.
func (d Definition) Can(a Ability) bool {
	if d.err != nil {
		return false
	}
	has := func(field string) bool { return d.args[field] != nil }
	switch a {
	case FirstMessage:
		return has("prompt")
	case Roles:
		return has("role") || has("instructions") || has("prompt")
	case RolePlugins:
		return has("rolePlugins")
	case Instructions:
		return has("instructions") || has("prompt")
	case Models:
		return has("model")
	case Folders:
		return has("folder")
	case Tools:
		return has("tools")
	case SessionName:
		return has("sessionName")
	case PicksSession:
		return has("session")
	case Resume:
		return has("resume")
	case State:
		return len(d.state) > 0
	case Conversation:
		return d.conversation != ""
	}
	return false
}

// Why is a few words on why it can't do a, to show where someone would look
// for it. It's "" when it can.
func (d Definition) Why(a Ability) string {
	if d.Can(a) {
		return ""
	}
	text, ok := cant[a]
	if !ok {
		text = "InOut doesn't know whether %s can do that"
	}
	return fmt.Sprintf(text, d.name)
}
