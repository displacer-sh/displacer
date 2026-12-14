package router

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// shape is a grouping flattened to "project/instance/service" lines.
func shape(ps []listedProject) []string {
	var out []string
	for _, p := range ps {
		for _, in := range p.Instances {
			for _, r := range in.Rows {
				out = append(out, p.Name+"/"+in.Name+"/"+r.Service)
			}
		}
	}
	return out
}

func TestGroupRoutes_Routes_GroupedAndOrdered(t *testing.T) {
	tests := []struct {
		name   string
		routes []Route
		want   []string
	}{
		{"empty", nil, nil},
		{
			"base before worktrees, projects and services by name",
			[]Route{
				{Host: "web.zeta.localhost", Instance: "zeta", Service: "web"},
				{Host: "web.feat-b.shop.localhost", Instance: "shop.feat-b", Service: "web"},
				{Host: "web.shop.localhost", Instance: "shop", Service: "web"},
				{Host: "api.feat-a.shop.localhost", Instance: "shop.feat-a", Service: "api"},
				{Host: "api.shop.localhost", Instance: "shop", Service: "api"},
			},
			[]string{"shop/base/api", "shop/base/web", "shop/feat-a/api", "shop/feat-b/web", "zeta/base/web"},
		},
		{
			"a worktree named base stays apart from the base",
			[]Route{
				{Host: "api.base.shop.localhost", Instance: "shop.base", Service: "api"},
				{Host: "api.shop.localhost", Instance: "shop", Service: "api"},
			},
			[]string{"shop/base/api", "shop/base/api"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := groupRoutes(tt.routes, "")
			if !reflect.DeepEqual(shape(got), tt.want) {
				t.Errorf("got %v, want %v", shape(got), tt.want)
			}
			if len(got) > 0 && !got[0].Instances[0].Base {
				t.Errorf("first instance of %s is not the base", got[0].Name)
			}
		})
	}
}

func TestNotFound_Requests_Answer404Page(t *testing.T) {
	routes := []Route{
		{Host: "api.shop.localhost", Instance: "shop", Service: "api"},
		{Host: "api.feat.shop.localhost", Instance: "shop.feat", Service: "api"},
	}
	tests := []struct {
		name    string
		host    string
		routes  []Route
		want    []string
		notWant []string
	}{
		{
			"lists routes on the request's port",
			"nope.shop.localhost:7480", routes,
			[]string{`href="http://api.shop.localhost:7480/"`, `href="http://api.feat.shop.localhost:7480/"`, "<h2>shop</h2>", ">base</h3>", ">feat</h3>"},
			[]string{"displacer up"},
		},
		{
			"port 80 is left out",
			"nope.shop.localhost:80", routes,
			[]string{`href="http://api.shop.localhost/"`},
			nil,
		},
		{
			"empty state",
			"nope.localhost", nil,
			[]string{"No instance with an HTTP service is running.", "<code>displacer up</code>"},
			[]string{"<section"},
		},
		{
			"host is escaped",
			`<script>x</script>.localhost`, nil,
			[]string{"&lt;script&gt;"},
			[]string{"<script>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			notFound(rec, req, tt.routes)
			if rec.Code != http.StatusNotFound {
				t.Errorf("status %d, want 404", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
				t.Errorf("Content-Type %q", ct)
			}
			body := rec.Body.String()
			for _, s := range tt.want {
				if !strings.Contains(body, s) {
					t.Errorf("body lacks %q", s)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(body, s) {
					t.Errorf("body has %q", s)
				}
			}
		})
	}
}
