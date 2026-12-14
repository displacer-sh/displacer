package gitcheckout

import "regexp"

// repoRE matches GitHub's owner and repo name characters and lengths.
var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidRepo reports whether s is a GitHub repo's full name, "owner/name".
// Every side of a checkout uses this one check, so the agent and whatever
// hands out its tokens agree on what a repo is. A name ending in "." is
// refused, which also rules out "." and "..", so a repo's name is always
// safe as a directory under the checkouts' Dir.
func ValidRepo(s string) bool { return repoRE.MatchString(s) && s[len(s)-1] != '.' }
