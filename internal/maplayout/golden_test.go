package maplayout

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata golden files")

func TestDebugSVG_Scenarios_MatchGolden(t *testing.T) {
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			var trails []Trail
			if sc.name == "many" {
				for _, mv := range [][2]string{{"api.fb", "build"}, {"web.main", "h2"}} {
					tr, err := MoveTrail(r, mv[0], mv[1], Options{})
					if err != nil {
						t.Fatal(err)
					}
					trails = append(trails, tr)
				}
			}
			got := DebugSVG(r, 60, trails...)
			path := filepath.Join("testdata", sc.name+".svg")
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs from golden (run with -update and look at it)", path)
			}
		})
	}
}
