package dockerapi

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// VolumeMeasure is how many bytes a volume holds, by du in a helper
// container of image helper. It's for engines that don't say in their
// disk usage (OrbStack reports none).
func (c *Client) VolumeMeasure(ctx context.Context, name, helper string) (int64, error) {
	id, err := c.volumeHelper(ctx, name, helper, "du", "-sk", "/"+volumeRoot)
	if err != nil {
		return 0, err
	}
	defer c.removeHelper(ctx, id)
	if err := c.ContainerStart(ctx, id); err != nil {
		return 0, err
	}
	wait := c.api.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case res := <-wait.Result:
		if res.StatusCode != 0 {
			out, _ := c.ContainerLogs(ctx, id, 5)
			return 0, fmt.Errorf("measuring volume %s: du exited %d: %s", name, res.StatusCode, strings.TrimSpace(out))
		}
	case err := <-wait.Error:
		return 0, wrap(err)
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	out, err := c.ContainerLogs(ctx, id, 1)
	if err != nil {
		return 0, err
	}
	return parseDu(out)
}

// parseDu reads `du -sk`'s answer ("123\t/v") as bytes.
func parseDu(out string) (int64, error) {
	f := strings.Fields(out)
	if len(f) == 0 {
		return 0, fmt.Errorf("du said nothing")
	}
	kb, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("du said %q", strings.TrimSpace(out))
	}
	return kb * 1024, nil
}
