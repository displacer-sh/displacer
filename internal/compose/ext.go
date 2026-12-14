package compose

import (
	"fmt"

	"github.com/compose-spec/compose-go/v2/types"
)

// getExt decodes the x-displacer extension into target.
func getExt(exts types.Extensions, target any) error {
	if _, err := exts.Get(extKey, target); err != nil {
		return fmt.Errorf("%s: %w", extKey, err)
	}
	return nil
}
