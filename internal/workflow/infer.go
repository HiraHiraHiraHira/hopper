package workflow

import (
	"fmt"
	"sort"
	"strings"
)

// InferSchema inspects a raw ComfyUI workflow_api.json graph and automatically generates
// an editable declarative Schema (prompt, negative, steps, cfg, seed, width, height, LoadImage, LoraAnchor).
func InferSchema(id, name string, wf map[string]any) Schema {
	cleanID := sanitizeID(id)
	if cleanID == "" {
		cleanID = "custom-workflow"
	}
	if strings.TrimSpace(name) == "" {
		name = cleanID
	}

	sc := Schema{
		ID:        cleanID,
		Name:      strings.TrimSpace(name),
		Category:  "image",
		MediaKind: "image",
		Author:    "user",
		Fields:    []FieldSpec{},
	}

	nodeIDs := make([]string, 0, len(wf))
	for k := range wf {
		nodeIDs = append(nodeIDs, k)
	}
	sort.Strings(nodeIDs)

	hasKey := map[string]bool{}
	addField := func(f FieldSpec) {
		if hasKey[f.Key] {
			return
		}
		hasKey[f.Key] = true
		sc.Fields = append(sc.Fields, f)
	}

	posIDs := map[string]bool{}
	negIDs := map[string]bool{}

	// Pass 1: discover samplers, loaders, video nodes, and positive/negative text links
	for _, nid := range nodeIDs {
		node, ok := wf[nid].(map[string]any)
		if !ok {
			continue
		}
		ct, _ := node["class_type"].(string)
		inp, _ := node["inputs"].(map[string]any)
		if inp == nil {
			continue
		}
		lowCT := strings.ToLower(ct)
		if strings.Contains(lowCT, "video") || ct == "SaveVideo" || ct == "VHS_VideoCombine" {
			sc.Category = "video"
			sc.MediaKind = "video"
		} else if strings.Contains(lowCT, "audio") && sc.MediaKind != "video" {
			sc.Category = "audio"
			sc.MediaKind = "audio"
		}

		if ct == "KSampler" || ct == "KSamplerAdvanced" {
			if arr, ok := inp["positive"].([]any); ok && len(arr) > 0 {
				posIDs[fmt.Sprint(arr[0])] = true
			}
			if arr, ok := inp["negative"].([]any); ok && len(arr) > 0 {
				negIDs[fmt.Sprint(arr[0])] = true
			}
			if arr, ok := inp["model"].([]any); ok && len(arr) >= 2 && sc.LoraAnchor == nil {
				slot := 0
				if s, ok := toInt64(arr[1]); ok {
					slot = int(s)
				}
				sc.LoraAnchor = &LoraAnchor{
					SourceNodeID:   fmt.Sprint(arr[0]),
					SourceSlot:     slot,
					TargetNodeID:   nid,
					TargetInputKey: "model",
					StartNodeID:    900,
				}
			}
		} else if ct == "CFGGuider" {
			if arr, ok := inp["positive"].([]any); ok && len(arr) > 0 {
				posIDs[fmt.Sprint(arr[0])] = true
			}
			if arr, ok := inp["negative"].([]any); ok && len(arr) > 0 {
				negIDs[fmt.Sprint(arr[0])] = true
			}
		}
	}

	// Pass 2: collect fields in clean human-first order
	for _, nid := range nodeIDs {
		node, _ := wf[nid].(map[string]any)
		if node == nil {
			continue
		}
		ct, _ := node["class_type"].(string)
		inp, _ := node["inputs"].(map[string]any)
		if inp == nil {
			continue
		}

		switch ct {
		case "CLIPTextEncode", "MossStudioEditTextEncode", "TextEncodeQwenImageEditPlus":
			key := "text"
			if _, ok := inp["prompt"]; ok {
				key = "prompt"
			}
			val, _ := inp[key].(string)
			if negIDs[nid] && !posIDs[nid] {
				addField(FieldSpec{
					Key: "negative_prompt", Label: "负向提示词", Type: "textarea",
					NodeID: nid, InputKey: key, Default: val, Advanced: true,
				})
			} else if !hasKey["prompt"] {
				addField(FieldSpec{
					Key: "prompt", Label: "提示词", Type: "textarea",
					NodeID: nid, InputKey: key, Default: val, Required: true,
				})
			} else if !hasKey["negative_prompt"] {
				addField(FieldSpec{
					Key: "negative_prompt", Label: "负向提示词", Type: "textarea",
					NodeID: nid, InputKey: key, Default: val, Advanced: true,
				})
			}
		case "LoadImage":
			if sc.Category == "image" {
				sc.Category = "edit"
			}
			addField(FieldSpec{
				Key: "input_image", Label: "参考图 / 输入图", Type: "image",
				NodeID: nid, InputKey: "image", Required: true,
			})
		case "EmptyLatentImage", "EmptySD3LatentImage", "EmptyFlux2LatentImage":
			minDim, maxDim := 256.0, 2048.0
			if w, ok := toInt64(inp["width"]); ok {
				addField(FieldSpec{
					Key: "width", Label: "宽度", Type: "integer",
					NodeID: nid, InputKey: "width", Default: w, Min: &minDim, Max: &maxDim, AlignTo: 16,
				})
			}
			if h, ok := toInt64(inp["height"]); ok {
				addField(FieldSpec{
					Key: "height", Label: "高度", Type: "integer",
					NodeID: nid, InputKey: "height", Default: h, Min: &minDim, Max: &maxDim, AlignTo: 16,
				})
			}
		case "KSampler":
			minStep, maxStep := 1.0, 60.0
			if st, ok := toInt64(inp["steps"]); ok {
				addField(FieldSpec{
					Key: "steps", Label: "采样步数", Type: "integer",
					NodeID: nid, InputKey: "steps", Default: st, Min: &minStep, Max: &maxStep,
				})
			}
			minCfg, maxCfg, stepCfg := 0.5, 15.0, 0.5
			if cfg, ok := toFloat64(inp["cfg"]); ok {
				addField(FieldSpec{
					Key: "cfg", Label: "CFG 引导", Type: "slider",
					NodeID: nid, InputKey: "cfg", Default: cfg, Min: &minCfg, Max: &maxCfg, Step: &stepCfg, Advanced: true,
				})
			}
			addField(FieldSpec{
				Key: "seed", Label: "随机种子 (-1 随机)", Type: "integer",
				NodeID: nid, InputKey: "seed", Default: -1, Advanced: true,
			})
		case "RandomNoise":
			addField(FieldSpec{
				Key: "seed", Label: "随机种子 (-1 随机)", Type: "integer",
				NodeID: nid, InputKey: "noise_seed", Default: -1, Advanced: true,
			})
		case "CheckpointLoaderSimple":
			if ckpt, ok := inp["ckpt_name"].(string); ok && ckpt != "" {
				addField(FieldSpec{
					Key: "checkpoint", Label: "底模 Checkpoint", Type: "string",
					NodeID: nid, InputKey: "ckpt_name", Default: ckpt, Advanced: true,
				})
			}
		case "UNETLoader", "UnetLoaderGGUF":
			if unet, ok := inp["unet_name"].(string); ok && unet != "" {
				addField(FieldSpec{
					Key: "unet_name", Label: "扩散模型 (UNet / DiT)", Type: "string",
					NodeID: nid, InputKey: "unet_name", Default: unet, Advanced: true,
				})
			}
		case "BasicScheduler":
			minStep, maxStep := 1.0, 60.0
			if st, ok := toInt64(inp["steps"]); ok {
				addField(FieldSpec{
					Key: "steps", Label: "采样步数", Type: "integer",
					NodeID: nid, InputKey: "steps", Default: st, Min: &minStep, Max: &maxStep,
				})
			}
		}
	}

	if sc.LoraAnchor != nil {
		addField(FieldSpec{
			Key: "loras", Label: "叠挂 LoRA（最多 3 个）", Type: "lora_stack",
			Description: "动态注入 LoraLoaderModelOnly 链",
		})
	}
	return sc
}
