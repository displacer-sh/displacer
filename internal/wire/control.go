package wire

import (
	"encoding/json"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// The control plane's methods. Devices and machines call them on a control
// node, which knows callers only by their TLS certificate; nothing in the
// params says who the caller is. Each comment says who may call the method,
// then its params and result.
const (
	// MCtlInfo: anyone, CtlInfoParams -> CtlInfo.
	MCtlInfo = "ctl.info"
	// MCtlSync: a team's devices and machines, CtlSyncParams -> CtlRecords.
	MCtlSync = "ctl.sync"
	// MCtlAppend: CtlAppendParams -> CtlAppendResult. A team's first record
	// from anyone; later ones from its current devices.
	MCtlAppend = "ctl.append"
	// MCtlCert: a team's devices and machines, CtlCertParams -> trust.Cert.
	MCtlCert = "ctl.cert"
	// MCtlEnroll: anyone with a one-time code, CtlEnrollParams ->
	// CtlEnrollResult.
	MCtlEnroll = "ctl.enroll"
	// MCtlEnrollStatus: the enrolling certificate only,
	// CtlEnrollStatusParams -> CtlEnrollStatus.
	MCtlEnrollStatus = "ctl.enroll.status"
	// MCtlPending: admins, CtlTeamParams -> []CtlEnrollment.
	MCtlPending = "ctl.pending"
	// MCtlResolve: admins, CtlResolveParams -> CtlEnrollStatus.
	MCtlResolve = "ctl.resolve"
	// MCtlInvite: admins, CtlInviteParams -> CtlInvite.
	MCtlInvite = "ctl.invite"
	// MCtlEnvGet: a team's devices and machines, CtlEnvGetParams ->
	// CtlEnvelope.
	MCtlEnvGet = "ctl.env.get"
	// MCtlEnvPut: admins, CtlEnvPutParams -> nothing.
	MCtlEnvPut = "ctl.env.put"
	// MCtlAuditAdd: a team's devices and machines, CtlAuditAddParams ->
	// nothing.
	MCtlAuditAdd = "ctl.audit.add"
	// MCtlAuditList: admins, CtlAuditListParams -> []CtlAuditEntry.
	MCtlAuditList = "ctl.audit.list"
	// MCtlRecords: control plane -> device or machine, CtlRecords ->
	// nothing. New records, best effort and possibly out of order: a node
	// that sees a gap calls MCtlSync.
	MCtlRecords = "ctl.records"
)

// Enrollment kinds and statuses, as internal/controlstore names them.
const (
	// CtlKindDevice is a person's laptop.
	CtlKindDevice = "device"
	// CtlKindMachine is a server running an agent.
	CtlKindMachine = "machine"

	// CtlPending is a request waiting for an admin.
	CtlPending = "pending"
	// CtlApproved is a request an admin approved.
	CtlApproved = "approved"
	// CtlRefused is a request an admin refused.
	CtlRefused = "refused"
	// CtlExpired is a request nobody answered in time.
	CtlExpired = "expired"
)

// CtlInfoParams asks whether the control plane serves Team, if set.
type CtlInfoParams struct {
	Team string `json:"team,omitempty"`
}

// CtlInfo is a control plane's public key and name, and whether it serves
// the team asked about.
type CtlInfo struct {
	Name   string          `json:"name"`
	Key    trust.PublicKey `json:"key"`
	KeyID  string          `json:"keyID"`
	Serves bool            `json:"serves,omitempty"`
}

// CtlTeamParams names a team.
type CtlTeamParams struct {
	Team string `json:"team"`
}

// CtlSyncParams asks for a team's records with seq greater than After.
type CtlSyncParams struct {
	Team  string `json:"team"`
	After uint64 `json:"after"`
}

// CtlRecords is records of one team, in order.
type CtlRecords struct {
	Team    string         `json:"team"`
	Records []trust.Record `json:"records"`
}

// CtlAppendParams is one signed record to append.
type CtlAppendParams struct {
	Record trust.Record `json:"record"`
}

// CtlAppendResult is the team's head after the append.
type CtlAppendResult struct {
	Seq  uint64 `json:"seq"`
	Hash string `json:"hash"`
}

// CtlCertParams asks for a certificate for the caller in Team. Build is
// the caller's displacer release (version.Version), which the control
// plane checks against the team's minimum build. Older callers leave it
// out. A control plane from before it existed refuses the field, so
// control.Client asks again without it.
type CtlCertParams struct {
	Team  string `json:"team"`
	Build string `json:"build,omitempty"`
}

// CtlEnrollParams is an unknown node asking to join Team with a one-time
// code. Kind is CtlKindDevice or CtlKindMachine; Key is the node's trust
// key. Its TLS fingerprint is the one it connected with.
type CtlEnrollParams struct {
	Team string          `json:"team"`
	Code string          `json:"code"`
	Kind string          `json:"kind"`
	Key  trust.PublicKey `json:"key"`
	Name string          `json:"name"`
}

// CtlEnrollResult is the request's ID and the six words both screens show.
type CtlEnrollResult struct {
	ID    int64    `json:"id"`
	Words []string `json:"words"`
}

// CtlEnrollStatusParams asks after an enrollment request.
type CtlEnrollStatusParams struct {
	ID int64 `json:"id"`
}

// CtlEnrollStatus is CtlPending, CtlApproved, CtlRefused or CtlExpired.
type CtlEnrollStatus struct {
	Status string `json:"status"`
}

// CtlEnrollment is a pending request, for an admin to approve.
type CtlEnrollment struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Key       trust.PublicKey `json:"key"`
	TLS       string          `json:"tls"`
	Name      string          `json:"name"`
	Words     []string        `json:"words"`
	Requested time.Time       `json:"requested"`
	// Person is who a device invite was for; empty for machines.
	Person string `json:"person,omitempty"`
}

// CtlResolveParams approves or refuses an enrollment. Approving needs
// Record: the admin-signed device.add or machine.add for the request's key
// and TLS fingerprint.
type CtlResolveParams struct {
	ID     int64         `json:"id"`
	Status string        `json:"status"` // CtlApproved or CtlRefused
	Record *trust.Record `json:"record,omitempty"`
}

// CtlInviteParams makes a one-time code. A device invite names the person
// (ID and identity) it is for; a machine invite may name the machine.
// TTL 0 is 24 hours; at most 7 days.
type CtlInviteParams struct {
	Team     string        `json:"team"`
	Kind     string        `json:"kind"`
	PersonID string        `json:"personID,omitempty"`
	Identity string        `json:"identity,omitempty"`
	Name     string        `json:"name,omitempty"`
	TTL      time.Duration `json:"ttl,omitempty"`
}

// CtlInvite is the code, returned once, and when it expires.
type CtlInvite struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// CtlEnvGetParams asks for an environment's latest envelope.
type CtlEnvGetParams struct {
	Team string `json:"team"`
	Env  string `json:"env"`
}

// CtlEnvelope is an environment's sealed.Envelope as JSON. Check its
// Hash against the team's env.set record before opening it.
type CtlEnvelope struct {
	Env      string          `json:"env"`
	Version  uint64          `json:"version"`
	Envelope json.RawMessage `json:"envelope"`
}

// CtlEnvPutParams stores an envelope whose hash and version the team's
// current env.set record for Env already carries.
type CtlEnvPutParams struct {
	Team     string          `json:"team"`
	Env      string          `json:"env"`
	Version  uint64          `json:"version"`
	Envelope json.RawMessage `json:"envelope"`
}

// CtlAuditAddParams is something a node reports for the audit log. Detail
// is JSON and must hold no secret values.
type CtlAuditAddParams struct {
	Team   string          `json:"team"`
	Action string          `json:"action"`
	Detail json.RawMessage `json:"detail,omitempty"`
}

// CtlAuditListParams asks for a team's audit entries at or after Since.
// Limit 0 is 100; at most 1000.
type CtlAuditListParams struct {
	Team  string    `json:"team"`
	Since time.Time `json:"since"`
	Limit int       `json:"limit,omitempty"`
}

// CtlAuditEntry is one line of a team's audit log.
type CtlAuditEntry struct {
	ID     int64           `json:"id"`
	Time   time.Time       `json:"time"`
	Actor  string          `json:"actor"`
	Action string          `json:"action"`
	Detail json.RawMessage `json:"detail,omitempty"`
}
