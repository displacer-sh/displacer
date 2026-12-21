#!/usr/bin/env bash
# Checks that two displacer builds still work together: an OLD ref's agent
# (and hub) with the current laptop, then the current agent (and hub) with
# the OLD ref's laptop. Run it against the deployed build before a release.
#
#   scripts/crossversion.sh OLD_REF [direct|hub|both]
#
# OLD_REF is any git ref (a tag, a commit). It is built from a clean
# `git archive` export, so nothing in the working tree leaks in. The current
# tree is built as it is. In each direction the script
#   1. starts an agent (direct mode) or a hub and an egress-only agent
#      (hub mode) and pairs the laptop with `machine add`,
#   2. brings up a small compose project with a named volume and a service
#      built from source,
#   3. shifts the volume-backed service to the agent and back, and checks the
#      data in the volume survived and the built service still answers,
#   4. takes the project down and checks nothing it made remains.
#
# Everything runs in a scratch directory with its own config dirs, on its
# own ports and names. Settings (environment):
#   XV_WORK        scratch directory (default: a new one under $TMPDIR)
#   XV_KEEP=1      keep the scratch directory afterwards
#   XV_AGENT_PORT, XV_HUB_PORT, XV_STUN_PORT, XV_ROUTER_PORT, XV_UI_PORT,
#                  XV_WEB_PORT: the loopback ports it uses (defaults 27443,
#                  27600, 27601, 27580, 27590 and 27081, the project's own)
#   XV_PROJECT     compose project name, also the prefix of node names
#                  (default bxver)
# The Docker engine is whatever DOCKER_HOST (or the usual sockets) names, and
# both builds share it, so node names and the project name must be unused.
# With DOCKER_HOST unset and OrbStack installed, it uses OrbStack's engine.
# Needs bash, go, docker, curl and git.
set -euo pipefail

OLD_REF=${1:?usage: scripts/crossversion.sh OLD_REF [direct|hub|both]}
MODE=${2:-both}
ROOT=$(cd "$(dirname "$0")/.." && pwd)

PROJECT=${XV_PROJECT:-bxver}
AGENT_PORT=${XV_AGENT_PORT:-27443}
HUB_PORT=${XV_HUB_PORT:-27600}
STUN_PORT=${XV_STUN_PORT:-27601}
ROUTER_PORT=${XV_ROUTER_PORT:-27580}
UI_PORT=${XV_UI_PORT:-27590}
WEB_PORT=${XV_WEB_PORT:-27081}
LAPTOP=${PROJECT}laptop
WORK=${XV_WORK:-$(mktemp -d "${TMPDIR:-/tmp}/crossversion.XXXXXX")}
mkdir -p "$WORK"

if [ -z "${DOCKER_HOST:-}" ] && [ -S "$HOME/.orbstack/run/docker.sock" ]; then
	export DOCKER_HOST="unix://$HOME/.orbstack/run/docker.sock"
	export PATH="/Applications/OrbStack.app/Contents/MacOS/xbin:$PATH"
fi

PIDS=()
CONFIG_DIRS=()
NEW_BIN=""
OWN=0 # set once the names are known to be free, so cleanup never removes someone else's
say() { printf '\n== %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

cleanup() {
	local rc=$?
	for d in "${CONFIG_DIRS[@]:-}"; do
		[ -n "$d" ] && [ -n "$NEW_BIN" ] && DISPLACER_CONFIG_DIR=$d "$NEW_BIN" daemon stop >/dev/null 2>&1 || true
	done
	for p in "${PIDS[@]:-}"; do
		[ -n "$p" ] && kill "$p" >/dev/null 2>&1 || true
	done
	wait >/dev/null 2>&1 || true
	[ "$OWN" = 1 ] && remove_leftovers >/dev/null 2>&1 || true
	if [ "${XV_KEEP:-}" = 1 ]; then echo "kept $WORK"; else rm -rf "$WORK"; fi
	exit $rc
}
trap cleanup EXIT

# Only what this project made: its containers by label, its networks, volumes
# and images by name. Never a prune.
leftovers() {
	docker ps -a --filter "label=io.displacer.project=$PROJECT" --format 'container {{.Names}}'
	docker ps -a --filter "name=$PROJECT" --format 'container {{.Names}}'
	docker network ls --filter "name=$PROJECT" --format 'network {{.Name}}'
	docker volume ls --format '{{.Name}}' | grep -- "$PROJECT" | sed 's/^/volume /' || true
	docker images --format '{{.Repository}}:{{.Tag}}' | grep -- "$PROJECT" | sed 's/^/image /' || true
}
remove_leftovers() {
	local kind name
	leftovers | sort -u | while read -r kind name; do
		case $kind in
		container) docker rm -f "$name" ;;
		network) docker network rm "$name" ;;
		volume) docker volume rm "$name" ;;
		image) docker rmi "$name" ;;
		esac
	done
}

build() { # build NAME DIR: displacer from DIR into $WORK/NAME/displacer
	local name=$1 dir=$2 ver=$3
	mkdir -p "$WORK/$name"
	(cd "$dir" && go build -ldflags "-X displacer.sh/displacer/internal/version.Version=$ver" \
		-o "$WORK/$name/displacer" ./cmd/displacer)
}

say "building $OLD_REF (from a clean export) and the current tree"
mkdir -p "$WORK/old-src"
git -C "$ROOT" archive "$OLD_REF" | tar -x -C "$WORK/old-src"
build old "$WORK/old-src" "$OLD_REF"
build new "$ROOT" "current-$(git -C "$ROOT" rev-parse --short HEAD)"
OLD_BIN=$WORK/old/displacer
NEW_BIN=$WORK/new/displacer
"$OLD_BIN" version
"$NEW_BIN" version

[ -z "$(leftovers)" ] || fail "something named $PROJECT already exists in Docker: $(leftovers | sort -u | tr '\n' ' ')"
OWN=1

write_project() { # write_project DIR
	local d=$1
	mkdir -p "$d/web"
	cat >"$d/compose.yaml" <<EOF
name: $PROJECT
services:
  web:
    build: ./web
    ports:
      - "$WEB_PORT:8080"
    volumes:
      - data:/data
volumes:
  data:
EOF
	cat >"$d/web/Dockerfile" <<'EOF'
FROM python:3.13-alpine
COPY app.py /app.py
CMD ["python", "-u", "/app.py"]
EOF
	# Makes a stamp on first start and serves it: the volume's content.
	cat >"$d/web/app.py" <<'EOF'
import os, uuid
from http.server import BaseHTTPRequestHandler, HTTPServer
p = "/data/stamp"
if not os.path.exists(p):
    open(p, "w").write(uuid.uuid4().hex)
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        b = open(p).read().encode()
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b)
    def log_message(self, *a):
        pass
HTTPServer(("", 8080), H).serve_forever()
EOF
}

wait_for() { # wait_for DESCRIPTION FILE PATTERN
	for _ in $(seq 1 60); do
		grep -q -- "$3" "$2" 2>/dev/null && return 0
		sleep 0.5
	done
	fail "$1: no '$3' in $2 after 30s"
}

stamp() { # the stamp the built service serves, retried while a move settles
	for _ in $(seq 1 30); do
		if s=$(curl -fsS --max-time 3 "http://127.0.0.1:$WEB_PORT/" 2>/dev/null) && [ -n "$s" ]; then
			printf '%s' "$s"
			return 0
		fi
		sleep 1
	done
	fail "the built service doesn't answer on 127.0.0.1:$WEB_PORT"
}

# run_case TITLE AGENT_BIN LAPTOP_BIN MODE
run_case() {
	local title=$1 abin=$2 lbin=$3 mode=$4
	local dir="$WORK/$mode-$RANDOM" agent=${PROJECT}agent target
	say "$title ($mode)"
	mkdir -p "$dir/agent" "$dir/cli" "$dir/hub"
	CONFIG_DIRS+=("$dir/cli")
	# The laptop's daemon makes its team of one from git's user.email, which a
	# fresh CI runner doesn't have: give it one here, for both builds.
	local lenv=(DISPLACER_CONFIG_DIR="$dir/cli" DISPLACER_NODE="$LAPTOP"
		DISPLACER_ROUTER_LISTEN="127.0.0.1:$ROUTER_PORT" DISPLACER_UI_LISTEN="127.0.0.1:$UI_PORT"
		GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0="$PROJECT@example.com")
	local alog="$dir/agent.log" addr words agent_pid hub_pid=""

	if [ "$mode" = hub ]; then
		DISPLACER_CONFIG_DIR="$dir/hub" "$abin" hub --listen "127.0.0.1:$HUB_PORT" \
			--stun "127.0.0.1:$STUN_PORT" --state "$dir/hub" >"$dir/hub.log" 2>&1 &
		hub_pid=$!
		PIDS+=($hub_pid)
		wait_for "hub" "$dir/hub.log" "displacer hub join"
		local token
		token=$(cat "$dir/hub/token")
		DISPLACER_CONFIG_DIR="$dir/agent" "$abin" agent --listen "" --name "$agent" --state "$dir/agent" \
			--hub "127.0.0.1:$HUB_PORT" --hub-token "$token" >"$alog" 2>&1 &
		agent_pid=$!
		PIDS+=($agent_pid)
		addr="hub:$agent"
		env "${lenv[@]}" "$lbin" hub join "127.0.0.1:$HUB_PORT" "$token"
	else
		DISPLACER_CONFIG_DIR="$dir/agent" "$abin" agent --listen "127.0.0.1:$AGENT_PORT" --name "$agent" \
			--state "$dir/agent" >"$alog" 2>&1 &
		agent_pid=$!
		PIDS+=($agent_pid)
		addr="127.0.0.1:$AGENT_PORT"
	fi
	wait_for "agent" "$alog" "displacer machine add"
	local code
	code=$(grep -o "machine add $agent [^ ]* [^ ]*" "$alog" | awk '{print $5}')
	words=$(awk '/shows these words/ {f=1; next} f && NF {print; exit}' "$alog" | xargs)
	[ -n "$code" ] && [ -n "$words" ] || fail "couldn't read the join code and words from $alog"

	local added
	added=$(env "${lenv[@]}" "$lbin" machine add -y "$agent" "$addr" "$code" 2>&1) || fail "machine add: $added"
	echo "$added" | grep -q "$words" || fail "the words differ: agent printed '$words', laptop showed: $added"
	echo "paired $agent ($addr), words match: $words"

	write_project "$dir/proj"
	cd "$dir/proj"
	env "${lenv[@]}" "$lbin" up
	local before after
	before=$(stamp)
	echo "stamp before: $before"
	target=$agent
	env "${lenv[@]}" "$lbin" shift web "$target"
	after=$(stamp)
	[ "$after" = "$before" ] || fail "the volume's data changed on the way to $target: $before -> $after"
	env "${lenv[@]}" "$lbin" ps --all || true
	docker ps --format '{{.Names}}' | grep -q "$PROJECT.*web" || fail "no web container is running after the shift"
	env "${lenv[@]}" "$lbin" shift web local
	after=$(stamp)
	[ "$after" = "$before" ] || fail "the volume's data changed on the way back: $before -> $after"
	echo "stamp after the round trip: $after (same)"

	env "${lenv[@]}" "$lbin" down
	env "${lenv[@]}" "$lbin" daemon stop || true
	kill "$agent_pid" 2>/dev/null || true
	wait "$agent_pid" 2>/dev/null || true
	if [ -n "$hub_pid" ]; then
		kill "$hub_pid" 2>/dev/null || true
		wait "$hub_pid" 2>/dev/null || true
	fi
	cd "$ROOT"

	# down keeps volumes and built images on purpose. Anything else is a leak.
	local left
	left=$(leftovers | grep -v '^volume \|^image ' || true)
	[ -z "$left" ] || fail "left behind after down: $(echo "$left" | tr '\n' ' ')"
	remove_leftovers
	left=$(leftovers)
	[ -z "$left" ] || fail "couldn't remove: $(echo "$left" | tr '\n' ' ')"
	echo "ok: $title ($mode)"
}

modes=()
case $MODE in
direct | hub) modes=("$MODE") ;;
both) modes=(direct hub) ;;
*) fail "mode is direct, hub or both" ;;
esac
for m in "${modes[@]}"; do
	run_case "old agent ($OLD_REF), current laptop" "$OLD_BIN" "$NEW_BIN" "$m"
	run_case "current agent, old laptop ($OLD_REF)" "$NEW_BIN" "$OLD_BIN" "$m"
done
say "all cases passed against $OLD_REF"
