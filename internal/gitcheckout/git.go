package gitcheckout

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// git runs the git binary for one repo. The token goes in the
// environment as an Authorization header for the clone URL's site only
// (http.<site>.extraHeader), never in arguments, which every local user's
// ps can read, and never into git's credential store.
type git struct {
	bin       string
	protocols string // GIT_ALLOW_PROTOCOL
}

// run runs git with args in dir and returns its trimmed stdout. Credential
// helpers, hooks, prompts and the system config are off, and only
// g.protocols are allowed. The error carries git's stderr with the token,
// raw and base64, masked.
func (g git) run(ctx context.Context, dir string, tok wire.RepoToken, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, g.bin, append([]string{"-c", "credential.helper=", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=",
		"GIT_ALLOW_PROTOCOL="+g.protocols, "GIT_CONFIG_NOSYSTEM=1")
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok.Token))
	if tok.Token != "" {
		if site, ok := siteOf(tok.CloneURL); ok {
			cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http."+site+".extraHeader",
				"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
		}
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if tok.Token != "" {
			msg = strings.ReplaceAll(strings.ReplaceAll(msg, tok.Token, "***"), basic, "***")
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// siteOf is the scheme and host of an https clone URL, as git matches
// http.<url>.* settings.
func siteOf(cloneURL string) (string, bool) {
	u, err := url.Parse(cloneURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", false
	}
	return "https://" + u.Host + "/", true
}

// lsRemote returns the SHA branch points at in the remote.
func (g git) lsRemote(ctx context.Context, dir string, tok wire.RepoToken) (string, error) {
	out, err := g.run(ctx, dir, tok, "ls-remote", "--", tok.CloneURL, "refs/heads/"+tok.Branch)
	if err != nil {
		return "", err
	}
	sha, _, _ := strings.Cut(out, "\t")
	if !shaRE.MatchString(sha) {
		return "", fmt.Errorf("%s has no branch %s", tok.Repo, tok.Branch)
	}
	return sha, nil
}

// fetch makes dir's work tree the branch's tip, one commit deep, and
// returns the SHA it checked out.
func (g git) fetch(ctx context.Context, dir string, tok wire.RepoToken) (string, error) {
	if _, err := os.Stat(dir + "/.git"); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if _, err := g.run(ctx, dir, tok, "init", "--quiet"); err != nil {
			return "", err
		}
	}
	ref := "refs/remotes/origin/" + tok.Branch
	if _, err := g.run(ctx, dir, tok, "fetch", "--quiet", "--depth=1", "--no-tags", "--force", "--",
		tok.CloneURL, "+refs/heads/"+tok.Branch+":"+ref); err != nil {
		return "", err
	}
	if _, err := g.run(ctx, dir, tok, "checkout", "--quiet", "--force", "--detach", ref); err != nil {
		return "", err
	}
	if _, err := g.run(ctx, dir, tok, "clean", "-ffdq"); err != nil {
		return "", err
	}
	return g.head(ctx, dir)
}

// head is the SHA checked out in dir, "" if none. A dir without its own
// .git isn't a checkout yet, and git isn't run there at all, since it
// would find an enclosing repository and report that one's HEAD.
func (g git) head(ctx context.Context, dir string) (string, error) {
	if _, err := os.Stat(dir + "/.git"); err != nil {
		return "", nil
	}
	return g.run(ctx, dir, wire.RepoToken{}, "rev-parse", "--verify", "--quiet", "HEAD")
}

// shaRE matches a full SHA-1 or SHA-256 object name. branchRE is the
// first check on a branch name: no leading dash or slash, nothing a shell
// or refspec would read specially.
var (
	shaRE    = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	branchRE = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,199}$`)
)

// validBranch keeps a branch name the hub sent from being read as an
// option or escaping refs/heads.
func validBranch(b string) bool {
	return branchRE.MatchString(b) && !strings.Contains(b, "..") && !strings.HasSuffix(b, ".lock") &&
		!strings.HasSuffix(b, "/") && !strings.Contains(b, "//")
}
