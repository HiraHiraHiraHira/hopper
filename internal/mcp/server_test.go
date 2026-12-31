package mcp

import (
	"encoding/json"
	"testing"

	"hopper/internal/config"
	"hopper/internal/gpu"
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

	inboxStore := inbox.NewStore(cfg.InboxDir)
	projStore := project.NewStore(cfg.ProjectsDir)
	q := gpu.NewQueue(
		func() config.Config { return cfg },
		func() []workflow.Recipe { return nil },
		inboxStore,
		projStore,
		nil,
	)

	eng := &Engine{
		GetConfig:    func() config.Config { return cfg },
		LoadRecipes:  func() ([]workflow.Recipe, error) { return workflow.LoadAll([]string{cfg.RecipesDir}) },
		InboxStore:   inboxStore,
		ProjectStore: projStore,
		Queue:        q,
	}

	initResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 1, Method: "initialize"})
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}

	listResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 2, Method: "tools/list"})
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}
	toolNames := map[string]bool{}
	if resMap, ok := listResp.Result.(map[string]any); ok {
		if defs, ok := resMap["tools"].([]toolDef); ok {
			for _, d := range defs {
				toolNames[d.Name] = true
			}
		}
	}
	for _, want := range []string{"hopper_run_recipe", "hopper_run_runner", "hopper_release_vram", "hopper_push_draft"} {
		if !toolNames[want] {
			t.Fatalf("expected tool %q in tools/list", want)
		}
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

	// Verify hopper_run_runner fails cleanly for unconfigured runner ID
	badRunner, _ := json.Marshal(map[string]any{
		"name":      "hopper_run_runner",
		"arguments": map[string]any{"runner_id": "nonexistent-runner"},
	})
	badResp := eng.Handle(rpcRequest{JSONRPC: "2.0", ID: 4, Method: "tools/call", Params: badRunner})
	if badResp.Error != nil {
		t.Fatalf("expected tool-level isError rather than RPC error: %+v", badResp.Error)
	}
	resMap, _ := badResp.Result.(map[string]any)
	if isErr, _ := resMap["isError"].(bool); !isErr {
		t.Fatalf("expected isError=true for unknown runner")
	}
}
