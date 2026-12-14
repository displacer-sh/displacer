package cli

import (
	"fmt"
	"os"
)

// shownToken is how an agent or hub shows its token in the commands it
// prints: the token itself on a terminal, else a placeholder and a note
// saying where the token is. Under systemd stdout is the journal, which the
// adm group and log shippers read; a token there is anyone's who can.
func shownToken(token, path string) (shown, note string) {
	if fi, err := os.Stdout.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return token, ""
	}
	return "TOKEN", fmt.Sprintf("TOKEN is in %s (readable only by the user this runs as); it isn't printed to a log.\n\n", path)
}
