package engine

import (
	"fmt"
	"slices"
	"strings"
)

// sourceHelper is the script a stand-in's socat runs for each
// connection, in a session of its own, with the node's listener as $1 and
// $2 and the secret as $3. It sends the StandInTag line, then the
// caller's bytes. Two processes share the caller's socket, so the one
// writing to it shuts it down when the answer ends (the caller sees the
// end at once) and then takes the other with it. The copy is socat, not
// cat: busybox runs cat inside the shell, which holds a pipe's bytes until
// the caller hangs up.
const sourceHelper = `{ printf '` + StandInTag + `%s %s\n' "$3" "$SOCAT_PEERADDR"; exec socat -u STDIN STDOUT; } | { socat "FD:0!!FD:1,shut-down" "TCP:$1:$2"; kill 0; }`

// StandInScript is the sh script a stand-in runs with sh -c. It runs one
// socat per port, listening on the service's port and forwarding each
// connection to the node's listener at targetHost. Any image with sh and
// socat can run it. With no ports, the stand-in only holds the name and
// the script sleeps.
//
// Each socat listens with a backlog of 1024. socat's default is 5, and a
// burst of callers, such as a connection pool filling, overflowed it and
// waited out SYN retries.
func StandInScript(targetHost string, targets map[int]int, secret string) string {
	ports := make([]int, 0, len(targets))
	for p := range targets {
		ports = append(ports, p)
	}
	slices.Sort(ports)
	var socats []string
	for _, port := range ports {
		socats = append(socats, fmt.Sprintf("socat TCP-LISTEN:%d,fork,reuseaddr,backlog=1024 EXEC:'sh /tmp/swfwd %s %d %s',setsid",
			port, targetHost, targets[port], secret))
	}
	if len(socats) == 0 {
		return "sleep infinity"
	}
	helper := "printf '%s\\n' '" + strings.ReplaceAll(sourceHelper, "'", `'\''`) + "' > /tmp/swfwd; "
	return helper + "trap 'kill 0' TERM INT; " + strings.Join(socats, " & ") + " & wait"
}
