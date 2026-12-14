package daemon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"
)

func TestPrefsApply_Changes_Expected(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 10, 4, 5, 600, time.UTC)
	list := func(s ...string) *[]string { return &s }
	tests := []struct {
		name   string
		start  []string
		change PrefsChange
		want   []string
		looked bool
	}{
		{"pin appends", []string{"shop"}, PrefsChange{Pin: "atlas"}, []string{"shop", "atlas"}, false},
		{"pin twice keeps one", []string{"shop"}, PrefsChange{Pin: "shop"}, []string{"shop"}, false},
		{"unpin removes", []string{"shop", "atlas", "pantry"}, PrefsChange{Unpin: "atlas"}, []string{"shop", "pantry"}, false},
		{"dismiss keeps the pins", []string{"shop"}, PrefsChange{Dismiss: "map-worktrees"}, []string{"shop"}, false},
		{"unpin unknown changes nothing", []string{"shop"}, PrefsChange{Unpin: "ledger"}, []string{"shop"}, false},
		{"reorder replaces, dropping repeats", []string{"shop", "atlas"}, PrefsChange{Pinned: list("atlas", "shop", "atlas", "")}, []string{"atlas", "shop"}, false},
		{"looked stamps now", nil, PrefsChange{Looked: LookedNow}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Prefs{Pinned: tt.start}.apply(tt.change, now)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(p.Pinned, tt.want) {
				t.Fatalf("pinned = %v, want %v", p.Pinned, tt.want)
			}
			if tt.looked != !p.LastLooked.IsZero() || (tt.looked && !p.LastLooked.Equal(now.Truncate(time.Second))) {
				t.Fatalf("last looked = %v", p.LastLooked)
			}
		})
	}
}

func TestPrefsApply_NameWithSpaces_Refused(t *testing.T) {
	t.Parallel()
	if _, err := (Prefs{}).apply(PrefsChange{Pin: " shop"}, time.Now()); err == nil {
		t.Fatal("a name with a leading space was pinned")
	}
}

// Pins set through the socket's routes are kept in prefs.json and read
// back by Pinned, as the sidebar reads them; the file is the person's only.
func TestPrefsRoutes_PinUnpin_PersistedAndRead(t *testing.T) {
	d := testDaemon(t)
	mux := http.NewServeMux()
	prefsRoutes(mux, d)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	if got := d.Pinned(); len(got) != 0 {
		t.Fatalf("fresh pins = %v", got)
	}
	for _, body := range []string{`{"pin":"shop"}`, `{"pin":"atlas"}`, `{"pin":"pantry"}`, `{"unpin":"atlas"}`, `{"looked":true}`} {
		resp, err := http.Post(ts.URL+"/v1/prefs", "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s: %s", body, resp.Status)
		}
	}
	if got := d.Pinned(); !slices.Equal(got, []string{"shop", "pantry"}) {
		t.Fatalf("pinned = %v", got)
	}
	p, err := d.Prefs()
	if err != nil || p.LastLooked.IsZero() {
		t.Fatalf("prefs = %+v, %v", p, err)
	}
	fi, err := os.Stat(d.prefsPath())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("prefs.json: %v %v", fi, err)
	}
	if err := d.SetPin("atlas", true); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(ts.URL + "/v1/prefs")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if !bytes.Contains(buf.Bytes(), []byte(`"pinned":["shop","pantry","atlas"]`)) {
		t.Fatalf("GET /v1/prefs = %s", buf.String())
	}
}

func TestPrefsRoutes_BadBody_BadRequest(t *testing.T) {
	d := testDaemon(t)
	mux := http.NewServeMux()
	prefsRoutes(mux, d)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/prefs", bytes.NewBufferString("{")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}
