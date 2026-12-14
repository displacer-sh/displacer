package demo

import (
	"encoding/json"
	"net/http"
)

// Actions registers the routes only a daemon has (the team's actions, which
// the real daemon serves beside daemon.Routes): in the demo each answers
// that the demo changes nothing.
func (b *Backend) Actions(mux *http.ServeMux) {
	for _, p := range []string{"POST /v1/team/join", "POST /v1/team/leave", "POST /v1/team/move"} {
		mux.HandleFunc(p, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": errDemo.Error()})
		})
	}
}
