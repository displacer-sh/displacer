package tunnel

import "testing"

// A build half-closes its stream after sending the context, then waits for
// the build: yamux must not reset a half-closed stream after a timeout.
func TestYamuxConfig_HalfClosedStream_NeverTimesOut(t *testing.T) {
	t.Parallel()
	if got := yamuxConfig().StreamCloseTimeout; got != 0 {
		t.Errorf("StreamCloseTimeout = %v, want 0: a stream half-closed for a long build would be reset", got)
	}
}
