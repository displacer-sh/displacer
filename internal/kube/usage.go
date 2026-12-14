package kube

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/engine"
)

// usageScript prints the pod's network counters and its cgroup's CPU and
// memory, between markers. Idle sleep needs the network bytes: a pod
// called only by pods beside it is busy though the agent never sees it.
// The kubelet has these too, but reading them takes nodes/proxy, which is
// as good as running anything on any node.
const usageScript = `cat /proc/net/dev; echo ==cpu; cat /sys/fs/cgroup/cpu.stat 2>/dev/null; ` +
	`echo ==mem; cat /sys/fs/cgroup/memory.current 2>/dev/null; echo ==stat; cat /sys/fs/cgroup/memory.stat 2>/dev/null; ` +
	`echo ==cpus; nproc 2>/dev/null`

// Usage reads the workload's pod's counters by running cat in it. An
// image with no shell (distroless) can't answer.
func (e *Engine) Usage(ctx context.Context, id string) (engine.Usage, error) {
	res, err := e.Exec(ctx, id, []string{"sh", "-c", usageScript}, nil)
	if err != nil {
		return engine.Usage{}, err
	}
	if res.ExitCode != 0 && !strings.Contains(res.Stdout, "==cpu") {
		return engine.Usage{}, fmt.Errorf("usage of %s: %s", id, strings.TrimSpace(res.Stderr))
	}
	return parseUsage(res.Stdout, time.Now()), nil
}

// parseUsage reads usageScript's output. It counts only the bytes a pod
// sends: received bytes creep with the pod network's ARP and multicast,
// which would keep an idle pod awake for good, and serving anything sends
// something back.
func parseUsage(out string, now time.Time) engine.Usage {
	u := engine.Usage{Read: now}
	var mem, inactive uint64
	part := "net"
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if p, ok := strings.CutPrefix(line, "=="); ok {
			part = p
			continue
		}
		f := strings.Fields(line)
		switch part {
		case "net": // "eth0: rx_bytes rx_packets ... (8 rx fields) tx_bytes ..."
			iface, rest, ok := strings.Cut(line, ":")
			f = strings.Fields(rest)
			if !ok || strings.TrimSpace(iface) == "lo" || len(f) < 9 {
				continue
			}
			u.TxB += num(f[8])
		case "cpu":
			if len(f) == 2 && f[0] == "usage_usec" {
				u.CPU = num(f[1]) * 1000
			}
		case "mem":
			mem = num(line)
		case "stat":
			if len(f) == 2 && f[0] == "inactive_file" {
				inactive = num(f[1])
			}
		case "cpus":
			u.Online = int(num(line))
		}
	}
	if mem > inactive {
		u.Mem = mem - inactive
	}
	return u
}

// num parses s as an unsigned number, 0 when it isn't one.
func num(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return n
}
