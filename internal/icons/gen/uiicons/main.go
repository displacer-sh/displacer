// Command uiicons writes the app's UI's icon modules from internal/icons'
// icon set and internal/marks' makers' marks (`make ui-icons`):
//
//	go run ./internal/icons/gen/uiicons -out ui/src/icons
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"displacer.sh/displacer/internal/icons"
	"displacer.sh/displacer/internal/marks"
)

func main() {
	out := flag.String("out", "ui/src/icons", "the folder to write gen.ts and brands.ts in")
	flag.Parse()
	for name, gen := range map[string]func() ([]byte, error){"gen.ts": icons.TS, "brands.ts": marks.BrandsTS} {
		b, err := gen()
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil { //nolint:gosec // a source file, read by the build
			log.Fatal(err)
		}
	}
}
