package workflow

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FieldSpec describes one exposed parameter rendered dynamically in the GUI, CLI, and MCP.
type FieldSpec struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // "textarea" | "string" | "integer" | "number" | "slider" | "select" | "boolean" | "image" | "lora_stack"
	NodeID      string   `json:"node_id,omitempty"`
	InputKey    string   `json:"input_key,omitempty"`
	Default     any      `json:"default,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Description string   `json:"description,omitempty"`
	Advanced    bool     `json:"advanced,omitempty"`
	Required    bool     `json:"required,omitempty"`
	AlignTo     int      `json:"align_to,omitempty"` // e.g. 16 or 64 for latent dimensions
	ArchHint    string   `json:"arch_hint,omitempty"`
}

// LoraAnchor tells the injector where to splice dynamic LoraLoaderModelOnly nodes.
type LoraAnchor struct {
	SourceNodeID     string `json:"source_node_id"`
	SourceSlot       int    `json:"source_slot"`
	TargetNodeID     string `json:"target_node_id"`
	TargetInputKey   string `json:"target_input_key"`
	ExtraTargets     []struct {
		NodeID   string `json:"node_id"`
		InputKey string `json:"input_key"`
	} `json:"extra_targets,omitempty"`
	StartNodeID int `json:"start_node_id,omitempty"`
}

// Schema is the declarative metadata manifest stored in schema.json alongside workflow_api.json.
type Schema struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Category    string       `json:"category"`   // "image" | "edit" | "video" | "upscale" | "audio"
	MediaKind   string       `json:"media_kind"` // "image" | "video" | "audio"
	Description string       `json:"description,omitempty"`
	Arch        string       `json:"arch,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	EstimatedS  int          `json:"estimated_sec,omitempty"`
	EstVRAMGB   float64      `json:"estimated_vram_gb,omitempty"`
	Author      string       `json:"author,omitempty"` // "builtin" | "user" | "agent"
	UpdatedAt   string       `json:"updated_at,omitempty"`
	LoraAnchor  *LoraAnchor  `json:"lora_anchor,omitempty"`
	Fields      []FieldSpec  `json:"fields"`
}

// Recipe bundles a parsed Schema with its disk location and raw ComfyUI API workflow graph.
type Recipe struct {
	Schema           Schema         `json:"schema"`
	Dir              string         `json:"dir"`
	Source           string         `json:"source"` // "builtin" | "user"
	OverridesBuiltin bool           `json:"overrides_builtin,omitempty"`
	WorkflowAPI      map[string]any `json:"workflow_api,omitempty"`
}

// StackedLoRA represents a single LoRA entry in a dynamic lora_stack field.
type StackedLoRA struct {
	Name     string  `json:"name"`
	Strength float64 `json:"strength"`
}

// LoadAll scans recipe directories in precedence order (later dirs override earlier ones by ID).
func LoadAll(dirs []string) ([]Recipe, error) {
	byID := make(map[string]Recipe)
	for dirIdx, root := range dirs {
		if strings.TrimSpace(root) == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		source := "user"
		if dirIdx == 0 {
			source = "builtin"
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			rDir := filepath.Join(root, e.Name())
			rec, err := LoadDir(rDir, source)
			if err != nil {
				continue
			}
			byID[rec.Schema.ID] = rec
		}
	}
	out := make([]Recipe, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Schema.Category != out[j].Schema.Category {
			return out[i].Schema.Category < out[j].Schema.Category
		}
		return strings.ToLower(out[i].Schema.Name) < strings.ToLower(out[j].Schema.Name)
	})
	return out, nil
}

// LoadDir reads schema.json + workflow_api.json from a single recipe folder.
func LoadDir(dir, source string) (Recipe, error) {
	schemaBytes, err := os.ReadFile(filepath.Join(dir, "schema.json"))
	if err != nil {
		return Recipe{}, err
	}
	var sc Schema
	if err := json.Unmarshal(schemaBytes, &sc); err != nil {
		return Recipe{}, fmt.Errorf("invalid schema.json in %s: %w", dir, err)
	}
	if sc.ID == "" {
		sc.ID = filepath.Base(dir)
	}
	if sc.MediaKind == "" {
		if sc.Category == "video" {
			sc.MediaKind = "video"
		} else if sc.Category == "audio" {
			sc.MediaKind = "audio"
		} else {
			sc.MediaKind = "image"
		}
	}
	wfBytes, err := os.ReadFile(filepath.Join(dir, "workflow_api.json"))
	if err != nil {
		return Recipe{}, err
	}
	var wf map[string]any
	if err := json.Unmarshal(wfBytes, &wf); err != nil {
		return Recipe{}, fmt.Errorf("invalid workflow_api.json in %s: %w", dir, err)
	}
	return Recipe{
		Schema:      sc,
		Dir:         dir,
		Source:      source,
		WorkflowAPI: wf,
	}, nil
}

// SaveRecipe persists a new or updated recipe (or user variant) into targetRecipesDir/<id>/.
func SaveRecipe(targetRecipesDir string, sc Schema, workflowAPI map[string]any) (Recipe, error) {
	id := sanitizeID(sc.ID)
	if id == "" {
		return Recipe{}, fmt.Errorf("recipe id is required")
	}
	sc.ID = id
	if sc.Name == "" {
		sc.Name = id
	}
	if sc.Category == "" {
		sc.Category = "image"
	}
	if sc.MediaKind == "" {
		sc.MediaKind = "image"
	}
	sc.UpdatedAt = time.Now().Format(time.RFC3339)

	dir := filepath.Join(targetRecipesDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Recipe{}, err
	}
	sb, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return Recipe{}, err
	}
	wb, err := json.MarshalIndent(workflowAPI, "", "  ")
	if err != nil {
		return Recipe{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "schema.json"), sb, 0o644); err != nil {
		return Recipe{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow_api.json"), wb, 0o644); err != nil {
		return Recipe{}, err
	}
	return Recipe{Schema: sc, Dir: dir, Source: "user", WorkflowAPI: workflowAPI}, nil
}

// SaveVariant clones an existing recipe with new default field values under a new ID & name.
func SaveVariant(targetRecipesDir string, base Recipe, newID, newName string, overrides map[string]any) (Recipe, error) {
	sc := base.Schema
	sc.ID = sanitizeID(newID)
	if newName != "" {
		sc.Name = newName
	}
	sc.Author = "user"
	newFields := make([]FieldSpec, len(base.Schema.Fields))
	copy(newFields, base.Schema.Fields)
	for i := range newFields {
		if val, ok := overrides[newFields[i].Key]; ok && val != nil {
			newFields[i].Default = val
		}
	}
	sc.Fields = newFields
	return SaveRecipe(targetRecipesDir, sc, deepCloneMap(base.WorkflowAPI))
}

// InjectResult holds the ready-to-submit ComfyUI prompt graph and resolved concrete parameter values.
type InjectResult struct {
	Graph          map[string]any `json:"graph"`
	ResolvedParams map[string]any `json:"resolved_params"`
	Seed           int64          `json:"seed"`
}

// Inject deep-clones the recipe's ComfyUI API graph and applies typed user/agent parameters.
func Inject(rec Recipe, values map[string]any, uploadedImages map[string]string) (InjectResult, error) {
	wf := deepCloneMap(rec.WorkflowAPI)
	resolved := make(map[string]any, len(rec.Schema.Fields))
	var activeSeed int64 = -1
	var loraList []StackedLoRA

	for _, f := range rec.Schema.Fields {
		val, has := values[f.Key]
		if !has || val == nil {
			val = f.Default
		}

		if f.Type == "lora_stack" {
			loraList = parseLoraList(val)
			resolved[f.Key] = loraList
			continue
		}

		if f.Type == "image" {
			if uploaded, ok := uploadedImages[f.Key]; ok && uploaded != "" {
				val = uploaded
			} else if f.Required && strings.TrimSpace(fmt.Sprint(val)) == "" {
				return InjectResult{}, fmt.Errorf("field %q (%s) requires an input image", f.Key, f.Label)
			}
		}

		coerced := coerceValue(f, val)
		if f.Key == "seed" {
			if n, ok := toInt64(coerced); ok {
				if n < 0 {
					n = rand.Int63n(2147483647) + 1
				}
				coerced = n
				activeSeed = n
			}
		}
		resolved[f.Key] = coerced

		if f.NodeID == "" || f.InputKey == "" {
			continue
		}
		nodeRaw, ok := wf[f.NodeID]
		if !ok {
			continue
		}
		nodeMap, ok := nodeRaw.(map[string]any)
		if !ok {
			continue
		}
		inputs, ok := nodeMap["inputs"].(map[string]any)
		if !ok {
			inputs = map[string]any{}
			nodeMap["inputs"] = inputs
		}
		inputs[f.InputKey] = coerced
	}

	// Splice dynamic LoraLoaderModelOnly chain if recipe declares lora_anchor
	if rec.Schema.LoraAnchor != nil && len(loraList) > 0 {
		anchor := rec.Schema.LoraAnchor
		startID := anchor.StartNodeID
		if startID <= 0 {
			startID = 900
		}
		curRef := []any{anchor.SourceNodeID, anchor.SourceSlot}
		for i, lr := range loraList {
			if i >= 3 {
				break
			}
			nid := strconv.Itoa(startID + i)
			wf[nid] = map[string]any{
				"class_type": "LoraLoaderModelOnly",
				"inputs": map[string]any{
					"model":          curRef,
					"lora_name":      strings.ReplaceAll(lr.Name, "/", `\`),
					"strength_model": lr.Strength,
				},
			}
			curRef = []any{nid, 0}
		}
		rewireInput(wf, anchor.TargetNodeID, anchor.TargetInputKey, curRef)
		for _, extra := range anchor.ExtraTargets {
			rewireInput(wf, extra.NodeID, extra.InputKey, curRef)
		}
	}

	return InjectResult{
		Graph:          wf,
		ResolvedParams: resolved,
		Seed:           activeSeed,
	}, nil
}

func rewireInput(wf map[string]any, nodeID, inputKey string, ref []any) {
	if nodeID == "" || inputKey == "" {
		return
	}
	if n, ok := wf[nodeID].(map[string]any); ok {
		if inp, ok := n["inputs"].(map[string]any); ok {
			inp[inputKey] = ref
		}
	}
}

func coerceValue(f FieldSpec, val any) any {
	switch f.Type {
	case "integer":
		n, ok := toInt64(val)
		if !ok {
			n, _ = toInt64(f.Default)
		}
		if f.Min != nil && float64(n) < *f.Min && f.Key != "seed" {
			n = int64(*f.Min)
		}
		if f.Max != nil && float64(n) > *f.Max {
			n = int64(*f.Max)
		}
		if f.AlignTo > 1 && n > 0 {
			n = (n / int64(f.AlignTo)) * int64(f.AlignTo)
			if n < int64(f.AlignTo) {
				n = int64(f.AlignTo)
			}
		}
		return n
	case "number", "slider":
		fl, ok := toFloat64(val)
		if !ok {
			fl, _ = toFloat64(f.Default)
		}
		if f.Min != nil && fl < *f.Min {
			fl = *f.Min
		}
		if f.Max != nil && fl > *f.Max {
			fl = *f.Max
		}
		return fl
	case "boolean":
		switch v := val.(type) {
		case bool:
			return v
		case string:
			return strings.EqualFold(v, "true") || v == "1"
		default:
			return false
		}
	default:
		if val == nil {
			return ""
		}
		return fmt.Sprint(val)
	}
}

func parseLoraList(val any) []StackedLoRA {
	if val == nil {
		return nil
	}
	var out []StackedLoRA
	switch v := val.(type) {
	case []StackedLoRA:
		return v
	case string:
		s := strings.TrimSpace(v)
		if s == "" || strings.EqualFold(s, "none") {
			return nil
		}
		if strings.HasPrefix(s, "[") {
			var arr []StackedLoRA
			if err := json.Unmarshal([]byte(s), &arr); err == nil {
				for _, item := range arr {
					if strings.TrimSpace(item.Name) != "" {
						out = append(out, item)
					}
				}
				return out
			}
		}
		for _, part := range strings.Split(s, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			strength := 0.75
			name := part
			if idx := strings.LastIndex(part, ":"); idx > 1 {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(part[idx+1:]), 64); err == nil {
					name = strings.TrimSpace(part[:idx])
					strength = parsed
				}
			}
			if name != "" {
				out = append(out, StackedLoRA{Name: name, Strength: strength})
			}
		}
	case []any:
		for _, raw := range v {
			switch item := raw.(type) {
			case map[string]any:
				nm := strings.TrimSpace(fmt.Sprint(item["name"]))
				if nm == "" || nm == "<nil>" {
					continue
				}
				st, ok := toFloat64(item["strength"])
				if !ok {
					st = 0.75
				}
				out = append(out, StackedLoRA{Name: nm, Strength: st})
			case string:
				out = append(out, parseLoraList(item)...)
			}
		}
	}
	if len(out) > 3 {
		return out[:3]
	}
	return out
}

func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func deepCloneMap(src map[string]any) map[string]any {
	b, _ := json.Marshal(src)
	var dst map[string]any
	_ = json.Unmarshal(b, &dst)
	if dst == nil {
		dst = map[string]any{}
	}
	return dst
}

func sanitizeID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}
