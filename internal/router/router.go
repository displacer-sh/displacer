package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// Route is one hostname and how to reach what it serves.
type Route struct {
	Host     string // "api.feat-login.demo.localhost": lowercase, no port
	Instance string // the instance ID, for messages
	Service  string
	Port     int // the container port
	// Dial connects to the service's container port wherever it runs.
	Dial func(ctx context.Context) (net.Conn, error)
}

// Routes returns the current routing table. It is called for every request
// and every new upstream connection, so it should be cheap.
type Routes func() []Route

// Router serves HTTP by Host header. It implements http.Handler.
type Router struct {
	routes Routes
	log    *slog.Logger
	proxy  *httputil.ReverseProxy
}

// New makes a router over a routing table. A nil log means slog.Default.
//
// The proxy's upstream address is the request's hostname, which the
// transport's dial resolves to a route, so idle connections are pooled per
// hostname. The service sees the Host it was called by.
func New(routes Routes, log *slog.Logger) *Router {
	if log == nil {
		log = slog.Default()
	}
	r := &Router{routes: routes, log: log}
	tr := &http.Transport{
		DialContext:         r.dial,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   false, // services speak HTTP/1.1 (and upgrade to WebSocket)
	}
	r.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			host := normalize(pr.In.Host)
			pr.SetURL(&url.URL{Scheme: "http", Host: host})
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
		},
		Transport:    tr,
		ErrorHandler: r.upstreamError,
		ErrorLog:     slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	return r
}

// ServeHTTP proxies a request to the service its Host names, or answers
// with the 404 page.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if _, ok := Lookup(r.routes(), req.Host); !ok {
		notFound(w, req, r.routes())
		return
	}
	r.proxy.ServeHTTP(w, req)
}

// dial is the transport's DialContext: addr is "<hostname>:80".
func (r *Router) dial(ctx context.Context, _, addr string) (net.Conn, error) {
	rt, ok := Lookup(r.routes(), addr)
	if !ok {
		return nil, fmt.Errorf("no route for %s", addr)
	}
	return rt.Dial(ctx)
}

// upstreamError answers 502 when the service can't be reached, and logs
// it. A cancelled request means the client went away, so it gets nothing.
func (r *Router) upstreamError(w http.ResponseWriter, req *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	rt, _ := Lookup(r.routes(), req.Host)
	r.log.Warn("host router: upstream failed", "host", req.Host, "instance", rt.Instance, "service", rt.Service, "err", err)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_, _ = fmt.Fprintf(w, "displacer: %s of %s isn't answering on port %d: %v\n", rt.Service, rt.Instance, rt.Port, err)
}

// Lookup finds the route for a Host header (or a dial address): the port,
// a trailing dot and case are ignored.
func Lookup(routes []Route, host string) (Route, bool) {
	h := normalize(host)
	for _, rt := range routes {
		if rt.Host == h {
			return rt, true
		}
	}
	return Route{}, false
}

// normalize strips a port and a trailing dot and lowercases.
func normalize(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// Serve listens on addr and serves until ctx is done.
func (r *Router) Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return r.ServeListener(ctx, ln)
}

// ServeListener serves on ln until ctx is done, then shuts down, giving
// open requests a few seconds. WebSockets are closed with the listener.
func (r *Router) ServeListener(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{Handler: r, ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		_ = srv.Close()
	}()
	err := srv.Serve(ln)
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
