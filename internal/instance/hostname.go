package instance

import "strings"

// Hostname is svc's name under the host router: "<service>.<project>.localhost"
// for the base, "<service>.<instance>.<project>.localhost" for an overlay.
// Each part is made a DNS label (lowercase letters, digits and dashes), so
// a service named "web_ui" is "web-ui". Browsers and curl resolve
// *.localhost to loopback with no DNS setup.
func (id Identity) Hostname(svc string) string {
	parts := []string{Label(svc)}
	if id.Instance != "" {
		parts = append(parts, Label(id.Instance))
	}
	return strings.Join(append(parts, Label(id.Project), "localhost"), ".")
}

// Label turns a name into a DNS label: lowercase, with every character
// other than a letter, digit or dash replaced by a dash.
func Label(s string) string {
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			b[i] = '-'
		}
	}
	return string(b)
}
