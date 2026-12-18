package daemon

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/release"
)

// signedChannel serves m signed by key at /manifest.json and counts reads.
func signedChannel(t *testing.T, m release.Manifest, key minisign.PrivateKey) (string, *atomic.Int32) {
	t.Helper()
	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	sig := minisign.Sign(key, b)
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			reads.Add(1)
			_, _ = w.Write(b)
		case "/manifest.json.minisig":
			_, _ = w.Write(sig)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/manifest.json", &reads
}

func TestAppUpdates_Channel_OfferAndCache(t *testing.T) {
	pub, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := release.Manifest{Format: release.Format, Version: "0.4.0", Proto: release.Proto, Appcast: "appcast.xml",
		Artifacts: map[string]release.Artifact{}, Notes: []release.Notes{{Version: "0.4", Items: []release.Note{{Title: "New"}}}}}
	url, reads := signedChannel(t, m, priv)
	u := &appUpdates{url: url, keys: []minisign.PublicKey{pub}, every: time.Hour, client: http.DefaultClient}

	got := u.offer(t.Context(), "0.3.2", false)
	if got.Kind != release.OfferMinor || got.Version != "0.4.0" || len(got.Notes) != 1 || !got.Channel {
		t.Fatalf("offer = %+v", got)
	}
	if want := url[:len(url)-len("manifest.json")] + "appcast.xml"; got.Appcast != want {
		t.Errorf("appcast = %q, want %q", got.Appcast, want)
	}
	if p := u.offer(t.Context(), "0.4.0", false); p.Kind != release.OfferNone || p.Appcast != "" {
		t.Errorf("up to date: %+v", p)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("channel read %d times within the interval, want 1", n)
	}
	u.offer(t.Context(), "0.3.2", true)
	if n := reads.Load(); n != 2 {
		t.Errorf("a check read the channel %d times in all, want 2", n)
	}
}

func TestAppUpdates_UntrustedKey_NothingOffered(t *testing.T) {
	pub, _, _ := minisign.GenerateEdDSAKey(nil)
	_, other, _ := minisign.GenerateEdDSAKey(nil)
	url, _ := signedChannel(t, release.Manifest{Format: release.Format, Version: "9.0.0", Artifacts: map[string]release.Artifact{}}, other)
	u := &appUpdates{url: url, keys: []minisign.PublicKey{pub}, every: time.Hour, client: http.DefaultClient}
	got := u.offer(t.Context(), "0.3.2", false)
	if got.Kind != release.OfferNone || got.Error == "" {
		t.Errorf("offer = %+v, want nothing and an error", got)
	}
}

func TestAppUpdates_NoChannel_NothingChecked(t *testing.T) {
	var u *appUpdates
	if got := u.offer(t.Context(), "0.3.2", true); got.Channel || got.Kind != release.OfferNone {
		t.Errorf("offer = %+v", got)
	}
}

func TestAppChannel_Builds_ReleaseDefaultsToPublic(t *testing.T) {
	const set = "https://get.example.com/manifest.json"
	tests := []struct {
		name, url, build, want string
	}{
		{"release build, none set", "", "0.3.3", release.PublicChannel},
		{"dev build, none set", "", "0.3.3-dev.2+gabc1234", ""},
		{"untagged build, none set", "", "0.0.0-dev", ""},
		{"release build, one set", set, "0.3.3", set},
		{"dev build, one set", set, "0.3.3-dev.2+gabc1234", set},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := appChannel(config.Update{URL: tt.url}, tt.build); got != tt.want {
				t.Errorf("appChannel = %q, want %q", got, tt.want)
			}
		})
	}
}
