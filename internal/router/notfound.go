package router

import (
	"cmp"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net"
	"net/http"
	"slices"
	"strings"
)

// The page is self-contained: its one font (Big Shoulders Display 800, the
// site's display face, OFL: page/LICENSE.txt) travels inside it as a data URL.
var (
	//go:embed page/notfound.html
	notFoundHTML string
	//go:embed page/big-shoulders-display-latin-800-normal.woff2
	displayFont []byte

	notFoundPage = template.Must(template.New("404").Parse(notFoundHTML))
	fontFace     = template.CSS(`@font-face { font-family: "Big Shoulders Display"; font-weight: 800; font-style: normal; font-display: swap; src: url(data:font/woff2;base64,` +
		base64.StdEncoding.EncodeToString(displayFont) + `) format("woff2"); }`)
)

// baseName is how the page names a project's base instance.
const baseName = "base"

// notFoundView is what the 404 page shows.
type notFoundView struct {
	Host      string
	HostParts []string // Host cut after each dot, so it wraps there
	FontFace  template.CSS
	Projects  []listedProject
}

// listedProject is a project on the 404 page, with its instances.
type listedProject struct {
	Name      string
	Instances []listedInstance
}

// listedInstance is an instance on the 404 page, with its routes.
type listedInstance struct {
	Name string // "base", or the worktree's instance name
	Base bool
	Rows []listedRoute
}

// listedRoute is a service's link on the 404 page. URLParts is URL cut
// after each dot, so it wraps there.
type listedRoute struct {
	Service  string
	URL      string
	URLParts []string
}

// notFound answers a Host the router doesn't know with a 404 that lists
// the hostnames it does, each as a link on the port the request came in on.
func notFound(w http.ResponseWriter, req *http.Request, routes []Route) {
	port := ""
	if _, p, err := net.SplitHostPort(req.Host); err == nil && p != "80" {
		port = ":" + p
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = notFoundPage.Execute(w, notFoundView{
		Host:      req.Host,
		HostParts: breakAtDots(req.Host),
		FontFace:  fontFace,
		Projects:  groupRoutes(routes, port),
	})
}

// groupRoutes groups routes by project, then instance: projects by name,
// each project's base first and then its worktrees by name, and each
// instance's services by name. An instance ID is the project for a base
// and "<project>.<instance>" for a worktree (internal/instance).
func groupRoutes(routes []Route, port string) []listedProject {
	var out []listedProject
	for _, rt := range routes {
		project, inst, overlay := strings.Cut(rt.Instance, ".")
		if !overlay {
			inst = baseName
		}
		pi := slices.IndexFunc(out, func(p listedProject) bool { return p.Name == project })
		if pi < 0 {
			out = append(out, listedProject{Name: project})
			pi = len(out) - 1
		}
		p := &out[pi]
		ii := slices.IndexFunc(p.Instances, func(i listedInstance) bool { return i.Name == inst && i.Base == !overlay })
		if ii < 0 {
			p.Instances = append(p.Instances, listedInstance{Name: inst, Base: !overlay})
			ii = len(p.Instances) - 1
		}
		url := "http://" + rt.Host + port + "/"
		p.Instances[ii].Rows = append(p.Instances[ii].Rows, listedRoute{Service: rt.Service, URL: url, URLParts: breakAtDots(url)})
	}
	slices.SortFunc(out, func(a, b listedProject) int { return cmp.Compare(a.Name, b.Name) })
	for _, p := range out {
		slices.SortFunc(p.Instances, func(a, b listedInstance) int {
			if a.Base != b.Base {
				if a.Base {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.Name, b.Name)
		})
		for _, in := range p.Instances {
			slices.SortFunc(in.Rows, func(a, b listedRoute) int {
				return cmp.Or(cmp.Compare(a.Service, b.Service), cmp.Compare(a.URL, b.URL))
			})
		}
	}
	return out
}

// breakAtDots cuts s after each dot, so the page can offer a line break
// there and a long hostname wraps between its labels rather than mid-word.
func breakAtDots(s string) []string {
	return strings.SplitAfter(s, ".")
}
