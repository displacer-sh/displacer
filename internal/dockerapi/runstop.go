package dockerapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// StopRun stops the processes of the run tagged tag (engine.RunTagVar) in
// container id. Docker has no way to stop an exec, and the container's
// image may have no shell, so it runs engine.StopRunScript in a throwaway
// container of image helper that shares id's process namespace
// (stopRunHost). The helper image needs sh, tr and grep.
func (c *Client) StopRun(ctx context.Context, id, helper, tag string) error {
	if err := c.EnsureImage(ctx, helper); err != nil {
		return fmt.Errorf("helper image: %w", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	res, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: "dx_runstop_" + hex.EncodeToString(b),
		Config: &container.Config{
			Image:      helper,
			User:       "0:0", // root, which its capabilities need
			Entrypoint: []string{"sh", "-c", engine.StopRunScript, "sh", tag},
			Labels:     engine.Stamp(map[string]string{"io.displacer.role": "run-stopper"}),
		},
		HostConfig: stopRunHost(id),
	})
	if err != nil {
		return wrap(err)
	}
	defer c.removeHelper(ctx, res.ID)
	if err := c.ContainerStart(ctx, res.ID); err != nil {
		return err
	}
	wait := c.api.ContainerWait(ctx, res.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case r := <-wait.Result:
		if r.StatusCode != 0 {
			out, _ := c.ContainerLogs(ctx, res.ID, 5)
			return fmt.Errorf("stopping run: exit %d: %s", r.StatusCode, strings.TrimSpace(out))
		}
		return nil
	case err := <-wait.Error:
		return wrap(err)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// stopRunHost is the helper's sandbox: in container id's process
// namespace, with the least it needs to stop a run there. KILL signals
// other users' processes. Reading their /proc/PID/environ takes two
// checks: SYS_PTRACE passes the kernel's access check on the process and
// DAC_READ_SEARCH the file's own mode (0400, its owner's), read only.
// Every other capability is dropped. It has no network, a read-only
// filesystem, no way to gain privileges, and small limits on processes
// and memory.
func stopRunHost(id string) *container.HostConfig {
	pids := int64(32)
	return &container.HostConfig{
		PidMode:        container.PidMode("container:" + id),
		NetworkMode:    "none",
		CapDrop:        []string{"ALL"},
		CapAdd:         []string{"KILL", "SYS_PTRACE", "DAC_READ_SEARCH"},
		SecurityOpt:    []string{"no-new-privileges"},
		ReadonlyRootfs: true,
		Resources:      container.Resources{Memory: 32 << 20, PidsLimit: &pids},
	}
}
