package registry

import (
	"strings"

	"github.com/distribution/reference"
)

// CanonicalRef is ref as Docker names it once pulled: "postgres",
// "postgres:latest" and "docker.io/library/postgres:latest" are all
// "postgres:latest". A ref that doesn't parse is returned as is.
func CanonicalRef(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ref
	}
	return reference.FamiliarString(reference.TagNameOnly(named))
}

// HubNamespace is the Docker Hub account a ref would be pulled from
// ("library" for official images), or "" if it names another registry or
// doesn't parse.
func HubNamespace(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil || reference.Domain(named) != "docker.io" {
		return ""
	}
	ns, _, _ := strings.Cut(reference.Path(named), "/")
	return ns
}
