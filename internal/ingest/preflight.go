package ingest

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/workflow"
)

// Options controls optional live probes during Inspect.
type Options struct {
	ObjectInfo     *comfy.ObjectInfo // optional pre-fetched /object_info cache
	SkipComfyProbe bool
}

func isAssetExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".safetensors", ".gguf", ".sft", ".pth", ".pt", ".json":
		return true
	default:
		return false
	}
}

// ExpandAssetPaths expands any dropped/passed directory paths (up to maxDepth, capped at 64 files)
// into concrete supported model/LoRA/workflow file paths while preserving regular file inputs.
func ExpandAssetPaths(rawPaths []string, maxDepth int) ([]string, error) {
	if maxDepth <= 0 {
		maxDepth = 2
	}
	const maxFiles = 64
	seen := map[string]bool{}
	out := make([]string, 0, len(rawPaths))
	add := func(p string) {
		low := strings.ToLower(p)
		if seen[low] || len(out) >= maxFiles {
			return
		}
		seen[low] = true
		out = append(out, p)
	}

	for _, raw := range rawPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		clean, err := filepath.Abs(filepath.Clean(trimmed))
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(clean)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			add(clean)
			continue
		}

		var found []string
		_ = filepath.WalkDir(clean, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			rel, rErr := filepath.Rel(clean, p)
			if rErr != nil {
				return nil
			}
			if rel != "." {
				depth := strings.Count(filepath.ToSlash(rel), "/") + 1
				if d.IsDir() {
					lowName := strings.ToLower(d.Name())
					if lowName == ".git" || lowName == "node_modules" || lowName == "__pycache__" || lowName == "venv" || depth > maxDepth {
						return filepath.SkipDir
					}
					return nil
				}
				if depth > maxDepth {
					return nil
				}
			}
			if !d.IsDir() && isAssetExt(filepath.Ext(d.Name())) {
				found = append(found, p)
			}
			return nil
		})
		sort.Strings(found)
		for _, p := range found {
			add(p)
		}
	}
	return out, nil
}

// Inspect performs fast, deterministic header fingerprinting, dependency preflight,
// destination routing, and recipe compatibility matching for a local model/LoRA/workflow file.
// If rawPath is a wrapper directory containing exactly one supported asset file, it unwraps it automatically.
func Inspect(cfg config.Config, recipes []workflow.Recipe, rawPath string, opts Options) (InspectReport, error) {
	t0 := time.Now()
	clean, err := filepath.Abs(filepath.Clean(strings.TrimSpace(rawPath)))
	if err != nil {
		return InspectReport{}, err
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return InspectReport{}, err
	}
	if fi.IsDir() {
		expanded, eErr := ExpandAssetPaths([]string{clean}, 2)
		if eErr != nil {
			return InspectReport{}, eErr
		}
		if len(expanded) == 1 {
			clean = expanded[0]
			fi, err = os.Stat(clean)
			if err != nil {
				return InspectReport{}, err
			}
		} else if len(expanded) == 0 {
			return InspectReport{}, fmt.Errorf("文件夹内未发现可导入的模型、LoRA 或工作流文件")
		} else {
			return InspectReport{}, fmt.Errorf("文件夹内包含 %d 个候选文件，请使用批量体检或指定具体文件", len(expanded))
		}
	}

	ext := strings.ToLower(filepath.Ext(clean))
	rep := InspectReport{
		Path:              clean,
		Filename:          filepath.Base(clean),
		Ext:               ext,
		SizeBytes:         fi.Size(),
		SizeMB:            float64(int((float64(fi.Size())/(1024*1024))*10)) / 10.0,
		Format:            "unknown",
		Kind:              "unknown",
		Arch:              "Unknown",
		Confidence:        "low",
		Signals:           []string{},
		Dependencies:      []DependencyStatus{},
		CompatibleRecipes: []RecipeMatch{},
	}

	var objInfo comfy.ObjectInfo
	if opts.ObjectInfo != nil {
		objInfo = *opts.ObjectInfo
	} else if !opts.SkipComfyProbe && strings.TrimSpace(cfg.ComfyURL) != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if fetched, fErr := comfy.NewClient(cfg.ComfyURL).FetchObjectInfo(ctx); fErr == nil {
			objInfo = fetched
		}
		cancel()
	}
	rep.ComfyOnline = objInfo.Online

	localIndex := scanLocalModelIndex(cfg)

	switch ext {
	case ".safetensors", ".sft":
		sum, pErr := parseSafetensorsHeader(clean)
		if pErr == nil {
			classifyWeights(rep.Filename, sum, &rep)
		} else {
			rep.Signals = append(rep.Signals, "parse_error:"+pErr.Error())
		}
	case ".gguf":
		sum, pErr := parseGGUFHeader(clean)
		if pErr == nil {
			classifyWeights(rep.Filename, sum, &rep)
		} else {
			rep.Signals = append(rep.Signals, "parse_error:"+pErr.Error())
		}
	case ".json":
		inspectWorkflowJSON(clean, objInfo, localIndex, &rep)
	case ".pth", ".pt":
		rep.Format = "upscale_pth"
		low := strings.ToLower(rep.Filename)
		if strings.Contains(low, "4x") || strings.Contains(low, "2x") || strings.Contains(low, "esrgan") || strings.Contains(low, "ultrasharp") || strings.Contains(low, "nmkd") {
			rep.Kind = "upscale"
			rep.Arch = "ESRGAN"
			rep.Confidence = "medium"
			rep.Signals = append(rep.Signals, "ext:.pth + upscaler name pattern")
		} else {
			rep.Kind = "unknown"
			rep.Arch = "Unknown"
			rep.Confidence = "low"
			rep.Signals = append(rep.Signals, "ext:"+ext+" (legacy pickle format; inspect cautiously)")
		}
	}

	// Destination routing (only for model/LoRA/component weights, never for workflow JSONs)
	rep.AlreadyInRoots = rep.Kind != "workflow" && isInsideAnyRoot(clean, cfg.ModelRoots)
	if rep.Kind != "workflow" && rep.Kind != "unknown" {
		rep.TargetRoot = cfg.ResolveImportRoot()
		rep.SuggestedSubdir = SuggestedSubdirFor(rep.Kind, rep.Arch)
		if rep.TargetRoot != "" && rep.SuggestedSubdir != "" {
			rep.SuggestedDest = filepath.Join(rep.TargetRoot, filepath.FromSlash(rep.SuggestedSubdir), rep.Filename)
			if dstInfo, sErr := os.Stat(rep.SuggestedDest); sErr == nil {
				if !os.SameFile(fi, dstInfo) {
					rep.Conflict = true
				}
			}
		}
	}

	// Dependency preflight & recipe compatibility
	evaluateDependencies(&rep, localIndex, objInfo)
	rep.CompatibleRecipes = matchCompatibleRecipes(rep.Kind, rep.Arch, recipes)
	computeStatusAndHandoff(&rep)
	rep.ElapsedMS = time.Since(t0).Milliseconds()
	return rep, nil
}

func scanLocalModelIndex(cfg config.Config) map[string]string {
	idx := map[string]string{}
	for _, mr := range cfg.ModelRoots {
		root := strings.TrimSpace(mr.Path)
		if root == "" {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			switch ext {
			case ".safetensors", ".gguf", ".sft", ".pth", ".pt", ".ckpt", ".bin":
			default:
				return nil
			}
			base := strings.ToLower(d.Name())
			if _, exists := idx[base]; !exists {
				idx[base] = p
			}
			if rel, rErr := filepath.Rel(root, p); rErr == nil {
				slash := strings.ToLower(filepath.ToSlash(rel))
				idx[slash] = p
				// Also index relative to standard ComfyUI category folders (loras/..., checkpoints/...)
				for _, cat := range []string{"checkpoints/", "diffusion_models/", "unet/", "loras/", "vae/", "text_encoders/", "clip/", "upscale_models/"} {
					if pos := strings.Index(slash, cat); pos >= 0 {
						sub := slash[pos+len(cat):]
						if _, exists := idx[sub]; !exists {
							idx[sub] = p
						}
					}
				}
			}
			return nil
		})
	}
	return idx
}

func findInIndex(localIndex map[string]string, objInfo comfy.ObjectInfo, nodeTypes []string, inputKey string, patterns []string) (string, bool) {
	// Check live ComfyUI /object_info first when online
	if objInfo.Online {
		for _, nt := range nodeTypes {
			for _, opt := range objInfo.InputOptions(nt, inputKey) {
				low := strings.ToLower(opt)
				for _, pat := range patterns {
					if strings.Contains(low, pat) {
						return opt, true
					}
				}
			}
		}
	}
	// Fall back to local model_roots index
	keys := make([]string, 0, len(localIndex))
	for k := range localIndex {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, pat := range patterns {
			if strings.Contains(k, pat) {
				return filepath.Base(localIndex[k]), true
			}
		}
	}
	return "", false
}

func evaluateDependencies(rep *InspectReport, localIndex map[string]string, objInfo comfy.ObjectInfo) {
	switch rep.Kind {
	case "checkpoint":
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:   "builtin",
			Label:  "内置组件（UNet + 文本编码器 + VAE）",
			Status: "ok",
			Hint:   "单文件完整底模，放入 checkpoints 后即可直接使用",
		})
	case "diffusion":
		checkDiffusionDeps(rep, localIndex, objInfo)
	case "lora":
		checkLoraBaseDep(rep, localIndex, objInfo)
	case "vae":
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:   "builtin",
			Label:  "独立 VAE 解码器",
			Status: "ok",
			Hint:   "放入 vae/ 后供对应扩散模型配方引用",
		})
	case "text_encoder":
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:   "builtin",
			Label:  "独立文本编码器",
			Status: "ok",
			Hint:   "放入 text_encoders/ 后供对应扩散模型配方引用",
		})
	case "upscale":
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:   "builtin",
			Label:  "高清放大权重",
			Status: "ok",
			Hint:   "放入 upscale_models/ 后可在放大配方中选用",
		})
	case "workflow":
		if rep.Workflow == nil {
			return
		}
		if len(rep.Workflow.MissingNodes) == 0 {
			lbl := "自定义节点检查"
			hint := "ComfyUI 已安装全部所需节点"
			st := "ok"
			if !rep.ComfyOnline {
				st = "optional"
				hint = "ComfyUI 离线，待启动后复检节点"
			}
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{Role: "node", Label: lbl, Status: st, Hint: hint})
		} else {
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{
				Role:   "node",
				Label:  fmt.Sprintf("缺失 %d 个自定义节点", len(rep.Workflow.MissingNodes)),
				Status: "missing",
				Hint:   strings.Join(rep.Workflow.MissingNodes, ", "),
			})
		}
		if len(rep.Workflow.MissingModels) == 0 {
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{
				Role:   "model",
				Label:  fmt.Sprintf("引用权重（%d 项）", len(rep.Workflow.ReferencedModels)),
				Status: "ok",
				Hint:   "本地环境均已命中",
			})
		} else {
			names := make([]string, 0, len(rep.Workflow.MissingModels))
			for _, m := range rep.Workflow.MissingModels {
				names = append(names, m.Filename)
			}
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{
				Role:   "model",
				Label:  fmt.Sprintf("缺失 %d 个模型权重", len(rep.Workflow.MissingModels)),
				Status: "missing",
				Hint:   strings.Join(names, ", "),
			})
		}
	}
}

func checkDiffusionDeps(rep *InspectReport, localIndex map[string]string, objInfo comfy.ObjectInfo) {
	type depRule struct {
		role      string
		label     string
		nodeTypes []string
		inputKey  string
		patterns  []string
		hint      string
	}
	var rules []depRule
	switch rep.Arch {
	case "FLUX.1":
		rules = []depRule{
			{"text_encoder", "CLIP-L 文本编码器", []string{"CLIPLoader", "DualCLIPLoader"}, "clip_name1", []string{"clip_l"}, "需要 clip_l.safetensors"},
			{"text_encoder", "T5-XXL 文本编码器", []string{"CLIPLoader", "DualCLIPLoader"}, "clip_name2", []string{"t5xxl"}, "需要 t5xxl_fp8 / gguf"},
			{"vae", "FLUX AE VAE", []string{"VAELoader"}, "vae_name", []string{"ae.safetensors", "ae.sft"}, "需要 ae.safetensors"},
		}
	case "FLUX.3 Klein":
		rules = []depRule{
			{"text_encoder", "文本编码器（Qwen / CLIP）", []string{"CLIPLoader"}, "clip_name", []string{"qwen", "clip"}, "需要配套文本编码器"},
			{"vae", "FLUX.2 / AE VAE", []string{"VAELoader"}, "vae_name", []string{"flux2-vae", "ae.safetensors"}, "需要 flux2-vae 或 ae.safetensors"},
		}
	case "Anima":
		rules = []depRule{
			{"text_encoder", "Qwen3 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"qwen_3_06b", "qwen3"}, "需要 qwen_3_06b_base.safetensors"},
			{"vae", "Qwen Image VAE", []string{"VAELoader"}, "vae_name", []string{"qwen_image_vae"}, "需要 qwen_image_vae.safetensors"},
		}
	case "Z-Image":
		rules = []depRule{
			{"text_encoder", "Qwen3-4B 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"qwen_3_4b", "qwen3-4b"}, "需要 qwen_3_4b 编码器"},
			{"vae", "FLUX AE VAE", []string{"VAELoader"}, "vae_name", []string{"ae.safetensors", "ae.sft"}, "需要 ae.safetensors"},
		}
	case "Krea2":
		rules = []depRule{
			{"text_encoder", "Qwen3-VL-4B 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"qwen3vl"}, "需要 qwen3vl_4b 编码器"},
			{"vae", "Qwen Image VAE", []string{"VAELoader"}, "vae_name", []string{"qwen_image_vae"}, "需要 qwen_image_vae.safetensors"},
		}
	case "MOSS":
		rules = []depRule{
			{"text_encoder", "Qwen3.5 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"qwen3.5", "qwen3"}, "需要 qwen3.5 编码器"},
			{"vae", "FLUX.2 VAE", []string{"VAELoader"}, "vae_name", []string{"flux2-vae"}, "需要 flux2-vae.safetensors"},
		}
	case "MiniMax H3":
		rules = []depRule{
			{"text_encoder", "Qwen3-VL 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"minimax_h3", "qwen3vl"}, "需要 MiniMax H3 文本编码器"},
			{"vae", "MiniMax H3 Video VAE", []string{"VAELoader"}, "vae_name", []string{"minimax_h3_video_vae", "relayvsr_flash_vae"}, "需要 MiniMax H3 Video VAE"},
		}
	case "LTX":
		rules = []depRule{
			{"text_encoder", "Gemma / T5 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"gemma", "t5"}, "需要 Gemma / T5 文本编码器"},
		}
	case "Wan":
		rules = []depRule{
			{"text_encoder", "UMT5 / T5 文本编码器", []string{"CLIPLoader"}, "clip_name", []string{"umt5", "t5"}, "需要 umt5_xxl 编码器"},
		}
	}

	for _, r := range rules {
		if found, ok := findInIndex(localIndex, objInfo, r.nodeTypes, r.inputKey, r.patterns); ok {
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{
				Role:      r.role,
				Label:     r.label,
				Status:    "ok",
				FoundFile: found,
			})
		} else {
			rep.Dependencies = append(rep.Dependencies, DependencyStatus{
				Role:   r.role,
				Label:  r.label,
				Status: "missing",
				Hint:   r.hint,
			})
		}
	}
}

func checkLoraBaseDep(rep *InspectReport, localIndex map[string]string, objInfo comfy.ObjectInfo) {
	patterns := map[string][]string{
		"NoobAI / ILXL": {"noob", "ilxl", "illustrious", "nai4", "xl"},
		"SDXL":          {"xl", "noob", "juggernaut", "lustify", "epicrealism", "nai4"},
		"Krea2":         {"krea2"},
		"Anima":         {"anima"},
		"Z-Image":       {"z_image", "z-image"},
		"FLUX.1":        {"flux1", "flux-1"},
		"MOSS":          {"moss_image", "moss-image"},
		"MiniMax H3":    {"minimax_h3"},
		"Wan":           {"wan2"},
	}[rep.Arch]

	if len(patterns) == 0 {
		return
	}
	if found, ok := findInIndex(localIndex, objInfo, []string{"CheckpointLoaderSimple"}, "ckpt_name", patterns); ok {
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:      "base",
			Label:     fmt.Sprintf("%s 配套底模", rep.Arch),
			Status:    "ok",
			FoundFile: found,
		})
	} else if found, ok := findInIndex(localIndex, objInfo, []string{"UNETLoader", "UnetLoaderGGUF"}, "unet_name", patterns); ok {
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:      "base",
			Label:     fmt.Sprintf("%s 配套底模", rep.Arch),
			Status:    "ok",
			FoundFile: found,
		})
	} else {
		rep.Dependencies = append(rep.Dependencies, DependencyStatus{
			Role:   "base",
			Label:  fmt.Sprintf("%s 配套底模", rep.Arch),
			Status: "missing",
			Hint:   fmt.Sprintf("本地未检测到匹配的 %s 底模", rep.Arch),
		})
	}
}

func matchCompatibleRecipes(kind, arch string, recipes []workflow.Recipe) []RecipeMatch {
	out := []RecipeMatch{}
	if kind == "unknown" || kind == "workflow" || kind == "vae" || kind == "text_encoder" {
		return out
	}
	for _, r := range recipes {
		rArch := r.Schema.Arch
		switch kind {
		case "checkpoint":
			if hasNodeClass(r.WorkflowAPI, "CheckpointLoaderSimple") && archCompatible(arch, rArch) {
				out = append(out, RecipeMatch{ID: r.Schema.ID, Name: r.Schema.Name, Arch: rArch, Mode: "checkpoint"})
			}
		case "diffusion":
			if (hasNodeClass(r.WorkflowAPI, "UNETLoader") || hasNodeClass(r.WorkflowAPI, "UnetLoaderGGUF") || hasNodeClass(r.WorkflowAPI, "HyperFlowLoader")) && archCompatible(arch, rArch) {
				out = append(out, RecipeMatch{ID: r.Schema.ID, Name: r.Schema.Name, Arch: rArch, Mode: "unet"})
			}
		case "lora":
			if r.Schema.LoraAnchor != nil && archCompatible(arch, rArch) {
				out = append(out, RecipeMatch{ID: r.Schema.ID, Name: r.Schema.Name, Arch: rArch, Mode: "lora"})
			}
		case "upscale":
			if hasNodeClass(r.WorkflowAPI, "UpscaleModelLoader") {
				out = append(out, RecipeMatch{ID: r.Schema.ID, Name: r.Schema.Name, Arch: rArch, Mode: "upscale"})
			}
		}
	}
	return out
}

func hasNodeClass(wf map[string]any, classType string) bool {
	for _, raw := range wf {
		if m, ok := raw.(map[string]any); ok {
			if ct, _ := m["class_type"].(string); ct == classType {
				return true
			}
		}
	}
	return false
}

func archCompatible(assetArch, recipeArch string) bool {
	a := strings.ToLower(strings.TrimSpace(assetArch))
	r := strings.ToLower(strings.TrimSpace(recipeArch))
	if a == "" || r == "" || a == "unknown" {
		return false
	}
	if a == r {
		return true
	}
	isSDXL := func(s string) bool {
		return strings.Contains(s, "sdxl") || strings.Contains(s, "noob") || strings.Contains(s, "ilxl") || strings.Contains(s, "illustrious")
	}
	if isSDXL(a) && isSDXL(r) {
		return true
	}
	if strings.Contains(a, "flux.3") && strings.Contains(r, "flux") && !strings.Contains(r, "flux.1") {
		return true
	}
	if strings.Contains(a, "flux.1") && (r == "flux" || strings.Contains(r, "flux.1")) {
		return true
	}
	if strings.Contains(a, "krea") && strings.Contains(r, "krea") {
		return true
	}
	if strings.Contains(a, "anima") && strings.Contains(r, "anima") {
		return true
	}
	if strings.Contains(a, "z-image") && strings.Contains(r, "z-image") {
		return true
	}
	if strings.Contains(a, "moss") && strings.Contains(r, "moss") {
		return true
	}
	if strings.Contains(a, "minimax") && strings.Contains(r, "minimax") {
		return true
	}
	if strings.Contains(a, "ltx") && strings.Contains(r, "ltx") {
		return true
	}
	if strings.Contains(a, "wan") && strings.Contains(r, "wan") {
		return true
	}
	return false
}

func computeStatusAndHandoff(rep *InspectReport) {
	missingDeps := 0
	for _, d := range rep.Dependencies {
		if d.Status == "missing" {
			missingDeps++
		}
	}

	switch {
	case rep.Kind == "unknown" || rep.Arch == "Unknown":
		rep.Status = "needs_ai"
		rep.EscalationReason = "未能从文件头确定模型类型或架构，建议交给 AI 排查出处与配套工作流。"
	case rep.Kind == "workflow" && rep.Workflow != nil && rep.Workflow.Format == "ui":
		rep.Status = "needs_ai"
		rep.EscalationReason = "文件为 ComfyUI 画布 UI 格式（非 API 格式），需导出 API JSON 或交给 AI 梳理封装为 Hopper 配方。"
	case rep.Kind == "workflow" && rep.Workflow != nil && len(rep.Workflow.MissingNodes) > 0:
		rep.Status = "needs_ai"
		rep.EscalationReason = fmt.Sprintf("工作流缺少 %d 个 ComfyUI 自定义节点，需要安装节点并测试跑通。", len(rep.Workflow.MissingNodes))
	case missingDeps > 0:
		rep.Status = "needs_deps"
		rep.EscalationReason = fmt.Sprintf("检测到 %d 项依赖缺失，导入前请补齐配套组件或确认是否继续。", missingDeps)
	case (rep.Kind == "diffusion" || rep.Kind == "lora") && len(rep.CompatibleRecipes) == 0:
		rep.Status = "needs_ai"
		rep.EscalationReason = fmt.Sprintf("已识别为 %s（%s），但当前配方库尚无匹配配方，可先归位再交由 AI 搭建新配方。", rep.Arch, rep.Kind)
	default:
		rep.Status = "ready"
	}

	rep.AIHandoffPrompt = buildAIHandoffPrompt(*rep)
}

func buildAIHandoffPrompt(rep InspectReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请帮我接入这个本地资产到 Hopper / ComfyUI 工作流：\n")
	fmt.Fprintf(&b, "- 文件路径: %s (%.1f MB)\n", rep.Path, rep.SizeMB)
	fmt.Fprintf(&b, "- 初步识别: format=%s, kind=%s, arch=%s", rep.Format, rep.Kind, rep.Arch)
	if rep.AdapterFormat != "" {
		fmt.Fprintf(&b, " (%s)", rep.AdapterFormat)
	}
	if rep.DType != "" {
		fmt.Fprintf(&b, ", dtype=%s", rep.DType)
	}
	fmt.Fprintf(&b, ", confidence=%s\n", rep.Confidence)
	if len(rep.Signals) > 0 {
		fmt.Fprintf(&b, "- 头文件指纹: %s\n", strings.Join(rep.Signals, "; "))
	}
	if rep.SuggestedDest != "" {
		fmt.Fprintf(&b, "- 建议目标路径: %s\n", rep.SuggestedDest)
	}
	if rep.EscalationReason != "" {
		fmt.Fprintf(&b, "- 需处理问题: %s\n", rep.EscalationReason)
	}
	if rep.Workflow != nil {
		if len(rep.Workflow.MissingNodes) > 0 {
			fmt.Fprintf(&b, "- 缺失节点: %s\n", strings.Join(rep.Workflow.MissingNodes, ", "))
		}
		if len(rep.Workflow.MissingModels) > 0 {
			names := make([]string, 0, len(rep.Workflow.MissingModels))
			for _, m := range rep.Workflow.MissingModels {
				names = append(names, m.Filename)
			}
			fmt.Fprintf(&b, "- 缺失模型: %s\n", strings.Join(names, ", "))
		}
	}
	for _, d := range rep.Dependencies {
		if d.Status == "missing" {
			fmt.Fprintf(&b, "- 依赖缺失 [%s]: %s (%s)\n", d.Role, d.Label, d.Hint)
		}
	}
	fmt.Fprintf(&b, "要求：1) 核实推荐采样参数/触发词或预测模式；2) 补齐缺失依赖或生成标准 Hopper workflow_api.json + schema.json；3) 通过 hopper_register_recipe(require_approval=true) 推入收件箱或实测跑通首图。")
	return b.String()
}

func isInsideAnyRoot(clean string, roots []config.ModelRoot) bool {
	low := strings.ToLower(clean)
	for _, mr := range roots {
		if strings.TrimSpace(mr.Path) == "" {
			continue
		}
		if rAbs, err := filepath.Abs(mr.Path); err == nil {
			rLow := strings.TrimRight(strings.ToLower(rAbs), `\/`)
			if strings.HasPrefix(low, rLow+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}
