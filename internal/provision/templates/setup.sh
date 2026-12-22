#!/bin/sh
# displacer: make this server machine {{.Name}} of team {{.Team}}, joining
# through the hub at {{.Hub}}. Run it as root on a Linux server with
# systemd:
#
#   sudo sh setup.sh
#
# Its join code works once, for {{.Name}} only, until {{.ExpiresText}}.
# Until it's used, whoever reads this could start a server that joins in
# this one's place. Keep it out of shared files, and run
# `displacer machine cancel {{.Name}}` if it leaks.
{{- if .SharedHubToken}}
# It also holds the hub's shared token, which lets anyone who reads it join
# the hub (not your team) for as long as that token is in use.
{{- end}}
#
# It writes the same files the cloud-init form does (the agent's settings,
# its systemd units and the install script) and runs the last.
set -eu
[ "$(id -u)" = 0 ] || {
	echo "displacer setup: run this as root" >&2
	exit 1
}
mkdir -p /etc/displacer /usr/local/lib/displacer
chmod 700 /etc/displacer
(
	umask 077
	cat >/etc/displacer/agent.env <<'DISPLACER_EOF'
{{.EnvFile}}DISPLACER_EOF
)
cat >/usr/local/lib/displacer/displacer-docker.service <<'DISPLACER_EOF'
{{.DockerUnit}}DISPLACER_EOF
cat >/usr/local/lib/displacer/displacer-agent.service <<'DISPLACER_EOF'
{{.Unit}}DISPLACER_EOF
cat >/usr/local/lib/displacer/install.sh <<'DISPLACER_EOF'
{{.Install}}DISPLACER_EOF
chmod 700 /usr/local/lib/displacer/install.sh
exec sh /usr/local/lib/displacer/install.sh
