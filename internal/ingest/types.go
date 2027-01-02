package ingest

import (
	"hopper/internal/catalog"
	"hopper/internal/workflow"
)

// DependencyStatus describes one prerequisite component (VAE, text encoder, base model, etc.)
// checked deterministically against local model_roots and ComfyUI /object_info.
type DependencyStatus struct {
	Role      string `json:"role"` // "base" | "vae" | "text_encoder" | "builtin" | "node" | "model"
	Label     string `json:"label"`
	Status    string `json:"status"` // "ok" | "missing" | "optional"
	FoundFile string `json:"found_file,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// RecipeMatch links an inspected model/LoRA to an existing Hopper recipe that can use it right away.
type RecipeMatch struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Arch string `json:"arch,omitempty"`
	Mode string `json:"mode"` // "checkpoint" | "unet" | "lora" | "upscale"
}

// WorkflowModelRef records a model weight referenced inside a ComfyUI workflow JSON.
type WorkflowModelRef struct {
	NodeID    string `json:"node_id"`
	NodeType  string `json:"node_type"`
	InputKey  string `json:"input_key"`
	Filename  string `json:"filename"`
	Found     bool   `json:"found"`
	FoundPath string `json:"found_path,omitempty"`
}

// WorkflowCheck summarizes static inspection of a ComfyUI API or LiteGraph UI JSON workflow.
type WorkflowCheck struct {
	Format            string             `json:"format"` // "api" | "ui"
	NodeCount         int                `json:"node_count"`
	ActiveNodeCount   int                `json:"active_node_count"`
	BypassedNodeCount int                `json:"bypassed_node_count"`
	MissingNodes      []string           `json:"missing_nodes"`
	ReferencedModels  []WorkflowModelRef `json:"referenced_models"`
	MissingModels     []WorkflowModelRef `json:"missing_models"`
	CanDirectImport   bool               `json:"can_direct_import"`
	InferredSchema    *workflow.Schema   `json:"inferred_schema,omitempty"`
	Notes             []string           `json:"notes,omitempty"`
}

// InspectReport is the deterministic preflight & fingerprinting report for any local asset file.
type InspectReport struct {
	Path              string            `json:"path"`
	Filename          string            `json:"filename"`
	Ext               string            `json:"ext"`
	SizeBytes         int64             `json:"size_bytes"`
	SizeMB            float64           `json:"size_mb"`
	Format            string            `json:"format"` // "safetensors" | "gguf" | "comfy_api_workflow" | "comfy_ui_workflow" | "upscale_pth" | "unknown"
	Kind              string            `json:"kind"`   // "checkpoint" | "diffusion" | "lora" | "vae" | "text_encoder" | "upscale" | "workflow" | "unknown"
	Arch              string            `json:"arch"`
	AdapterFormat     string            `json:"adapter_format,omitempty"` // "LoRA" | "PEFT" | "LoHa" | "LoKr" | "XLabs"
	Confidence        string            `json:"confidence"`               // "high" | "medium" | "low"
	DType             string            `json:"dtype,omitempty"`
	TensorCount       int               `json:"tensor_count,omitempty"`
	Signals           []string          `json:"signals"`
	Metadata          map[string]string `json:"metadata,omitempty"`
	SuggestedDim      string            `json:"suggested_dim,omitempty"`
	SuggestedStrength float64           `json:"suggested_strength,omitempty"`
	SuggestedTriggers []string          `json:"suggested_triggers,omitempty"`
	TargetRoot        string            `json:"target_root,omitempty"`
	SuggestedSubdir   string            `json:"suggested_subdir,omitempty"`
	SuggestedDest     string            `json:"suggested_dest,omitempty"`
	Conflict          bool              `json:"conflict"`
	AlreadyInRoots    bool              `json:"already_in_roots"`
	ComfyOnline       bool              `json:"comfy_online"`
	Dependencies      []DependencyStatus `json:"dependencies"`
	CompatibleRecipes []RecipeMatch      `json:"compatible_recipes"`
	Workflow          *WorkflowCheck     `json:"workflow,omitempty"`
	Status            string             `json:"status"` // "ready" | "needs_deps" | "needs_ai"
	EscalationReason  string             `json:"escalation_reason,omitempty"`
	AIHandoffPrompt   string             `json:"ai_handoff_prompt,omitempty"`
	ElapsedMS         int64              `json:"elapsed_ms"`
}

// ImportRequest specifies confirmed destination and options for importing one asset.
type ImportRequest struct {
	SourcePath         string                      `json:"source_path"`
	TargetRoot         string                      `json:"target_root,omitempty"`
	Subdir             string                      `json:"subdir,omitempty"`
	Filename           string                      `json:"filename,omitempty"`
	ConflictPolicy     string                      `json:"conflict_policy,omitempty"` // "abort" (default) | "skip" | "overwrite"
	TrashSource        bool                        `json:"trash_source"`
	LoraMeta           *catalog.UserLoraMetaRecord `json:"lora_meta,omitempty"`
	WorkflowID         string                      `json:"workflow_id,omitempty"`
	WorkflowName       string                      `json:"workflow_name,omitempty"`
	WorkflowSchemaJSON string                      `json:"workflow_schema_json,omitempty"`
}

// ImportResult reports the verified outcome of an asset import or workflow registration.
type ImportResult struct {
	OK            bool   `json:"ok"`
	Action        string `json:"action"` // "copied" | "moved" | "skipped" | "registered_recipe"
	SourcePath    string `json:"source_path"`
	DestPath      string `json:"dest_path,omitempty"`
	BytesWritten  int64  `json:"bytes_written,omitempty"`
	SourceTrashed bool   `json:"source_trashed"`
	RecipeID      string `json:"recipe_id,omitempty"`
	LoraMetaSaved bool   `json:"lora_meta_saved"`
	Message       string `json:"message"`
	Error         string `json:"error,omitempty"`
}
