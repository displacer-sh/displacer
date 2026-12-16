package daemon

import "displacer.sh/displacer/internal/controller"

// mapHome is which way the project's offline switch goes: "online" when
// a service of the base or a running worktree came home from a server
// (it remembers where: Away), else "offline" when one of them runs on
// another machine, else "": everything is here already.
func mapHome(src mapInputs) string {
	away, elsewhere := false, false
	look := func(st controller.Status, overlay bool) {
		for _, s := range st.Services {
			if overlay && !s.Forked {
				continue
			}
			away = away || s.Away != ""
			elsewhere = elsewhere || (s.Placement != "" && s.Placement != src.in.Node)
		}
	}
	look(src.base, false)
	for _, ov := range src.overlays {
		if ov.State == controller.StateUp {
			look(ov, true)
		}
	}
	switch {
	case away:
		return "online"
	case elsewhere:
		return "offline"
	}
	return ""
}
