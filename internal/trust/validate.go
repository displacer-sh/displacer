package trust

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"unicode"
)

// Roles a person may hold.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleViewer = "viewer"
)

// ValidRole reports whether s is one of the four roles.
func ValidRole(s string) bool {
	switch s {
	case RoleOwner, RoleAdmin, RoleMember, RoleViewer:
		return true
	}
	return false
}

var (
	idRE       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hex64RE    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	tagRE      = regexp.MustCompile(`^[a-z0-9:._-]{1,100}$`)
	machineRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	envRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	emailRE    = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	githubRE   = regexp.MustCompile(`^github:[a-z0-9][a-z0-9-]{0,38}$`)
	maxNameLen = 200
)

// ValidID reports whether s is an ID as NewID and PublicKey.ID make them:
// 32 lowercase hex digits.
func ValidID(s string) bool { return idRE.MatchString(s) }

// ValidTLS reports whether s is a TLS certificate fingerprint: 64
// lowercase hex digits, as tunnel.Fingerprint makes them.
func ValidTLS(s string) bool { return hex64RE.MatchString(s) }

// ValidTag reports whether s is a machine tag such as "env:dev".
func ValidTag(s string) bool { return tagRE.MatchString(s) }

// ValidMachineName reports whether s can name a machine. Machine names are
// node names, so they follow the same rule.
func ValidMachineName(s string) bool { return machineRE.MatchString(s) }

// ValidEnvName reports whether s can name an environment.
func ValidEnvName(s string) bool { return envRE.MatchString(s) }

// ValidIdentity reports whether s is a lowercase email address or
// "github:<login>" in lowercase.
func ValidIdentity(s string) bool {
	return len(s) <= 254 && (emailRE.MatchString(s) || githubRE.MatchString(s))
}

// checkName refuses empty, overlong or unprintable display names, which
// are shown in terminals and the web UI.
func checkName(field, s string) error {
	if s == "" {
		return fmt.Errorf("%s is empty", field)
	}
	if len(s) > maxNameLen {
		return fmt.Errorf("%s is longer than %d bytes", field, maxNameLen)
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return fmt.Errorf("%s has an unprintable character", field)
		}
	}
	return nil
}

func checkID(field, s string) error {
	if !ValidID(s) {
		return fmt.Errorf("%s %q is not 32 hex digits", field, s)
	}
	return nil
}

func checkTLS(s string) error {
	if !ValidTLS(s) {
		return errors.New("TLS fingerprint is not 64 lowercase hex digits")
	}
	return nil
}

func checkTags(tags []string) error {
	for _, t := range tags {
		if !ValidTag(t) {
			return fmt.Errorf("tag %q is not [a-z0-9:._-]+", t)
		}
	}
	if hasDuplicate(tags) {
		return errors.New("tags repeat")
	}
	return nil
}

func hasDuplicate(s []string) bool {
	c := slices.Clone(s)
	slices.Sort(c)
	return len(slices.Compact(c)) != len(s)
}
