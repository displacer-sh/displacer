package wire

// OpRun runs a command in a service's real container and streams what it
// prints (feature run), for `displacer run`. Header.Params is RunParams.
// The stream starts with a Response line, the refusal or an empty one,
// then carries RunOutput lines until one marked Done, which says how the
// command ended. A caller that closes the stream cancels the run: the
// node stops the command and what it started, where the image has a shell
// to do it with.
const OpRun = "run" // RunParams -> RunOutput lines

// RunParams is a command to run in a project's service (OpRun).
type RunParams struct {
	Project string   `json:"project"`
	Service string   `json:"service"`
	Cmd     []string `json:"cmd"`
	Env     []string `json:"env,omitempty"` // KEY=VALUE, added to the container's own
	Dir     string   `json:"dir,omitempty"` // the working directory in the container; "" for its own
	// TTY runs the command on a terminal: its output carries colours and
	// comes as Stdout alone.
	TTY bool `json:"tty,omitempty"`
	// Cols and Rows size the terminal, with TTY.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
}

// RunOutput is one line of OpRun's stream: some of what the command
// printed, or how it ended. The last line has Done set, with the command's
// exit status, or Error when it couldn't be run or followed to its end.
type RunOutput struct {
	Stdout []byte `json:"stdout,omitempty"`
	Stderr []byte `json:"stderr,omitempty"`
	Done   bool   `json:"done,omitempty"`
	Exit   int    `json:"exit,omitempty"`
	Error  string `json:"error,omitempty"`
}
