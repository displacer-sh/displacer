#!/bin/sh
{{- if .HubRole}}
# Install displacer from its signed release and start it as a hub. It
# installs a binary only once its minisign signature (or the signed
# manifest's sha256 for it) checks out against the release keys below.
{{- else}}
# Install displacer from its signed release and start its agent as machine
# {{.Name}}. It installs a binary only once its minisign signature (or the
# signed manifest's sha256 for it) checks out against the release keys below.
{{- end}}
set -eu

manifest_url={{sh .UpdateURL}}
binary_url={{sh .BinaryURL}}

say() { echo "displacer setup: $*" >&2; }
die() {
	say "$*"
	exit 1
}

fetch() {
	curl -fsSL --retry 10 --retry-delay 3 --retry-connrefused -o "$2" "$1" || die "can't download $1"
}

[ "$(id -u)" = 0 ] || die "run this as root"
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "there's no displacer build for $(uname -m)" ;;
esac

{{if .HubRole -}}
# curl and openssl fetch and verify the release. A hub runs no containers.
need=""
command -v curl >/dev/null 2>&1 || need="$need curl ca-certificates"
command -v openssl >/dev/null 2>&1 || need="$need openssl"
if [ -n "$need" ]; then
	if command -v apt-get >/dev/null 2>&1; then
		export DEBIAN_FRONTEND=noninteractive
		apt-get update -q && apt-get install -y -q $need
	elif command -v dnf >/dev/null 2>&1; then
		dnf install -y $need
	else
		die "install$need and run this again"
	fi
fi
{{else -}}
# curl and openssl fetch and verify the release. Docker runs the services
# in its rootless mode, which only Docker's own packages carry
# (docker-ce-rootless-extras), so they come from Docker's repository.
# uidmap or shadow-utils map the account's subordinate ids, slirp4netns
# gives its containers a network and dbus-user-session lets systemd run
# its user units.
. /etc/os-release
if command -v apt-get >/dev/null 2>&1; then
	export DEBIAN_FRONTEND=noninteractive
	need="curl ca-certificates openssl uidmap slirp4netns dbus-user-session"
	if ! command -v dockerd-rootless.sh >/dev/null 2>&1; then
		apt-get update -q && apt-get install -y -q curl ca-certificates
		install -d -m 755 /etc/apt/keyrings
		fetch "https://download.docker.com/linux/$ID/gpg" /etc/apt/keyrings/docker.asc
		chmod 644 /etc/apt/keyrings/docker.asc
		echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$ID ${UBUNTU_CODENAME:-$VERSION_CODENAME} stable" >/etc/apt/sources.list.d/docker.list
		need="$need docker-ce docker-ce-cli containerd.io docker-ce-rootless-extras"
	fi
	apt-get update -q && apt-get install -y -q $need
elif command -v dnf >/dev/null 2>&1; then
	need="curl ca-certificates openssl shadow-utils slirp4netns"
	if ! command -v dockerd-rootless.sh >/dev/null 2>&1; then
		case $ID in
		fedora) repo=fedora ;;
		rhel) repo=rhel ;;
		*) repo=centos ;;
		esac
		command -v curl >/dev/null 2>&1 || dnf install -y curl
		fetch "https://download.docker.com/linux/$repo/docker-ce.repo" /etc/yum.repos.d/docker-ce.repo
		need="$need docker-ce docker-ce-cli containerd.io docker-ce-rootless-extras"
	fi
	dnf install -y $need
else
	die "install Docker with its rootless mode (docker-ce-rootless-extras), uidmap and slirp4netns, then run this again"
fi
{{end -}}
case "$(openssl version)" in
"OpenSSL 0."* | "OpenSSL 1."* | LibreSSL*) die "verifying the release needs OpenSSL 3 or newer" ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# verify FILE SIG checks the minisign signature SIG of FILE against the
# release keys with openssl, as minisign does: Ed25519 over the file ("Ed")
# or over its BLAKE2b-512 hash ("ED"), or SLH-DSA-SHA2-128s with the context
# "minisign" over its SHA-256 hash and the trusted comment ("SL").
verify() {
	sed -n 2p "$2" | base64 -d >"$work/sig" 2>/dev/null || die "$2 isn't a minisign signature"
	alg=$(head -c 2 "$work/sig")
	id=$(head -c 10 "$work/sig" | tail -c 8 | od -An -tx1 | tr -d ' \n')
	tail -c +11 "$work/sig" >"$work/sig.bin"
	ctx=""
	case $alg in
	ED)
		size=64
		openssl dgst -blake2b512 -binary "$1" >"$work/msg"
		;;
	Ed)
		size=64
		cp "$1" "$work/msg"
		;;
	SL)
		size=7856
		ctx="-pkeyopt context-string:minisign"
		openssl list -signature-algorithms 2>/dev/null | grep -qi slh-dsa ||
			die "the release is signed with SLH-DSA, which needs OpenSSL 3.5 or newer here"
		{
			openssl dgst -sha256 -binary "$1"
			sed -n 3p "$2" | sed 's/^trusted comment: //' | tr -d '\n'
		} >"$work/msg"
		;;
	*) die "$2 uses a signature algorithm this script can't check" ;;
	esac
	[ "$(wc -c <"$work/sig.bin" | tr -d ' ')" = "$size" ] || die "$2 is cut short"
	case $id in
{{- range .Keys}}
	{{.ID}}) key={{.SPKI}} ;; # {{.Line}}
{{- end}}
	*) die "$2 is signed by key $id, which isn't one of this server's release keys" ;;
	esac
	printf '%s\n' "-----BEGIN PUBLIC KEY-----" "$key" "-----END PUBLIC KEY-----" >"$work/key.pem"
	# shellcheck disable=SC2086 # $ctx is no word or two
	openssl pkeyutl -verify -pubin -inkey "$work/key.pem" -rawin -in "$work/msg" -sigfile "$work/sig.bin" $ctx >/dev/null 2>&1 ||
		die "the signature of $1 doesn't check out: not installing it"
}

if [ -n "$binary_url" ]; then
	url=$(printf '%s' "$binary_url" | sed "s/{arch}/$arch/g")
	fetch "$url" "$work/displacer"
	fetch "$url.minisig" "$work/displacer.minisig"
	verify "$work/displacer" "$work/displacer.minisig"
else
	fetch "$manifest_url" "$work/manifest.json"
	fetch "$manifest_url.minisig" "$work/manifest.minisig"
	verify "$work/manifest.json" "$work/manifest.minisig"
	flat=$(tr -d ' \t\r\n' <"$work/manifest.json")
	case $flat in
	*'"format":1,'*) ;;
	*) die "the release manifest is a format this script can't read" ;;
	esac
	entry=$(printf '%s' "$flat" | sed -n "s/.*\"linux-$arch\":{\"url\":\"\([^\"]*\)\",\"sha256\":\"\([0-9a-f]\{64\}\)\".*/\1 \2/p")
	[ -n "$entry" ] || die "the release has no linux-$arch binary"
	url=${entry% *}
	sum=${entry#* }
	case $url in
	*://*) ;;
	*) url=${manifest_url%/*}/$url ;;
	esac
	fetch "$url" "$work/displacer"
	echo "$sum  $work/displacer" | sha256sum -c --status - || die "$url doesn't match the signed manifest: not installing it"
fi

chmod 755 "$work/displacer"
"$work/displacer" version >/dev/null 2>&1 || die "the downloaded displacer doesn't run here"
{{- if .HubRole}}
install -m 755 "$work/displacer" /usr/local/bin/displacer
mkdir -p /var/lib/displacer-hub
chmod 700 /etc/displacer /var/lib/displacer-hub
chmod 600 /etc/displacer/hub.env /var/lib/displacer-hub/token
systemctl daemon-reload
systemctl enable displacer-hub
systemctl restart displacer-hub
say "installed $(/usr/local/bin/displacer version 2>&1 | head -n 1); the hub listens on TCP 7443 and UDP 3478"
{{- else}}
# The agent and its Docker run as the account displacer, never as root:
# Docker in its rootless mode, both as that account's user units.
# Lingering starts them at boot with nobody logged in, and systemd hands
# the account the cgroup controllers that containers' memory and CPU
# limits need. Rootful Docker isn't needed, so it's turned off.
systemctl disable --now docker.service docker.socket >/dev/null 2>&1 || true
id displacer >/dev/null 2>&1 ||
	useradd --system --create-home --home-dir /var/lib/displacer --shell /usr/sbin/nologin displacer
# 65536 subordinate ids for the containers' users, after any already given.
for f in subuid subgid; do
	grep -qs '^displacer:' /etc/$f && continue
	start=$(awk -F: 'BEGIN { m = 100000 } $2 + $3 > m { m = $2 + $3 } END { print m }' /etc/$f 2>/dev/null || echo 100000)
	echo "displacer:$start:65536" >>/etc/$f
done
# Ubuntu 24.04 and later let only programs with a profile make user
# namespaces.
if [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns 2>/dev/null)" = 1 ] &&
	! grep -qs '/usr/bin/rootlesskit' /etc/apparmor.d/*; then
	printf '%s\n' 'abi <abi/4.0>,' 'include <tunables/global>' '/usr/bin/rootlesskit flags=(unconfined) {' '  userns,' '}' >/etc/apparmor.d/displacer-rootlesskit
	apparmor_parser -r /etc/apparmor.d/displacer-rootlesskit
fi
uid=$(id -u displacer)
mkdir -p "/etc/systemd/system/user@$uid.service.d"
printf '[Service]\nDelegate=cpu cpuset io memory pids\n' >"/etc/systemd/system/user@$uid.service.d/delegate.conf"
systemctl daemon-reload
loginctl enable-linger displacer
home=/var/lib/displacer
install -d -o displacer -g displacer -m 700 $home/bin $home/.config $home/.config/systemd $home/.config/systemd/user
install -o displacer -g displacer -m 755 "$work/displacer" $home/bin/displacer
install -o displacer -g displacer -m 644 /usr/local/lib/displacer/displacer-docker.service /usr/local/lib/displacer/displacer-agent.service $home/.config/systemd/user/
# The agent rewrites its env file to take the spent join code out.
chown -R displacer:displacer /etc/displacer
chmod 700 /etc/displacer
chmod 600 /etc/displacer/agent.env
i=0
until [ -S "/run/user/$uid/bus" ] || [ $i -ge 30 ]; do
	sleep 1
	i=$((i + 1))
done
user() { systemctl --user -M displacer@ "$@"; }
user daemon-reload
user enable displacer-docker displacer-agent
user restart displacer-docker displacer-agent
say "installed $($home/bin/displacer version 2>&1 | head -n 1) as the user displacer on rootless Docker; the agent joins as {{.Name}} once your laptop reaches it through the hub"
{{- end}}

# Nobody logs in to patch this server, so it installs the OS's security
# updates itself. It reboots for one only in the reboot window, if there is
# one. This runs after {{if .HubRole}}the hub starts so it serves{{else}}the agent starts so the server joins{{end}} even if it fails.
reboot_window='{{.RebootWindow}}'
apt_updates() {
	apt-get update -q && apt-get install -y -q unattended-upgrades || return 1
	printf '%s\n' 'APT::Periodic::Update-Package-Lists "1";' 'APT::Periodic::Unattended-Upgrade "1";' \
		>/etc/apt/apt.conf.d/20auto-upgrades || return 1
	# 52 comes after the distro's 50unattended-upgrades: keep only its
	# security origins (Debian's default also takes point releases).
	{
		echo '#clear Unattended-Upgrade::Allowed-Origins;'
		echo '#clear Unattended-Upgrade::Origins-Pattern;'
		echo 'Unattended-Upgrade::Origins-Pattern {'
		echo '	"origin=Debian,codename=${distro_codename}-security,label=Debian-Security";'
		echo '	"origin=Ubuntu,archive=${distro_codename}-security";'
		echo '	"origin=UbuntuESMApps,archive=${distro_codename}-apps-security";'
		echo '	"origin=UbuntuESM,archive=${distro_codename}-infra-security";'
		echo '};'
		if [ -n "$reboot_window" ]; then
			echo 'Unattended-Upgrade::Automatic-Reboot "true";'
			echo "Unattended-Upgrade::Automatic-Reboot-Time \"$reboot_window\";"
		else
			echo 'Unattended-Upgrade::Automatic-Reboot "false";'
		fi
	} >/etc/apt/apt.conf.d/52displacer-unattended-upgrades || return 1
	systemctl enable --now apt-daily.timer apt-daily-upgrade.timer
}
dnf_updates() {
	dnf install -y dnf-automatic || return 1
	# dnf5 (Fedora 41 and later) names its timer dnf5-automatic.
	timer=dnf-automatic.timer
	systemctl cat "$timer" >/dev/null 2>&1 || timer=dnf5-automatic.timer
	reboot=never
	[ -z "$reboot_window" ] || reboot=when-needed
	printf '%s\n' '[commands]' 'upgrade_type = security' 'download_updates = yes' 'apply_updates = yes' \
		"reboot = $reboot" '[emitters]' 'emit_via = stdio' >/etc/dnf/automatic.conf || return 1
	if [ -n "$reboot_window" ]; then
		# dnf-automatic reboots right after it updates, so it updates in the window.
		mkdir -p "/etc/systemd/system/$timer.d" || return 1
		printf '%s\n' '[Timer]' 'OnCalendar=' "OnCalendar=*-*-* $reboot_window:00" 'RandomizedDelaySec=0' \
			>"/etc/systemd/system/$timer.d/displacer.conf" || return 1
		systemctl daemon-reload || return 1
	fi
	systemctl enable --now "$timer"
}
if command -v apt-get >/dev/null 2>&1; then
	apt_updates || die "{{if .HubRole}}the hub{{else}}the agent{{end}} runs, but automatic security updates couldn't be turned on: run this again"
	say "security updates install themselves (unattended-upgrades)${reboot_window:+, rebooting at $reboot_window if one needs it}"
elif command -v dnf >/dev/null 2>&1; then
	dnf_updates || die "{{if .HubRole}}the hub{{else}}the agent{{end}} runs, but automatic security updates couldn't be turned on: run this again"
	say "security updates install themselves (dnf-automatic)${reboot_window:+, rebooting at $reboot_window if one needs it}"
else
	say "warning: no apt or dnf here, so turn on automatic security updates yourself"
fi
