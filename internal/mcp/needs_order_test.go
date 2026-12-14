package mcp

import (
	"fmt"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/controller"
)

// TestNeeds_ManyServices_ListedByName lists needs on many services. Both
// the status and the brief name them in order, not in map order, so the
// same status reads the same each time.
func TestNeeds_ManyServices_ListedByName(t *testing.T) {
	st := controller.Status{Needs: map[string]controller.Need{}}
	var want []string
	for i := range 12 {
		svc := fmt.Sprintf("svc%02d", i)
		st.Needs[svc] = controller.Need{Intent: "edit"}
		want = append(want, svc)
	}
	for name, out := range map[string]func(controller.Status) string{"status": formatStatus, "brief": Brief} {
		for range 5 {
			text := out(st)
			last := -1
			for _, svc := range want {
				i := strings.Index(text, "edit: "+svc+" ")
				if i < last {
					t.Fatalf("%s lists %s out of order:\n%s", name, svc, text)
				}
				last = i
			}
		}
	}
}
