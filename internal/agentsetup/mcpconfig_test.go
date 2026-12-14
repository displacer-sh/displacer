package agentsetup

import (
	"encoding/json"
	"testing"
)

func TestGeminiContext_FileNames_AddsAGENTSOnce(t *testing.T) {
	tests := []struct{ old, want string }{
		{`{}`, `["AGENTS.md","GEMINI.md"]`},
		{`{"context":{"fileName":"CONTEXT.md"}}`, `["AGENTS.md","CONTEXT.md"]`},
		{`{"context":{"fileName":["GEMINI.md","AGENTS.md"]}}`, `["GEMINI.md","AGENTS.md"]`},
		{`{"context":{"fileName":"AGENTS.md"}}`, `"AGENTS.md"`},
	}
	for _, tt := range tests {
		t.Run(tt.old, func(t *testing.T) {
			got, err := geminiContext([]byte(tt.old))
			if err != nil {
				t.Fatal(err)
			}
			doc, _ := object(got)
			ctx, _ := doc["context"].(map[string]any)
			raw, _ := json.Marshal(ctx["fileName"])
			b := string(raw)
			if b != tt.want {
				t.Errorf("fileName = %s, want %s", b, tt.want)
			}
		})
	}
}
