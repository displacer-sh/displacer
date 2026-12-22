#!/bin/sh
# After the package installs or upgrades. It makes the account displacer
# that the agent and its rootless Docker run as (their user units are in
# /usr/lib/systemd/user), with subordinate ids for containers' users and
# the cgroup controllers their limits need, and hands it /etc/displacer.
# systemd rereads its units, and a running agent or hub restarts on the new
# binary. Nothing starts that wasn't running.
set -e
if ! id displacer >/dev/null 2>&1; then
	useradd --system --create-home --home-dir /var/lib/displacer --shell /usr/sbin/nologin displacer
fi
for f in subuid subgid; do
	grep -qs '^displacer:' /etc/$f && continue
	start=$(awk -F: 'BEGIN { m = 100000 } $2 + $3 > m { m = $2 + $3 } END { print m }' /etc/$f 2>/dev/null || echo 100000)
	echo "displacer:$start:65536" >>/etc/$f
done
chown displacer:displacer /etc/displacer
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
	uid=$(id -u displacer)
	mkdir -p "/etc/systemd/system/user@$uid.service.d"
	printf '[Service]\nDelegate=cpu cpuset io memory pids\n' >"/etc/systemd/system/user@$uid.service.d/delegate.conf"
	systemctl daemon-reload || true
	for unit in displacer-agent displacer-hub; do
		if systemctl is-active --quiet "$unit"; then systemctl restart "$unit" || true; fi
	done
	if [ -S "/run/user/$uid/bus" ]; then
		systemctl --user -M displacer@ daemon-reload || true
		systemctl --user -M displacer@ try-restart displacer-agent || true
	fi
fi
