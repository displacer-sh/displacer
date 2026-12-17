#!/bin/sh
# displacer: make this server a hub. Run it as root on a Linux server with
# systemd, and open TCP 7443 and UDP 3478 to it:
#
#   sudo sh setup.sh
#
# It holds the hub's token, which lets whoever reads it join the hub (not
# your team). Keep it out of shared files.
#
# It writes the same files the cloud-init form does (the hub's token, its
# settings, its systemd unit and the install script) and runs the last.
set -eu
[ "$(id -u)" = 0 ] || {
	echo "displacer setup: run this as root" >&2
	exit 1
}
mkdir -p /etc/displacer /var/lib/displacer-hub /usr/local/lib/displacer
chmod 700 /etc/displacer /var/lib/displacer-hub
(
	umask 077
	printf '%s' {{sh .Token}} >/var/lib/displacer-hub/token
	cat >/etc/displacer/hub.env <<'DISPLACER_EOF'
{{.EnvFile}}DISPLACER_EOF
)
cat >/etc/systemd/system/displacer-hub.service <<'DISPLACER_EOF'
{{.Unit}}DISPLACER_EOF
cat >/usr/local/lib/displacer/install.sh <<'DISPLACER_EOF'
{{.Install}}DISPLACER_EOF
chmod 700 /usr/local/lib/displacer/install.sh
exec sh /usr/local/lib/displacer/install.sh
