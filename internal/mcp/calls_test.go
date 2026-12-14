package mcp

import (
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestOutcome_Results_TextOrError(t *testing.T) {
	text := func(s string, isErr bool) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}, IsError: isErr}
	}
	tests := []struct {
		name        string
		res         mcp.Result
		err         error
		result, bad string
	}{
		{name: "a result", res: text("6 services", false), result: "6 services"},
		{name: "a tool error", res: text("exited 1", true), bad: "exited 1"},
		{name: "a protocol error", err: errors.New("no project"), bad: "no project"},
		{name: "nothing", res: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, e := outcome(tt.res, tt.err)
			if r != tt.result || e != tt.bad {
				t.Errorf("got %q %q, want %q %q", r, e, tt.result, tt.bad)
			}
		})
	}
}
