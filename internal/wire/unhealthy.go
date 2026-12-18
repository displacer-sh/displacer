package wire

import (
	"errors"
	"strings"
)

// ErrUnhealthy is a service's container still running but unhealthy when
// the wait for it to be ready ran out. A node's error wraps it as
// "<container> is unhealthy ...", and the words cross the wire, so
// IsUnhealthy knows it on either side.
var ErrUnhealthy = errors.New("is unhealthy")

// IsUnhealthy reports whether err is a wait that ended with the service
// running but unhealthy: ErrUnhealthy here, or its words from another
// node. An older node says it at the first check that turns it unhealthy.
func IsUnhealthy(err error) bool {
	return err != nil && (errors.Is(err, ErrUnhealthy) || strings.Contains(err.Error(), " "+ErrUnhealthy.Error()))
}
