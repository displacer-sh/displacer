package engine

// RunTagVar marks the processes of one command run through [Attacher]: the
// command gets it with a value of its own, and so does everything the
// command starts. Neither a terminal's hangup nor a closed exec stream
// stops a command in a container, so an engine finds a cancelled run's
// processes by it and stops them.
const RunTagVar = "DISPLACER_RUN"

// StopRunScript is a shell script that stops the processes whose
// environment carries RunTagVar=$1, as /proc shows them: SIGTERM, then
// SIGKILL to what is left five seconds later. It fails when it can't read
// PID 1's environment, which means it can't see any. It needs sh, tr and grep,
// and to run in the run's process namespace with leave to read other
// users' /proc/PID/environ (root with CAP_SYS_PTRACE). Its own processes
// carry no tag, so it never stops itself.
const StopRunScript = `tagged() {
	for p in /proc/[0-9]*; do
		if tr '\0' '\n' <"$p/environ" 2>/dev/null | grep -qx "` + RunTagVar + `=$1"; then
			echo "${p#/proc/}"
		fi
	done
}
if ! tr '\0' '\n' </proc/1/environ >/dev/null 2>&1; then
	echo "can't read the processes' environments" >&2
	exit 1
fi
pids=$(tagged "$1")
[ -z "$pids" ] && exit 0
kill -TERM $pids 2>/dev/null
for i in 1 2 3 4 5; do
	sleep 1
	pids=$(tagged "$1")
	[ -z "$pids" ] && exit 0
done
kill -KILL $pids 2>/dev/null
exit 0`
