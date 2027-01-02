package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hopper/internal/comfy"
	"hopper/internal/workflow"
)

var uiVirtualNodes = map[string]bool{
	"Note":                           true,
	"MarkdownNote":                   true,
	"Reroute":                        true,
	"PrimitiveNode":                  true,
	"Fast Groups Bypasser (rgthree)": true,
	"Fast Groups Muter (rgthree)":    true,
	"Fast Bypasser (rgthree)":        true,
	"Fast Muter (rgthree)":           true,
	"Bookmark (rgthree)":             true,
	"Label (rgthree)":                true,
}

// loaderInputKeys maps ComfyUI model-loading node input keys to whether they hold a model filename.
var loaderInputKeys = map[string]bool{
	"ckpt_name":  true,
	"unet_name":  true,
	"lora_name":  true,
	"vae_name":   true,
	"clip_name":  true,
	"clip_name1": true,
	"clip_name2": true,
	"model_name": true,
}

// uiLoaderWidgetIndex gives the widgets_values index of model filenames for common UI-format loader nodes.
var uiLoaderWidgetIndex = map[string][]struct {
	InputKey string
	Idx      int
}{
	"CheckpointLoaderSimple": {{InputKey: "ckpt_name", Idx: 0}},
	"UNETLoader":             {{InputKey: "unet_name", Idx: 0}},
	"UnetLoaderGGUF":         {{InputKey: "unet_name", Idx: 0}},
	"LoraLoader":             {{InputKey: "lora_name", Idx: 0}},
	"LoraLoaderModelOnly":    {{InputKey: "lora_name", Idx: 0}},
	"VAELoader":              {{InputKey: "vae_name", Idx: 0}},
	"CLIPLoader":             {{InputKey: "clip_name", Idx: 0}},
	"DualCLIPLoader":         {{InputKey: "clip_name1", Idx: 0}, {InputKey: "clip_name2", Idx: 1}},
	"UpscaleModelLoader":     {{InputKey: "model_name", Idx: 0}},
}

func inspectWorkflowJSON(path string, objInfo comfy.ObjectInfo, localIndex map[string]string, rep *InspectReport) {
	raw, err := os.ReadFile(path)
	if err != nil {
		rep.Format = "unknown"
		rep.Kind = "unknown"
		rep.Arch = "Unknown"
		rep.Confidence = "low"
		return
	}

	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		rep.Format = "unknown"
		rep.Kind = "unknown"
		rep.Arch = "Unknown"
		rep.Confidence = "low"
		return
	}

	// Detect LiteGraph UI format ("nodes" array + optional "links")
	if nodesArr, ok := top["nodes"].([]any); ok && len(nodesArr) > 0 {
		inspectUIWorkflow(path, nodesArr, objInfo, localIndex, rep)
		return
	}

	// Detect ComfyUI API prompt format (nodeID -> {class_type, inputs})
	apiNodes := 0
	for _, v := range top {
		if m, ok := v.(map[string]any); ok {
			if ct, ok := m["class_type"].(string); ok && ct != "" {
				apiNodes++
			}
		}
	}
	if apiNodes > 0 {
		inspectAPIWorkflow(path, top, objInfo, localIndex, rep)
		return
	}

	rep.Format = "unknown"
	rep.Kind = "unknown"
	rep.Arch = "Unknown"
	rep.Confidence = "low"
}

func inspectAPIWorkflow(path string, wf map[string]any, objInfo comfy.ObjectInfo, localIndex map[string]string, rep *InspectReport) {
	rep.Format = "comfy_api_workflow"
	rep.Kind = "workflow"
	rep.Confidence = "high"
	rep.Signals = []string{"json:comfy_api_prompt"}

	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	inferred := workflow.InferSchema(stem, stem, wf)

	wc := &WorkflowCheck{
		Format:           "api",
		MissingNodes:     []string{},
		ReferencedModels: []WorkflowModelRef{},
		MissingModels:    []WorkflowModelRef{},
		InferredSchema:   &inferred,
		Notes:            []string{},
	}

	missingNodeSet := map[string]bool{}
	nodeIDs := make([]string, 0, len(wf))
	for k := range wf {
		nodeIDs = append(nodeIDs, k)
	}
	sort.Strings(nodeIDs)

	for _, nid := range nodeIDs {
		nodeMap, ok := wf[nid].(map[string]any)
		if !ok {
			continue
		}
		ct, _ := nodeMap["class_type"].(string)
		if ct == "" {
			continue
		}
		wc.NodeCount++
		wc.ActiveNodeCount++

		if objInfo.Online && !objInfo.HasNode(ct) && !missingNodeSet[ct] {
			missingNodeSet[ct] = true
			wc.MissingNodes = append(wc.MissingNodes, ct)
		}

		inp, _ := nodeMap["inputs"].(map[string]any)
		for k, v := range inp {
			if !loaderInputKeys[k] {
				continue
			}
			fname, ok := v.(string)
			if !ok || strings.TrimSpace(fname) == "" {
				continue
			}
			ref := checkWorkflowModelRef(nid, ct, k, fname, objInfo, localIndex)
			wc.ReferencedModels = append(wc.ReferencedModels, ref)
			if !ref.Found {
				wc.MissingModels = append(wc.MissingModels, ref)
			}
		}
	}

	sort.Strings(wc.MissingNodes)
	wc.CanDirectImport = len(wc.MissingNodes) == 0
	if !objInfo.Online {
		wc.Notes = append(wc.Notes, "ComfyUI 当前未在线，仅按本地模型目录校验了权重；节点完整性需 ComfyUI 在线复检。")
	}
	rep.Arch = inferWorkflowArch(wc.ReferencedModels, inferred.Category)
	rep.Workflow = wc
}

func inspectUIWorkflow(path string, nodesArr []any, objInfo comfy.ObjectInfo, localIndex map[string]string, rep *InspectReport) {
	rep.Format = "comfy_ui_workflow"
	rep.Kind = "workflow"
	rep.Confidence = "high"
	rep.Signals = []string{"json:comfy_litegraph_ui"}

	wc := &WorkflowCheck{
		Format:           "ui",
		MissingNodes:     []string{},
		ReferencedModels: []WorkflowModelRef{},
		MissingModels:    []WorkflowModelRef{},
		CanDirectImport:  false,
		Notes: []string{
			"这是 ComfyUI 网页端导出的画布 UI 格式 JSON（非 API 格式），无法直接注册为 Hopper 配方。",
			"请在 ComfyUI 中选择「导出 (API)」重新导出，或复制下方诊断摘要交由 AI 梳理为标准配方。",
		},
	}

	missingNodeSet := map[string]bool{}
	for _, rawNode := range nodesArr {
		nm, ok := rawNode.(map[string]any)
		if !ok {
			continue
		}
		ct, _ := nm["type"].(string)
		if ct == "" {
			continue
		}
		wc.NodeCount++
		mode := 0
		if mf, ok := nm["mode"].(float64); ok {
			mode = int(mf)
		}
		if mode == 2 || mode == 4 {
			wc.BypassedNodeCount++
		} else {
			wc.ActiveNodeCount++
		}

		if objInfo.Online && !uiVirtualNodes[ct] && !objInfo.HasNode(ct) && !missingNodeSet[ct] {
			missingNodeSet[ct] = true
			wc.MissingNodes = append(wc.MissingNodes, ct)
		}

		if specs, ok := uiLoaderWidgetIndex[ct]; ok {
			wv, _ := nm["widgets_values"].([]any)
			nid := fmt.Sprint(nm["id"])
			for _, sp := range specs {
				if sp.Idx < len(wv) {
					if fname, ok := wv[sp.Idx].(string); ok && strings.TrimSpace(fname) != "" {
						ref := checkWorkflowModelRef(nid, ct, sp.InputKey, fname, objInfo, localIndex)
						wc.ReferencedModels = append(wc.ReferencedModels, ref)
						if !ref.Found {
							wc.MissingModels = append(wc.MissingModels, ref)
						}
					}
				}
			}
		}
	}

	sort.Strings(wc.MissingNodes)
	if wc.BypassedNodeCount > 0 {
		wc.Notes = append(wc.Notes, fmt.Sprintf("检测到 %d 个已停用/旁路节点（mode=2/4），可能包含多分支切换。", wc.BypassedNodeCount))
	}
	rep.Arch = inferWorkflowArch(wc.ReferencedModels, "ComfyUI")
	rep.Workflow = wc
}

func checkWorkflowModelRef(nodeID, nodeType, inputKey, filename string, objInfo comfy.ObjectInfo, localIndex map[string]string) WorkflowModelRef {
	ref := WorkflowModelRef{
		NodeID:   nodeID,
		NodeType: nodeType,
		InputKey: inputKey,
		Filename: filename,
	}
	norm := normalizeModelKey(filename)
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(filename, `\`, "/")))

	if objInfo.Online {
		for _, opt := range objInfo.InputOptions(nodeType, inputKey) {
			if normalizeModelKey(opt) == norm || strings.ToLower(filepath.Base(strings.ReplaceAll(opt, `\`, "/"))) == base {
				ref.Found = true
				ref.FoundPath = opt
				return ref
			}
		}
	}
	if p, ok := localIndex[norm]; ok {
		ref.Found = true
		ref.FoundPath = p
		return ref
	}
	if p, ok := localIndex[base]; ok {
		ref.Found = true
		ref.FoundPath = p
		return ref
	}
	return ref
}

func normalizeModelKey(s string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")), "/"))
}

func inferWorkflowArch(refs []WorkflowModelRef, fallback string) string {
	joined := strings.ToLower(fallback)
	for _, r := range refs {
		joined += " " + strings.ToLower(r.Filename+" "+r.NodeType)
	}
	switch {
	case strings.Contains(joined, "krea2") || strings.Contains(joined, "krea"):
		return "Krea2"
	case strings.Contains(joined, "anima"):
		return "Anima"
	case strings.Contains(joined, "z_image") || strings.Contains(joined, "z-image"):
		return "Z-Image"
	case strings.Contains(joined, "moss"):
		return "MOSS"
	case strings.Contains(joined, "flux-3") || strings.Contains(joined, "klein"):
		return "FLUX.3 Klein"
	case strings.Contains(joined, "flux"):
		return "FLUX.1"
	case strings.Contains(joined, "minimax"):
		return "MiniMax H3"
	case strings.Contains(joined, "ltx"):
		return "LTX"
	case strings.Contains(joined, "wan2") || strings.Contains(joined, "wan_"):
		return "Wan"
	case strings.Contains(joined, "noob") || strings.Contains(joined, "ilxl") || strings.Contains(joined, "illustrious"):
		return "NoobAI / ILXL"
	case strings.Contains(joined, "sdxl") || strings.Contains(joined, "xl-"):
		return "SDXL"
	default:
		return "ComfyUI"
	}
}
