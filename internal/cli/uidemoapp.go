package cli

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/demo"
)

// serveAppDemo serves the app's UI (a built ui/dist) over a demo world: the
// daemon's own socket handlers (daemon.Routes) over the world's state, and
// the UI's files, any path that isn't one answered with index.html. It's
// for building the UI in a browser and for its Playwright tests, and is
// read only. It serves until ctx ends, then shuts the server down and
// waits for what it started.
func serveAppDemo(ctx context.Context, ln net.Listener, w demo.World, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		_ = ln.Close()
		return errors.New("no built UI in " + dir + ": run `make ui`")
	}
	b := demo.NewBackend(w)
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { b.Run(ctx) })
	defer wg.Wait()
	defer cancel()

	mux := http.NewServeMux()
	daemon.Routes(mux, b)
	b.Actions(mux)
	mux.Handle("/", spaFiles(dir))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	wg.Go(func() {
		<-ctx.Done()
		sctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		_ = srv.Shutdown(sctx)
	})
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// appCSP is the Content-Security-Policy the Mac app serves the UI under
// (AppRoutes.csp in macos/), so a page that breaks it fails here too.
const appCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'"

// spaFiles serves dir's files, and index.html for a path that names none,
// so the UI's own routes load it.
func spaFiles(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", appCSP)
		p := path.Clean("/" + r.URL.Path)
		if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil || fi.IsDir() {
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
}
