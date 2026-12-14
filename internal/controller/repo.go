package controller

import (
	"net/url"
	"os/exec"
	"strings"
)

// gitHubRepo is the owner/name of dir's origin remote, if it is a GitHub
// URL (https, ssh or scp-like); "" otherwise.
func gitHubRepo(dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return repoOfURL(strings.TrimSpace(string(out)))
}

// repoOfURL is the owner/name of a GitHub remote URL, or "".
func repoOfURL(raw string) string {
	path := ""
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		if !strings.EqualFold(u.Hostname(), "github.com") {
			return ""
		}
		path = u.Path
	} else if host, p, ok := strings.Cut(raw, ":"); ok && (host == "github.com" || strings.HasSuffix(host, "@github.com")) {
		path = p
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(path, ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
