package gitcheckout

import "displacer.sh/displacer/internal/trust"

// ValidRepo reports whether s is a GitHub repo's full name, "owner/name".
// Every side of a checkout uses this one check, [trust.ValidRepo], so the
// agent, the team's signed records and whatever hands out tokens agree on
// what a repo is. A repo's name is always safe as a directory under the
// checkouts' Dir.
func ValidRepo(s string) bool { return trust.ValidRepo(s) }

// validBranch keeps a branch name from being read as an option or
// escaping refs/heads, as [trust.ValidBranch] says.
func validBranch(b string) bool { return trust.ValidBranch(b) }
