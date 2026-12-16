package clickhouse

import (
	"net/url"
	"strings"
)

// rewriteHTTP points an http(s) URL's database parameter at to. Only
// ClickHouse's HTTP ports say the URL is ClickHouse's; any other http URL
// is somebody else's.
func rewriteHTTP(value, from, to string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return value, false
	}
	if p := u.Port(); p != "8123" && p != "8443" {
		return value, false
	}
	parts := strings.Split(u.RawQuery, "&")
	found := false
	for i, p := range parts {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k != "database" {
			continue
		}
		if dec, err := url.QueryUnescape(v); err == nil && dec == from {
			parts[i] = k + "=" + url.QueryEscape(to)
			found = true
		}
	}
	if !found {
		return value, false
	}
	u.RawQuery = strings.Join(parts, "&")
	return u.String(), true
}
