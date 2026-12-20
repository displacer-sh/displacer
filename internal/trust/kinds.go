package trust

import (
	"errors"
	"fmt"
	"slices"
)

// Record kinds, as [Record.Kind] carries them. Each has a body type below
// and a version in schemas. [KindMinBuild] is in build.go, [KindTeamName]
// in teamname.go.
const (
	KindTeam          = "team"
	KindAdminAdd      = "admin.add"
	KindAdminRemove   = "admin.remove"
	KindControlKey    = "control.key"
	KindControlRemove = "control.remove"
	KindPersonAdd     = "person.add"
	KindPersonRole    = "person.role"
	KindPersonRemove  = "person.remove"
	KindDeviceAdd     = "device.add"
	KindDeviceRevoke  = "device.revoke"
	KindMachineAdd    = "machine.add"
	KindMachineTags   = "machine.tags"
	KindMachineRemove = "machine.remove"
	KindPolicy        = "policy"
	KindEnvSet        = "env.set"
	KindEnvRemove     = "env.remove"
)

// TeamBody starts a team's log and pins its root key.
type TeamBody struct {
	Name string    `json:"name"`
	Root PublicKey `json:"root"`
}

// AdminBody makes Key an admin key for Person (admin.add), or stops it
// being one (admin.remove).
type AdminBody struct {
	Person string    `json:"person"`
	Key    PublicKey `json:"key"`
}

// ControlKeyBody lets Key sign certificates.
type ControlKeyBody struct {
	Key PublicKey `json:"key"`
}

// ControlRemoveBody stops the control key whose [PublicKey.ID] is Key
// signing certificates.
type ControlRemoveBody struct {
	Key string `json:"key"`
}

// PersonAddBody adds a person. ID comes from [NewID], Identity is a
// lowercase email or "github:login" (see [ValidIdentity]) and Role is one of
// the Role constants.
type PersonAddBody struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Identity string `json:"identity"`
	Role     string `json:"role"`
}

// PersonRoleBody changes a person's role.
type PersonRoleBody struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

// PersonRemoveBody removes a person, their devices and their admin keys.
type PersonRemoveBody struct {
	ID string `json:"id"`
}

// DeviceAddBody enrolls a person's device. TLS is the fingerprint of the
// device's TLS certificate.
type DeviceAddBody struct {
	ID     string    `json:"id"`
	Person string    `json:"person"`
	Key    PublicKey `json:"key"`
	TLS    string    `json:"tls"`
	Name   string    `json:"name"`
}

// DeviceRevokeBody revokes a device.
type DeviceRevokeBody struct {
	ID string `json:"id"`
}

// MachineAddBody enrolls a machine. TLS is the fingerprint of the
// machine's TLS certificate.
type MachineAddBody struct {
	Name string    `json:"name"`
	Key  PublicKey `json:"key"`
	TLS  string    `json:"tls"`
	Tags []string  `json:"tags"`
	// Optional holds what an older build may skip. Readers take it from
	// the record with [DecodeOptional]; DecodeBody leaves it nil.
	Optional *MachineAddOptional `json:"optional,omitempty"`
}

// MachineAddOptional is what machine.add carries that older builds skip.
type MachineAddOptional struct {
	// Addr is where the machine listens (host:port), as the admin who
	// added it reached it, so every laptop in the team can reach it
	// directly. "" for a machine reached only through the hub.
	Addr string `json:"addr,omitempty"`
}

// MachineTagsBody replaces a machine's tags.
type MachineTagsBody struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// MachineRemoveBody removes a machine.
type MachineRemoveBody struct {
	Name string `json:"name"`
}

// PolicyBody replaces the team's policy. Document is the policy as the
// policy package parses it. trust stores it without parsing.
type PolicyBody struct {
	Document string `json:"document"`
}

// EnvSetBody creates or updates an environment: where it may run, and the
// sealed envelope its values are in. The envelope itself isn't in the log.
type EnvSetBody struct {
	Name string `json:"name"`
	// MachineTags says which machines may get the environment: those with
	// any of these tags, or every machine when it's empty. trust only
	// records it. Whoever seals the envelope picks recipients by it.
	MachineTags []string `json:"machineTags"`
	// Laptops says whether devices may get it too.
	Laptops bool `json:"laptops"`
	// Recipients are the key IDs the envelope's data key is sealed to,
	// sorted and without repeats.
	Recipients []string `json:"recipients"`
	// Version is the envelope's version, above any the name has had.
	Version uint64 `json:"version"`
	// SHA256 is the envelope's hash in hex, as the sealed package computes
	// it, so a node can tell the envelope it's sent is the one signed for.
	SHA256 string `json:"sha256"`
}

// EnvRemoveBody removes an environment.
type EnvRemoveBody struct {
	Name string `json:"name"`
}

// Validate checks the fields on their own. [State.Apply] checks them
// against the team. Every body type's Validate works the same way.
func (b TeamBody) Validate() error {
	if err := checkName("team name", b.Name); err != nil {
		return err
	}
	if err := b.Root.Validate(); err != nil {
		return fmt.Errorf("root key: %w", err)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b AdminBody) Validate() error {
	if err := checkID("person", b.Person); err != nil {
		return err
	}
	if err := b.Key.Validate(); err != nil {
		return fmt.Errorf("admin key: %w", err)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b ControlKeyBody) Validate() error {
	if err := b.Key.Validate(); err != nil {
		return fmt.Errorf("control key: %w", err)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b ControlRemoveBody) Validate() error { return checkID("control key", b.Key) }

// Validate checks the body's fields on their own.
func (b PersonAddBody) Validate() error {
	if err := checkID("person", b.ID); err != nil {
		return err
	}
	if err := checkName("person name", b.Name); err != nil {
		return err
	}
	if !ValidIdentity(b.Identity) {
		return fmt.Errorf("identity %q is not a lowercase email or github:login", b.Identity)
	}
	if !ValidRole(b.Role) {
		return fmt.Errorf("role %q is not owner, admin, member or viewer", b.Role)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b PersonRoleBody) Validate() error {
	if err := checkID("person", b.ID); err != nil {
		return err
	}
	if !ValidRole(b.Role) {
		return fmt.Errorf("role %q is not owner, admin, member or viewer", b.Role)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b PersonRemoveBody) Validate() error { return checkID("person", b.ID) }

// Validate checks the body's fields on their own.
func (b DeviceAddBody) Validate() error {
	if err := checkID("device", b.ID); err != nil {
		return err
	}
	if err := checkID("person", b.Person); err != nil {
		return err
	}
	if err := b.Key.Validate(); err != nil {
		return fmt.Errorf("device key: %w", err)
	}
	if err := checkTLS(b.TLS); err != nil {
		return err
	}
	return checkName("device name", b.Name)
}

// Validate checks the body's fields on their own.
func (b DeviceRevokeBody) Validate() error { return checkID("device", b.ID) }

// Validate checks the body's fields on their own.
func (b MachineAddBody) Validate() error {
	if !ValidMachineName(b.Name) {
		return fmt.Errorf("machine name %q is not valid", b.Name)
	}
	if err := b.Key.Validate(); err != nil {
		return fmt.Errorf("machine key: %w", err)
	}
	if err := checkTLS(b.TLS); err != nil {
		return err
	}
	return checkTags(b.Tags)
}

// Validate checks the body's fields on their own.
func (b MachineTagsBody) Validate() error {
	if !ValidMachineName(b.Name) {
		return fmt.Errorf("machine name %q is not valid", b.Name)
	}
	return checkTags(b.Tags)
}

// Validate checks the body's fields on their own.
func (b MachineRemoveBody) Validate() error {
	if !ValidMachineName(b.Name) {
		return fmt.Errorf("machine name %q is not valid", b.Name)
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b PolicyBody) Validate() error {
	if b.Document == "" {
		return errors.New("policy document is empty")
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b EnvSetBody) Validate() error {
	if !ValidEnvName(b.Name) {
		return fmt.Errorf("environment name %q is not valid", b.Name)
	}
	if err := checkTags(b.MachineTags); err != nil {
		return err
	}
	if len(b.Recipients) == 0 {
		return errors.New("environment has no recipients")
	}
	for _, id := range b.Recipients {
		if err := checkID("recipient", id); err != nil {
			return err
		}
	}
	if !slices.IsSorted(b.Recipients) || hasDuplicate(b.Recipients) {
		return errors.New("recipients must be sorted and not repeat")
	}
	if b.Version == 0 {
		return errors.New("envelope version must be at least 1")
	}
	if !ValidTLS(b.SHA256) {
		return errors.New("envelope sha256 is not 64 lowercase hex digits")
	}
	return nil
}

// Validate checks the body's fields on their own.
func (b EnvRemoveBody) Validate() error {
	if !ValidEnvName(b.Name) {
		return fmt.Errorf("environment name %q is not valid", b.Name)
	}
	return nil
}
