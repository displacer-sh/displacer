# Security policy

## Reporting a vulnerability

Please don't open a public issue, pull request or discussion for a security
problem. Report it privately instead:

- **GitHub:** use private vulnerability reporting on this repository. Go to the
  Security tab and choose "Report a vulnerability".
- **Email:** security@displacer.sh

Tell us what you found, how to reproduce it, which version or commit you
tested (`displacer version` prints it) and what an attacker could do with it.
A proof of concept helps but isn't required.

We'll confirm we got your report, keep you updated while we work on a fix, and
credit you when it's announced unless you'd rather we didn't. Please give us
a reasonable time to ship a fix before you share details publicly.

## Scope

Everything in this repository is in scope, including:

- the `displacer` binary in each of its roles: the laptop's daemon, the
  agent on a server, the hub and the control plane
- links between nodes: the TLS tunnel, hole punching, the hub's relay and its
  token check
- the team's signed log, access certificates, the policy checks an agent makes
  and sealed environments
- isolation between people who share a machine: reaching another person's
  containers, logs, volumes or databases
- the daemon's socket, the CLI, the MCP server, the Mac app and its UI
- release signing and agent self-update, once releases exist
- the files in `deploy/`

Some limits are part of the design and aren't vulnerabilities on their own.
The [Security page](https://displacer.sh/docs/security/) lists them. In short:

- Displacer is for development environments, not production.
- Anyone allowed to run containers on a machine is effectively root on it. A
  Compose file can mount the host or the Docker socket.
- A machine you're linked to can reach your laptop's Displacer services.
- Removing someone can't take back secrets they already read.

If you find a way around one of these that the docs don't describe, or a
case where the docs promise more than the code does, please report it.

Problems in a dependency belong with that project, but tell us too if
Displacer is affected.

## Signed releases

There are no releases yet. Once there are, each release's manifest will be
signed with [minisign](https://jedisct1.github.io/minisign/), and the public
key will be published in this repository. Agents check that signature before
they update themselves. Releases are built from this repository's source, so
anyone can check a release against it.
