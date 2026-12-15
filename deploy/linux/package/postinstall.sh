#!/bin/sh
# After the package installs or upgrades: systemd rereads its units, and a
# running agent or hub restarts on the new binary. Nothing starts that
# wasn't running.
set -e
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
	for unit in displacer-agent displacer-hub; do
		if systemctl is-active --quiet "$unit"; then systemctl restart "$unit" || true; fi
	done
fi
