package config

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/engine"
)

// The default helper image is written twice, as envDefault here and as
// engine.DefaultHelperImage for engines built without a Config.
func TestLoad_Empty_HelperImageIsThePinnedDefault(t *testing.T) {
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Runtime.ProxyImage != engine.DefaultHelperImage {
		t.Errorf("default proxy image %q, want engine.DefaultHelperImage %q", c.Runtime.ProxyImage, engine.DefaultHelperImage)
	}
	if !strings.Contains(engine.DefaultHelperImage, "@sha256:") {
		t.Errorf("default helper image %q isn't pinned by digest", engine.DefaultHelperImage)
	}
}
