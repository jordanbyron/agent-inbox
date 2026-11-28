package rex

import "strings"

// AgentLabelPrefix starts the label of a block agent-inbox launched an agent
// in; the agent's id follows it.
const AgentLabelPrefix = "agent-inbox:"

// AgentLabel returns the Rex block label for the launched agent with id.
func AgentLabel(id string) string {
	return AgentLabelPrefix + id
}

// ParseAgentLabel extracts the agent id from a launched agent's Rex block label.
func ParseAgentLabel(label string) (string, bool) {
	id, ok := strings.CutPrefix(label, AgentLabelPrefix)
	if !ok || id == "" {
		return "", false
	}
	return id, true
}
