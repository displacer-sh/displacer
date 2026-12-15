package daemon

import "displacer.sh/displacer/internal/controller"

// What a coding agent is doing, as its last call through displacer says.
// Several agents often share one checkout, so their instance and branch
// can't tell them apart; what each last asked displacer for can.

// doing is what call c says its agent is at, in a few words: "editing
// api", "running its branch". It is "" for a call that changes nothing
// (status, logs, advice) and for one that failed, which leave what the
// agent was doing as it was.
func doing(c controller.Call) string {
	if c.Error != "" {
		return ""
	}
	svc, _ := c.Args["service"].(string)
	on := func(verb string) string {
		if svc == "" {
			return ""
		}
		return verb + " " + svc
	}
	switch c.Tool {
	case "displacer_need":
		intent, _ := c.Args["intent"].(string)
		switch intent {
		case "edit":
			return on("editing")
		case "debug":
			return on("debugging")
		case "loadtest":
			return on("load-testing")
		}
		return on("working on")
	case "displacer_done":
		return on("done with")
	case "displacer_sync":
		return "running its branch"
	case "displacer_fork":
		return on("running its own")
	case "displacer_unfork":
		return on("back on the base's")
	case "displacer_shift":
		return on("moving")
	case "displacer_redeploy":
		return on("redeploying")
	case "displacer_offline":
		return "getting ready to go offline"
	case "displacer_online":
		return "back online"
	case "displacer_apply":
		return "applying advice"
	}
	return ""
}

// noteDoing records what agent id is doing, if s says anything.
func (b *codingBook) noteDoing(id int, s string) {
	if s == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if a, ok := b.m[id]; ok {
		a.Doing = s
		b.m[id] = a
	}
}
