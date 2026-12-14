// Package team is what an agent keeps of the database servers its team's
// people share, and of the team bases it runs. It's a [Store] over one
// file, shared.json in the agent's state directory, that only the agent
// writes.
//
// The machine's team is the one it joined (see package machine), and
// everyone it admits as a person is on it. [Store.TeamOf] answers with
// that team for any owner, and [Slug] is the short form of a team used in
// keys and container names.
//
// # Shared servers
//
// A shared server is a database server several members of a team use
// instead of running one each. It's named by a [Key]: team, compose
// project and service, so owner A's project demo, service db is team
// acme's demo/db server. A member's project is bound to it by its scoped
// project name ("<owner>.<project>") and service. The bindings are the
// server's references: it runs while any member is bound. Each member has
// a role of their own on it with a password the agent made, and the agent
// keeps the server's superuser password to itself.
//
// # Team bases
//
// A team base runs on the agent from its checkout of the repo's default
// branch, as the project [BaseID] ("team-<team>.<compose project>"). Each
// member's project of the same repo can be joined to it ([Store.BindBase]):
// the member then runs no base of their own on this agent, and their
// service names resolve to the team's containers. A base's database
// servers are shared servers too, marked [Server.Base], on which members
// get a role ([Store.MemberOn]). A joined project counts only while the
// base's team is still the machine's ([Store.BoundBase]).
//
// # Removing a person
//
// When a person is removed, the runtime first drops their roles and
// databases from each server, then their containers, which unbinds them.
// [Store.Forget] then drops whatever bindings of theirs the store still
// holds, and [Store.DropMember] forgets a role once it's gone from the
// server itself. A server that couldn't be reached keeps listing the role,
// so a later purge finds it.
package team
