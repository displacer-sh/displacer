package wire

import "time"

// OpAgentLogs reads an agent's own log (feature agentLogs): the agent
// process's records, not its containers' output (MLogs). The stream
// starts with a Response line, the refusal or an empty one, then carries
// LogRecord lines, oldest first. The backlog ends with a record marked
// End. Without Follow the agent closes the stream there. With it, new
// records follow until the caller closes the stream.
const OpAgentLogs = "agentLogs" // AgentLogsParams -> LogRecord lines

// AgentLogsParams is which of an agent's log records to send.
type AgentLogsParams struct {
	// Tail is how many of the newest matching records to send first; 0
	// for every one the agent keeps.
	Tail int `json:"tail,omitempty"`
	// Since leaves out records older than this time.
	Since time.Time `json:"since,omitzero"`
	// Within leaves out records older than this long ago by the agent's
	// own clock, so a laptop's clock doesn't skew it.
	Within time.Duration `json:"within,omitempty"`
	// Level is the lowest level to send: DEBUG, INFO, WARN or ERROR, ""
	// for every one.
	Level string `json:"level,omitempty"`
	// Follow keeps the stream open for new records.
	Follow bool `json:"follow,omitempty"`
}

// LogRecord is one record of an agent's log, with secrets masked.
type LogRecord struct {
	Time  time.Time `json:"time,omitzero"`
	Level string    `json:"level,omitempty"` // DEBUG, INFO, WARN or ERROR
	Msg   string    `json:"msg,omitempty"`
	Attrs []LogAttr `json:"attrs,omitempty"`
	// Dropped says this many records were left out here because the
	// stream fell behind the log. Such a record carries only Time.
	Dropped int `json:"dropped,omitempty"`
	// End marks the end of the backlog. It carries nothing else.
	End bool `json:"end,omitempty"`
}

// LogAttr is one of a record's attributes, its value as text. A group's
// attributes have dotted keys.
type LogAttr struct {
	Key   string `json:"k"`
	Value string `json:"v"`
}
