package compose

import "fmt"

// checkAliases refuses a container_name that is another service's name or
// another service's container_name: two containers would answer to it.
func checkAliases(p *Project) error {
	owner := map[string]string{}
	for _, name := range p.SortedNames() {
		owner[name] = name
	}
	for _, name := range p.SortedNames() {
		for _, a := range p.Services[name].Aliases {
			if o, ok := owner[a]; ok && o != name {
				return fmt.Errorf("service %s: container_name %s is also %s's name", name, a, o)
			}
			owner[a] = name
		}
	}
	return nil
}
