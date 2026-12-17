// Package provision makes a new server join a team on its first start with
// nobody at its console and no inbound port.
//
// `displacer machine new NAME` makes a [Credential] on the laptop and
// renders it with [UserData], as cloud-init user-data for a new VM or a
// shell script to run as root on a server that already exists. Either
// form writes the agent's env file, its systemd unit and an install
// script, then runs the script. The script downloads displacer, checks its
// minisign signature with openssl against the release keys written into
// it ([ReleaseKey]), installs it, starts the agent and turns on the OS's
// own security updates. The agent starts with the credential in
// DISPLACER_AGENT_PROVISION, connects out to the hub as NAME and waits.
// The laptop that made it reaches the agent through the hub and adds it,
// as `displacer machine add` does.
//
// This adds no new way to trust a node. The credential's code is the
// agent's one-time join code. The tunnel's handshake has each side prove
// it holds the code without sending it, and binds that proof to both TLS
// certificates. So the laptop adds only an agent that knows the code, and
// the agent takes a team's log only from a node that knows it. That proof
// stands in for the six words a person would otherwise compare. The
// credential also names the team's root key, so the agent refuses any
// other team's log, even from someone who learned the code.
//
// A credential is used once. Once the agent is in a team it drops the code
// and ignores DISPLACER_AGENT_PROVISION, and the laptop never signs for
// that name again. Both sides refuse an expired credential. Nothing about
// a credential goes in the team's log, so one that's never used leaves no
// record.
//
// `displacer hub new` uses the same install script for a hub
// ([HubUserData]). A hub joins no team, so its user-data holds no
// credential: only the hub's token, made on the laptop so the laptop can
// join the hub as soon as it's up.
//
// credential.go holds the credential's format, keys.go the release keys as
// the script reads them, and userdata.go renders the templates under
// templates/.
package provision
