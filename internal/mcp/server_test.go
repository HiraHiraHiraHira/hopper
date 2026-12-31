package mcp

import (
	"encoding/json"
	"testing"

	"hopper/internal/config"
	"hopper/internal/inbox"
	"hopper/internal/project"
	"hopper/internal/workflow"
)

func TestMCPHandshakeAndInboxTool(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.InboxDir = tmp + "/inbox"
	cfg.ProjectsDir = tmp + "/projects"
	cfg.RecipesDir = tmp + "/recipes"

	eng := &Engine{
		GetConfig:    func() config.Config { return cfg },
		LoadRecipes:  func() ([]workflow.Recipe, error) { return workflow.LoadAll([]string{cfg.RecipesDir}) },
		InboxStore:   inbox.NewStore(cfg.InboxDir),
		ProjectStore: project.NewStore(cfg.ProjectsDir),
	}

	initResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 1, Method: "initialize"})
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}

	listResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 2, Method: "tools/list"})
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}

	params, _ := json.Marshal(map[string]any{
		"name": "hopper_push_draft",
		"arguments": map[string]any{
			"title":     "Hero Poster Draft",
			"recipe_id": "krea2-turbo-int8",
			"from":      "agent:test",
			"params":    map[string]any{"prompt": "minimalist studio light"},
		},
	})
	callResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 3, Method: "tools/call", Params: params})
	if callResp.Error != nil {
		t.Fatalf("tools/call error: %+v", callResp.Error)
	}
	if eng.InboxStore.PendingCount() != 1 {
		t.Fatalf("expected 1 pending draft after MCP hopper_push_draft")
	}
}
