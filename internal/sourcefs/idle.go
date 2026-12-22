package sourcefs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A helper's main process is `idle`: it keeps the helper up while actions
// run in it, and ends it once none has run for a while, so a helper whose
// service went away doesn't stay forever. Each action marks itself busy
// in the helper's /tmp while it runs.

const (
	usedMark = "dx-used"
	busyMark = "dx-busy-"
	// idleCheck is how often idle looks.
	idleCheck = 10 * time.Second
)

// busy marks an action running, and returns what unmarks it.
func (h Helper) busy() func() {
	mark := filepath.Join(h.MarkDir, busyMark+strconv.Itoa(os.Getpid()))
	used := filepath.Join(h.MarkDir, usedMark)
	_ = os.WriteFile(mark, nil, 0o600)
	touch(used)
	return func() {
		touch(used)
		_ = os.Remove(mark)
	}
}

func touch(p string) {
	now := time.Now()
	if os.Chtimes(p, now, now) != nil {
		_ = os.WriteFile(p, nil, 0o600)
	}
}

// idle waits until no action has run for args[0] minutes.
func (h Helper) idle(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: displacer-source ROOT idle MINUTES")
		return 2
	}
	m, err := strconv.Atoi(args[0])
	if err != nil || m <= 0 {
		_, _ = fmt.Fprintln(stderr, "displacer-source: idle needs a number of minutes")
		return 2
	}
	limit := time.Duration(m) * time.Minute
	used := filepath.Join(h.MarkDir, usedMark)
	touch(used)
	for {
		time.Sleep(idleCheck)
		if h.running() {
			continue
		}
		fi, err := os.Stat(used)
		if err != nil || time.Since(fi.ModTime()) >= limit {
			return 0
		}
	}
}

// running reports whether an action is running: a busy mark whose process
// is alive. A mark left by one that died is removed.
func (h Helper) running() bool {
	marks, _ := filepath.Glob(filepath.Join(h.MarkDir, busyMark+"*"))
	alive := false
	for _, m := range marks {
		pid := strings.TrimPrefix(filepath.Base(m), busyMark)
		if _, err := os.Stat("/proc/" + pid); err == nil {
			alive = true
			continue
		}
		_ = os.Remove(m)
	}
	return alive
}
