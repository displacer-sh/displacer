package wire

// SharedParams asks an agent to run Spec as its team's shared server, if
// the owner is on a team there (MUseShared). Database is the server's
// x-displacer.database: the agent gives the owner a role and database of
// their own on it.
type SharedParams struct {
	Spec     ServiceSpec `json:"spec"`
	Engine   string      `json:"engine"`   // postgres
	Database string      `json:"database"` // the compose file's database name: "app"
	User     string      `json:"user"`     // the compose file's superuser: the server runs with it
}

// SharedServer is MUseShared's answer. Team "" means the owner isn't on a
// team here (or can't share this server, Note says why), and the agent
// ran nothing: the caller runs the service as its own.
type SharedServer struct {
	Team     string `json:"team,omitempty"`
	Database string `json:"database,omitempty"` // the owner's database: app__<owner>
	User     string `json:"user,omitempty"`     // the owner's role
	Password string `json:"password,omitempty"` // the role's password
	Note     string `json:"note,omitempty"`
}

// SharedDatabaseParams makes or drops a worktree's database beside the
// owner's own on a shared server (MSharedDatabase), or lists the owner's.
type SharedDatabaseParams struct {
	Project  string `json:"project"`
	Service  string `json:"service"`
	Op       string `json:"op"`                 // create, drop or list
	Instance string `json:"instance,omitempty"` // create: the worktree's instance
	Name     string `json:"name,omitempty"`     // drop: the database, one of the owner's
	Mode     string `json:"mode,omitempty"`     // create: copy or fresh
	// MaxAge (create, copy): how old, in nanoseconds, the snapshot of the
	// owner's database copies come from may be before it is refreshed.
	MaxAge int64 `json:"maxAge,omitempty"`
}

// Shared database operations.
const (
	SharedCreate = "create"
	SharedDrop   = "drop"
	SharedList   = "list"
)

// DBStream names one database to dump or restore (OpDBOut, OpDBIn): on
// the team's shared server for the project's service (Shared: only the
// caller's own databases there), or in the owner's own container for it,
// administered as User with Password (the compose file's, as for exec).
// Main (OpDBOut only) dumps main's database of the team base the
// caller's project is joined to: what a fork's database is a copy of,
// for a member going offline or running their own base.
type DBStream struct {
	Project  string `json:"project"`
	Service  string `json:"service"`
	Database string `json:"database"`
	Shared   bool   `json:"shared,omitempty"`
	Main     bool   `json:"main,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
}

// DBRestored is OpDBIn's answer: the name the database that was there is
// kept under, if it held anything.
type DBRestored struct {
	Kept string `json:"kept,omitempty"`
}

// SharedDatabase is MSharedDatabase's answer.
type SharedDatabase struct {
	Name      string   `json:"name,omitempty"`
	Created   bool     `json:"created,omitempty"`
	Databases []string `json:"databases,omitempty"` // list: the owner's databases
}
