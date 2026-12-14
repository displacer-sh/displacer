// Package instance works out which instance of a project a compose file
// belongs to.
//
// A project has one base and any number of overlays. The base is the
// compose file in a plain directory or in a git repository's main
// worktree. An overlay is the same compose file in a linked git worktree
// of that repository: it shares the base's project name, runs only the
// services its branch changed, and reaches the base's services for the
// rest. [Resolve] reads a compose file's [Identity] from git, and [ID]
// and [Identity.Hostname] give the names an instance runs under.
// [OverlayFiles] and [WorktreeInstances] list a base's worktrees.
//
// Git is run as the git binary, read-only and without taking the index
// lock.
package instance
