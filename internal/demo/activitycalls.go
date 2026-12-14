package demo

import "displacer.sh/displacer/internal/controller"

// call is one of the coding agents' MCP tool calls, as their sessions
// would have reported it (a [controller.Call]).
type call struct {
	day         int
	at, inst    string
	tool        string
	args        map[string]any
	result, err string
	ms          int64
}

// calls are feat/billing's failed session and fix/cart-total's live one.
var calls = []call{
	{0, "13:31:20", "shop.feat-billing", "displacer_status", nil, "6 services; api, db forked", "", 180},
	{0, "13:33:02", "shop.feat-billing", "displacer_logs", map[string]any{"service": "api"}, "200 lines", "", 240},
	{0, "13:36:40", "shop.feat-billing", "displacer_logs", map[string]any{"service": "api"}, "200 lines", "", 210},
	{0, "13:40:11", "shop.feat-billing", "displacer_status", nil, "6 services; api, db forked", "", 160},
	{0, "13:44:57", "shop.feat-billing", "displacer_logs", map[string]any{"service": "db"}, "200 lines", "", 230},
	{0, "13:49:30", "shop.feat-billing", "displacer_status", nil, "6 services; api, db forked", "", 170},
	{0, "13:51:14", "shop.feat-billing", "displacer_redeploy", map[string]any{"service": "api"}, "",
		"api: exited 1 · 4 restarts: panic: billing: STRIPE_WEBHOOK_SECRET is not set", 34100},
	{0, "13:51:50", "shop.feat-billing", "displacer_logs", map[string]any{"service": "api"}, "200 lines", "", 260},

	{0, "13:58:30", "shop.fix-cart-total", "displacer_need", map[string]any{"service": "db", "intent": "edit"}, "db forked on devbox", "", 15200},
	{0, "14:02:10", "shop.fix-cart-total", "displacer_status", nil, "5 services; db forked", "", 150},
}

// callEvents are the calls as the daemon publishes them.
func callEvents(at func(day int, hms string) controller.Event) []controller.Event {
	out := make([]controller.Event, 0, len(calls))
	for _, c := range calls {
		e := at(c.day, c.at)
		e.Project = c.inst
		e.Call = &controller.Call{Agent: callers[c.inst], Tool: c.tool, Args: c.args, Result: c.result, Error: c.err, Ms: c.ms}
		e.Message = "coding agent " + callers[c.inst] + " called " + c.tool
		out = append(out, e)
	}
	return out
}

// callers are the agents whose sessions made the calls, by instance.
var callers = map[string]string{"shop.feat-billing": "claude-code", "shop.fix-cart-total": "cursor"}
