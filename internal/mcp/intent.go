package mcp

import (
	"context"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"displacer.sh/displacer/internal/controller"
)

// Hints for clients' permission prompts. Reading changes nothing. Moving
// services keeps their data and addresses, so it isn't destructive.
// Offline and online move a project's services all at once, so they're
// marked destructive.
var (
	readOnly   = &mcp.ToolAnnotations{ReadOnlyHint: true}
	moves      = &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true}
	redeploys  = &mcp.ToolAnnotations{DestructiveHint: ptr(false)}
	everything = &mcp.ToolAnnotations{DestructiveHint: ptr(true)}
)

// ptr returns a pointer to v, for the annotations' optional fields.
func ptr[T any](v T) *T { return &v }

// needArgs are displacer_need's arguments.
type needArgs struct {
	where
	Service string `json:"service" jsonschema:"Service name from the compose file."`
	Intent  string `json:"intent" jsonschema:"edit, debug or loadtest."`
}

// applyArgs are displacer_apply's arguments.
type applyArgs struct {
	where
	IDs []string `json:"ids" jsonschema:"Advice IDs from displacer_advice, or [\"all\"]."`
}

// addIntentTools adds the tools that let an agent say what it is doing
// and take displacer's advice, rather than pick nodes itself.
func addIntentTools(s *mcp.Server, t tools) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_need",
		Description: "Say what you are about to do with a service and let displacer shift it. " +
			"`edit` or `debug`: it runs on this machine built from this checkout (in a git worktree, a fork of it), " +
			"so your changes and a debugger reach it. `loadtest`: it gets room of its own off this machine " +
			"(its own server instead of the team's shared one, else a fork or a move to the server), so the test " +
			"neither slows this machine nor disturbs teammates. Addresses don't change. Call displacer_done when " +
			"finished. Blocks until healthy.",
		InputSchema: intentSchema(),
		Annotations: moves,
	}, handler(t, t.need))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "displacer_done",
		Description: "Put a service back as it was before displacer_need (unfork it, move it back, or return it to the team's shared server).",
		Annotations: moves,
	}, handler(t, t.done))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_advice",
		Description: "What displacer would change about where this project's services run, each with an ID and a " +
			"reason: in a worktree, services its branch changed to fork (and forks to redeploy or drop); data " +
			"stores running on this machine to move to the server; services marked prefer: remote; and, when " +
			"this machine is short of memory, its biggest movable services. Services in use via displacer_need " +
			"are left alone. Apply with displacer_apply.",
		Annotations: readOnly,
	}, handler(t, t.advice))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_apply",
		Description: "Carry out advice items from displacer_advice by ID, or [\"all\"]. Forks and redeploys go " +
			"together as displacer_sync does them. Moves keep data and addresses. Blocks until healthy.",
		Annotations: moves,
	}, handler(t, t.apply))
}

// intentSchema derives displacer_need's input schema and limits intent to
// the known intents. It panics if the schema can't be derived, which can
// only be a programming error since the argument type is fixed.
func intentSchema() any {
	s, err := jsonschema.For[needArgs](nil)
	if err != nil {
		panic(err)
	}
	p := s.Properties["intent"]
	p.Enum = []any{controller.IntentEdit, controller.IntentDebug, controller.IntentLoadTest}
	return s
}

func (t tools) need(ctx context.Context, proj string, a needArgs) (string, error) {
	r, err := t.cl.Need(ctx, proj, a.Service, a.Intent)
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

// done ends a need: the daemon takes the intent "done" as putting the
// service back.
func (t tools) done(ctx context.Context, proj string, a serviceArgs) (string, error) {
	r, err := t.cl.Need(ctx, proj, a.Service, "done")
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

func (t tools) advice(ctx context.Context, proj string, _ statusArgs) (string, error) {
	items, err := t.cl.Advice(ctx, proj)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "nothing to advise: every service is where it should be", nil
	}
	return jsonText(items), nil
}

func (t tools) apply(ctx context.Context, proj string, a applyArgs) (string, error) {
	if len(a.IDs) == 0 {
		return "", fmt.Errorf("give advice IDs from displacer_advice, or [\"all\"]")
	}
	r, err := t.cl.Apply(ctx, proj, a.IDs)
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}
