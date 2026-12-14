// Package gitcheckout keeps, on an agent, a checkout of the default branch
// of each repo the agent may fetch.
//
// A [Source] says which repos those are and hands out a short-lived token
// for each. An agent's source is usually the hub it joined, asked over the
// tunnel. A [Manager] asks the source for its repos, then
// for each one asks git where the branch's tip is and, if the checkout
// isn't there yet, makes a shallow fetch over HTTPS with the token and
// checks the tip out. [Manager.Run] does that for every repo at start and
// on a slow poll, and for one repo whenever [Manager.Moved] says its
// branch moved. That signal is only a hint: the tip git reports always
// wins, so a stale or replayed announcement can't move a checkout back.
//
// The package runs nothing from a checkout. It records where each one is
// as a [State], in memory and in Dir/checkouts.json, and tells
// Options.OnUpdate when one changes, for whatever runs from it.
//
// Tokens are handled with care. git gets the token in its environment as
// an Authorization header scoped to the clone URL's https site, never in
// its arguments, where every local user's ps could read it, and never in
// a credential store. Hooks, credential helpers, prompts and the system
// git config are all off, and only the transports in Options.Protocols
// are allowed. Errors have the token masked out.
//
// source.go defines the Source, checkout.go the Manager, git.go how it
// runs git, and repo.go the one check of a repo's name that every side
// shares.
package gitcheckout
