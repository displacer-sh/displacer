package daemon

import "time"

// DefaultUpdateWait is how long an update waits for the agent to come
// back after it restarts. It is in a file of its own, which ui/tygo.yaml
// leaves out: tygo can't write a Duration expression in TypeScript.
const DefaultUpdateWait = 3 * time.Minute
