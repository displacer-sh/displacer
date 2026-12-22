#!/bin/sh
# Build displacer for a server's agent and install it there, then restart
# the agent. The laptop and its agents must run the same build.
#
#   deploy/update.sh devbox.local          # a Mac running the Lima VM "displacer"
#   deploy/update.sh --linux pg.example.com    # a Linux server running the agent directly
#   ARCH=amd64 deploy/update.sh --linux HOST   # the default ARCH is arm64
#
# HOST is anything ssh accepts (a name from ~/.ssh/config, user@host). It
# needs SSH to the server and sudo there. On a Mac the agent runs in a Lima
# VM named "displacer" (deploy/macos/lima.yaml) and the script installs the
# binary inside it. On Linux it runs under systemd as displacer-agent
# (deploy/linux/displacer-agent-rootful.service). The agent keeps its key and team,
# so it stays in its team across an update.
set -eu

linux=no
if [ "${1:-}" = "--linux" ]; then
	linux=yes
	shift
fi
host=${1:?usage: deploy/update.sh [--linux] HOST}
arch=${ARCH:-arm64}
cd "$(dirname "$0")/.."

version=$(scripts/version.sh)
bin=bin/displacer-linux-$arch
GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build \
	-ldflags "-X displacer.sh/displacer/internal/version.Version=$version" -o "$bin" ./cmd/displacer
echo "built $bin ($version)"

if [ "$linux" = yes ]; then
	scp -q "$bin" "$host:/tmp/displacer"
	ssh "$host" 'sudo install -m755 /tmp/displacer /usr/local/bin/displacer && rm /tmp/displacer &&
		sudo systemctl restart displacer-agent && sleep 2 && systemctl is-active displacer-agent'
else
	# The VM mounts ~/.local/share/displacer read-only (deploy/macos/lima.yaml).
	ssh "$host" "mkdir -p ~/.local/share/displacer"
	scp -q "$bin" "$host:.local/share/displacer/displacer"
	ssh "$host" "export PATH=\$HOME/.local/bin:\$PATH; vm() { limactl shell displacer -- \"\$@\"; }
		vm sudo install -m755 \"\$HOME/.local/share/displacer/displacer\" /usr/local/bin/displacer &&
		vm sudo systemctl restart displacer-agent && sleep 2 && vm systemctl is-active displacer-agent"
fi
echo "agent on $host is running $version"
