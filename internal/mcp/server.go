package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"hopper/internal/catalog"
	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/gpu"
	"hopper/internal/inbox"
	"hopper/internal/ingest"
	"hopper/internal/project"
	"hopper/internal/workflow"
)

// ServerVersion is reported in MCP initialize serverInfo and can be overridden via -ldflags.
var ServerVersion = "0.1.4"

// Engine wires Hopper's shared core stores into the native Go MCP stdio server.
type Engine struct {
	GetConfig    func() config.Config
	LoadRecipes  func() ([]workflow.Recipe, error)
	InboxStore   *inbox.Store
	ProjectStore *project.Store
	Queue        *gpu.Queue
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ServeStdio runs a standard JSON-RPC 2.0 MCP server over stdin/stdout (zero third-party deps).
func ServeStdio(in io.Reader, out io.Writer, eng *Engine) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				ID:      nil,
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
			continue
		}
		resp := eng.Handle(req)
		if req.ID != nil {
			_ = enc.Encode(resp)
		}
	}
	return scanner.Err()
}

// Handle dispatches a single JSON-RPC 2.0 MCP request (also directly unit-testable).
func (e *Engine) Handle(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]any{
					"tools": map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "hopper",
					"version": ServerVersion,
				},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: err.Error()}}
		}
		payload, isErr := e.callTool(p.Name, p.Arguments)
		raw, _ := json.MarshalIndent(payload, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": string(raw)},
				},
				"isError": isErr,
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (e *Engine) callTool(name string, args map[string]any) (any, bool) {
	if args == nil {
		args = map[string]any{}
	}
	cfg := e.GetConfig()

	switch name {
	case "hopper_status":
		gpuSt, procs := gpu.QueryGPU(cfg.MinFreeVRAMMiB)
		recipes, _ := e.LoadRecipes()
		snap := gpu.QueueSnapshot{}
		if e.Queue != nil {
			snap = e.Queue.Snapshot()
		}
		return map[string]any{
			"comfy_url":     cfg.ComfyURL,
			"comfy_online":  comfy.NewClient(cfg.ComfyURL).Ping(),
			"gpu":           gpuSt,
			"gpu_processes": procs,
			"recipes_count": len(recipes),
			"runners_count": len(cfg.Runners),
			"pending_inbox": e.InboxStore.PendingCount(),
			"queue_running": snap.Running != nil,
			"queue_pending": len(snap.Pending),
		}, false

	case "hopper_list_recipes":
		recipes, err := e.LoadRecipes()
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		type summary struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Category    string   `json:"category"`
			MediaKind   string   `json:"media_kind"`
			Arch        string   `json:"arch,omitempty"`
			Description string   `json:"description,omitempty"`
			Fields      []string `json:"fields"`
			Source      string   `json:"source"`
		}
		list := make([]summary, 0, len(recipes))
		for _, r := range recipes {
			fkeys := make([]string, 0, len(r.Schema.Fields))
			for _, f := range r.Schema.Fields {
				fkeys = append(fkeys, f.Key)
			}
			list = append(list, summary{
				ID:          r.Schema.ID,
				Name:        r.Schema.Name,
				Category:    r.Schema.Category,
				MediaKind:   r.Schema.MediaKind,
				Arch:        r.Schema.Arch,
				Description: r.Schema.Description,
				Fields:      fkeys,
				Source:      r.Source,
			})
		}
		return map[string]any{"recipes": list, "runners": cfg.Runners}, false

	case "hopper_get_recipe":
		id := strArg(args, "recipe_id")
		recipes, _ := e.LoadRecipes()
		for _, r := range recipes {
			if r.Schema.ID == id {
				return map[string]any{"schema": r.Schema, "source": r.Source}, false
			}
		}
		return map[string]any{"error": fmt.Sprintf("recipe %q not found", id)}, true

	case "hopper_register_recipe":
		rawSchema, _ := json.Marshal(args["schema"])
		var sc workflow.Schema
		if err := json.Unmarshal(rawSchema, &sc); err != nil || sc.ID == "" {
			return map[string]any{"error": "valid schema with non-empty id is required"}, true
		}
		wf, ok := args["workflow_api"].(map[string]any)
		if !ok || len(wf) == 0 {
			return map[string]any{"error": "workflow_api ComfyUI graph object is required"}, true
		}
		requireApproval, _ := args["require_approval"].(bool)
		if requireApproval {
			it, err := e.InboxStore.Push(inbox.Item{
				Kind:             "recipe_proposal",
				Title:            "新配方提案：" + sc.Name,
				From:             strOr(args, "from", "agent"),
				Note:             strArg(args, "note"),
				RecipeID:         sc.ID,
				ProposedSchema:   &sc,
				ProposedWorkflow: wf,
			})
			if err != nil {
				return map[string]any{"error": err.Error()}, true
			}
			return map[string]any{"queued_for_approval": true, "inbox_item": it}, false
		}
		if sc.Author == "" {
			sc.Author = "agent"
		}
		rec, err := workflow.SaveRecipe(cfg.RecipesDir, sc, wf)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"registered": true, "id": rec.Schema.ID, "dir": rec.Dir}, false

	case "hopper_push_draft":
		params, _ := args["params"].(map[string]any)
		it, err := e.InboxStore.Push(inbox.Item{
			Kind:          "draft",
			Title:         strArg(args, "title"),
			From:          strOr(args, "from", "agent"),
			Note:          strArg(args, "note"),
			RecipeID:      strArg(args, "recipe_id"),
			ProjectSlug:   strArg(args, "project_slug"),
			SourceAssetID: strArg(args, "source_asset_id"),
			Params:        params,
		})
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"pushed": true, "item": it}, false

	case "hopper_list_inbox":
		status := strOr(args, "status", "all")
		items, err := e.InboxStore.List(status)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"items": items, "count": len(items)}, false

	case "hopper_run_recipe":
		if e.Queue == nil {
			return map[string]any{"error": "execution queue unavailable"}, true
		}
		recipeID := strArg(args, "recipe_id")
		if recipeID == "" {
			return map[string]any{"error": "recipe_id is required"}, true
		}
		params, _ := args["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		relAfter, _ := args["release_vram_after"].(bool)
		_, doneCh := e.Queue.Enqueue(gpu.JobRequest{
			Kind:             "recipe",
			RecipeID:         recipeID,
			Title:            strOr(args, "title", recipeID),
			Params:           params,
			ProjectSlug:      strArg(args, "project_slug"),
			SourceAssetID:    strArg(args, "source_asset_id"),
			CreatedBy:        strOr(args, "from", "agent:mcp"),
			ReleaseVRAMAfter: relAfter,
		})
		result := <-doneCh
		if result.Status != "done" {
			return map[string]any{"ok": false, "job": result}, true
		}
		return map[string]any{"ok": true, "job": result}, false

	case "hopper_run_runner":
		if e.Queue == nil {
			return map[string]any{"error": "execution queue unavailable"}, true
		}
		runnerID := strArg(args, "runner_id")
		if runnerID == "" {
			return map[string]any{"error": "runner_id is required"}, true
		}
		params, _ := args["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		_, doneCh := e.Queue.Enqueue(gpu.JobRequest{
			Kind:          "runner",
			RunnerID:      runnerID,
			Title:         strOr(args, "title", runnerID),
			Params:        params,
			ProjectSlug:   strArg(args, "project_slug"),
			SourceAssetID: strArg(args, "source_asset_id"),
			CreatedBy:     strOr(args, "from", "agent:mcp"),
		})
		result := <-doneCh
		if result.Status != "done" {
			return map[string]any{"ok": false, "job": result}, true
		}
		return map[string]any{"ok": true, "job": result}, false

	case "hopper_release_vram":
		keep := strArg(args, "keep_service")
		force, _ := args["force"].(bool)
		var st gpu.Status
		var err error
		if force {
			st, err = gpu.ReleaseVRAM(cfg, keep)
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			st, err = gpu.ReleaseVRAMLocked(ctx, cfg, keep)
		}
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error(), "gpu": st}, true
		}
		return map[string]any{"ok": true, "gpu": st}, false

	case "hopper_list_projects":
		list, err := e.ProjectStore.List()
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"projects": list}, false

	case "hopper_create_project":
		p, err := e.ProjectStore.Create(strArg(args, "slug"), strArg(args, "name"), strArg(args, "description"))
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"project": p}, false

	case "hopper_list_assets":
		slug := strArg(args, "project_slug")
		p, err := e.ProjectStore.Get(slug)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"project": p.Slug, "name": p.Name, "assets": p.Assets}, false

	case "hopper_list_loras":
		snap := catalog.ScanCatalog(cfg)
		archFilter := strings.ToLower(strArg(args, "arch"))
		query := strings.ToLower(strArg(args, "query"))
		out := make([]catalog.LoraEntry, 0, len(snap.Loras))
		for _, lr := range snap.Loras {
			if archFilter != "" && archFilter != "all" && !strings.Contains(strings.ToLower(lr.Arch), archFilter) {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(lr.Name+" "+lr.Summary), query) {
				continue
			}
			out = append(out, lr)
		}
		return map[string]any{"loras": out, "count": len(out)}, false

	case "hopper_inspect_asset":
		rawPath := strArg(args, "path")
		if rawPath == "" {
			return map[string]any{"error": "path is required"}, true
		}
		skipProbe, _ := args["skip_comfy_probe"].(bool)
		expanded, err := ingest.ExpandAssetPaths([]string{rawPath}, 2)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}, true
		}
		if len(expanded) == 0 {
			return map[string]any{"ok": false, "error": "no supported model, LoRA, or workflow files found"}, true
		}
		recs, _ := e.LoadRecipes()
		if len(expanded) == 1 {
			rep, err := ingest.Inspect(cfg, recs, expanded[0], ingest.Options{SkipComfyProbe: skipProbe})
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, true
			}
			return rep, false
		}
		reports := make([]ingest.InspectReport, 0, len(expanded))
		for _, p := range expanded {
			rep, err := ingest.Inspect(cfg, recs, p, ingest.Options{SkipComfyProbe: skipProbe})
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, true
			}
			reports = append(reports, rep)
		}
		return map[string]any{"reports": reports, "count": len(reports)}, false

	case "hopper_import_asset":
		srcPath := strArg(args, "source_path")
		if srcPath == "" {
			return map[string]any{"error": "source_path is required"}, true
		}
		trashSrc, _ := args["trash_source"].(bool)
		req := ingest.ImportRequest{
			SourcePath:     srcPath,
			TargetRoot:     strArg(args, "target_root"),
			Subdir:         strArg(args, "subdir"),
			Filename:       strArg(args, "filename"),
			ConflictPolicy: strOr(args, "conflict_policy", "abort"),
			TrashSource:    trashSrc,
			WorkflowID:     strArg(args, "workflow_id"),
			WorkflowName:   strArg(args, "workflow_name"),
		}
		var lm catalog.UserLoraMetaRecord
		hasMeta := false
		if fl, ok := args["lora_strength"].(float64); ok && fl > 0 {
			lm.Strength = fl
			hasMeta = true
		}
		if sum := strArg(args, "lora_summary"); sum != "" {
			lm.Summary = sum
			hasMeta = true
		}
		if rawTrigs, ok := args["lora_triggers"].([]any); ok && len(rawTrigs) > 0 {
			for _, x := range rawTrigs {
				if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
					lm.Triggers = append(lm.Triggers, s)
				}
			}
			hasMeta = true
		}
		if hasMeta {
			req.LoraMeta = &lm
		}
		recs, _ := e.LoadRecipes()
		res, err := ingest.Import(cfg, recs, req)
		if err != nil {
			return res, true
		}
		return res, false

	default:
		return map[string]any{"error": "unknown tool: " + name}, true
	}
}

func strArg(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func strOr(m map[string]any, key, def string) string {
	if s := strArg(m, key); s != "" {
		return s
	}
	return def
}

func toolDefinitions() []toolDef {
	return []toolDef{
		{
			Name:        "hopper_status",
			Description: "Inspect local GPU VRAM, ComfyUI connectivity, queue state, recipe count, and pending human Inbox items.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "hopper_list_recipes",
			Description: "List all declarative ComfyUI workflow recipes (builtin + user/agent-registered) and external runners.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "hopper_get_recipe",
			Description: "Inspect the full typed parameter schema (fields, defaults, bounds, arch) of a specific recipe.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"recipe_id"},
				"properties": map[string]any{
					"recipe_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_register_recipe",
			Description: "Register a new declarative ComfyUI workflow (schema + workflow_api JSON) into Hopper, or send as a human-reviewable recipe proposal.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"schema", "workflow_api"},
				"properties": map[string]any{
					"schema":           map[string]any{"type": "object"},
					"workflow_api":     map[string]any{"type": "object"},
					"require_approval": map[string]any{"type": "boolean", "description": "If true, push to human Inbox instead of installing immediately."},
					"from":             map[string]any{"type": "string"},
					"note":             map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_push_draft",
			Description: "LOA Handoff: push a structured creative Draft (recipe_id + params + note) into the human's Hopper Inbox for visual review and 1-click run.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"title", "recipe_id", "params"},
				"properties": map[string]any{
					"title":           map[string]any{"type": "string"},
					"recipe_id":       map[string]any{"type": "string"},
					"params":          map[string]any{"type": "object"},
					"project_slug":    map[string]any{"type": "string"},
					"source_asset_id": map[string]any{"type": "string"},
					"from":            map[string]any{"type": "string"},
					"note":            map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_list_inbox",
			Description: "List pending or completed drafts & workflow proposals in the Hopper Inbox.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{"type": "string", "description": "all | pending | running | done | dismissed"},
				},
			},
		},
		{
			Name:        "hopper_run_recipe",
			Description: "Execute a declarative ComfyUI recipe through Hopper's VRAM-safe single-GPU queue and optionally record asset lineage in a project.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"recipe_id"},
				"properties": map[string]any{
					"recipe_id":          map[string]any{"type": "string"},
					"params":             map[string]any{"type": "object"},
					"project_slug":       map[string]any{"type": "string"},
					"source_asset_id":    map[string]any{"type": "string"},
					"title":              map[string]any{"type": "string"},
					"from":               map[string]any{"type": "string"},
					"release_vram_after": map[string]any{"type": "boolean", "description": "If true, unload ComfyUI VRAM immediately after completing this job."},
				},
			},
		},
		{
			Name:        "hopper_run_runner",
			Description: "Execute a configured external CLI runner (e.g. SeedVR2 upscaler, VoxCPM2/Qwen3 TTS, TripoSG 3D) with automatic cross-process GPU locking and VRAM handoff.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"runner_id"},
				"properties": map[string]any{
					"runner_id":       map[string]any{"type": "string"},
					"params":          map[string]any{"type": "object"},
					"project_slug":    map[string]any{"type": "string"},
					"source_asset_id": map[string]any{"type": "string"},
					"title":           map[string]any{"type": "string"},
					"from":            map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_release_vram",
			Description: "Safely unload ComfyUI and stop heavy GPU services to free VRAM for other workloads (waits for active Hopper GPU jobs unless force=true).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"keep_service": map[string]any{"type": "string", "description": "Optional service key to exclude from stopping."},
					"force":        map[string]any{"type": "boolean", "description": "If true, skip waiting for the cross-process GPU mutex."},
				},
			},
		},
		{
			Name:        "hopper_list_projects",
			Description: "List all Hopper creative projects and their storyboard asset counts.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "hopper_create_project",
			Description: "Create a new creative project storyboard for organizing references, generated stills, videos, and lineage.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"slug":        map[string]any{"type": "string"},
					"name":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_list_assets",
			Description: "List assets and lineage metadata inside a Hopper project.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project_slug"},
				"properties": map[string]any{
					"project_slug": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_list_loras",
			Description: "List locally installed LoRAs across configured model_roots, filterable by architecture or keyword.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"arch":  map[string]any{"type": "string"},
					"query": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "hopper_inspect_asset",
			Description: "Deterministically inspect a local .safetensors, .gguf, .pth, or ComfyUI workflow .json via header fingerprinting, ComfyUI /object_info dependency preflight, destination routing, and compatible recipe matching.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":             map[string]any{"type": "string", "description": "Absolute local file path to inspect."},
					"skip_comfy_probe": map[string]any{"type": "boolean", "description": "Skip live ComfyUI /object_info query."},
				},
			},
		},
		{
			Name:        "hopper_import_asset",
			Description: "Safely import a local model/LoRA/VAE/TextEncoder into Hopper's configured model directory (atomic copy-first with optional Recycle Bin cleanup) or register a ComfyUI API workflow JSON as a Recipe.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"source_path"},
				"properties": map[string]any{
					"source_path":     map[string]any{"type": "string"},
					"target_root":     map[string]any{"type": "string", "description": "Optional model root directory override."},
					"subdir":          map[string]any{"type": "string", "description": "Optional subdirectory override (e.g. checkpoints, diffusion_models, loras/Krea-2)."},
					"filename":        map[string]any{"type": "string", "description": "Optional destination filename override."},
					"conflict_policy": map[string]any{"type": "string", "description": "abort (default) | skip | overwrite"},
					"trash_source":    map[string]any{"type": "boolean", "description": "If true, move source to system Recycle Bin after verified copy (or atomic Rename on same volume)."},
					"lora_strength":   map[string]any{"type": "number", "description": "Optional recommended LoRA strength saved to ~/.hopper/user_lora_meta.json."},
					"lora_triggers":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"lora_summary":    map[string]any{"type": "string"},
					"workflow_id":     map[string]any{"type": "string"},
					"workflow_name":   map[string]any{"type": "string"},
				},
			},
		},
	}
}
