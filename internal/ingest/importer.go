package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hopper/internal/catalog"
	"hopper/internal/config"
	"hopper/internal/workflow"
)

// Import executes a verified atomic file import (or workflow recipe registration)
// following safe copy-first semantics: .hopper.part temp file -> size check -> atomic rename,
// with optional same-volume Move or Recycle Bin cleanup of the source file.
func Import(cfg config.Config, recipes []workflow.Recipe, req ImportRequest) (ImportResult, error) {
	srcClean, err := filepath.Abs(filepath.Clean(strings.TrimSpace(req.SourcePath)))
	if err != nil {
		return ImportResult{Error: err.Error()}, err
	}
	srcInfo, err := os.Stat(srcClean)
	if err != nil {
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}
	if srcInfo.IsDir() {
		expanded, eErr := ExpandAssetPaths([]string{srcClean}, 2)
		if eErr == nil && len(expanded) == 1 {
			srcClean = expanded[0]
			srcInfo, err = os.Stat(srcClean)
			if err != nil {
				return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
			}
		} else {
			err := fmt.Errorf("源路径是文件夹（包含 %d 个候选文件），请传入具体文件或先批量体检", len(expanded))
			return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
		}
	}

	rep, err := Inspect(cfg, recipes, srcClean, Options{SkipComfyProbe: true})
	if err != nil {
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}

	// Branch A: ComfyUI API Workflow JSON -> register directly into cfg.RecipesDir
	if rep.Kind == "workflow" {
		if rep.Workflow == nil || rep.Workflow.Format != "api" {
			err := fmt.Errorf("该 JSON 为 ComfyUI 画布 UI 格式，请先在 ComfyUI 中选择 Export (API) 再导入，或复制诊断摘要交给 AI 整理")
			return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
		}
		raw, rErr := os.ReadFile(srcClean)
		if rErr != nil {
			return ImportResult{SourcePath: srcClean, Error: rErr.Error()}, rErr
		}
		var wf map[string]any
		if uErr := json.Unmarshal(raw, &wf); uErr != nil {
			return ImportResult{SourcePath: srcClean, Error: uErr.Error()}, uErr
		}
		stem := strings.TrimSuffix(filepath.Base(srcClean), filepath.Ext(srcClean))
		id := strings.TrimSpace(req.WorkflowID)
		name := strings.TrimSpace(req.WorkflowName)
		if id == "" {
			id = stem
		}
		if name == "" {
			name = stem
		}
		var sc workflow.Schema
		if strings.TrimSpace(req.WorkflowSchemaJSON) != "" {
			if uErr := json.Unmarshal([]byte(req.WorkflowSchemaJSON), &sc); uErr != nil {
				return ImportResult{SourcePath: srcClean, Error: fmt.Sprintf("无效的 schema.json: %v", uErr)}, uErr
			}
			sc.ID = id
			sc.Name = name
		} else {
			sc = workflow.InferSchema(id, name, wf)
		}
		rec, sErr := workflow.SaveRecipe(cfg.RecipesDir, sc, wf)
		if sErr != nil {
			return ImportResult{SourcePath: srcClean, Error: sErr.Error()}, sErr
		}
		trashed := false
		trashNote := ""
		if req.TrashSource {
			if tErr := catalog.TrashFile(srcClean); tErr == nil {
				trashed = true
				trashNote = "，源文件已安全移入回收站"
			} else {
				trashNote = fmt.Sprintf("（源文件移入回收站失败：%v，原件已保留）", tErr)
			}
		}
		return ImportResult{
			OK:            true,
			Action:        "registered_recipe",
			SourcePath:    srcClean,
			DestPath:      rec.Dir,
			RecipeID:      rec.Schema.ID,
			SourceTrashed: trashed,
			Message:       fmt.Sprintf("已注册工作流配方：%s (%s)%s", rec.Schema.Name, rec.Schema.ID, trashNote),
		}, nil
	}

	// Branch B: Binary model / LoRA / VAE / TextEncoder / Upscaler
	targetRoot := strings.TrimSpace(req.TargetRoot)
	if targetRoot == "" {
		targetRoot = rep.TargetRoot
	}
	if targetRoot == "" {
		err := fmt.Errorf("未配置模型根目录，请先在「设置」中配置模型目录或指定 target_root")
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}
	targetRoot, err = filepath.Abs(filepath.Clean(targetRoot))
	if err != nil {
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}

	subdir := strings.TrimSpace(req.Subdir)
	if subdir == "" {
		subdir = rep.SuggestedSubdir
	}
	if subdir == "" {
		err := fmt.Errorf("无法自动推断目标子目录，请手动指定分类子目录（如 checkpoints / diffusion_models / loras）")
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}
	cleanSubdir, err := sanitizeSubdir(subdir)
	if err != nil {
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = filepath.Base(srcClean)
	}
	filename = filepath.Base(filename)
	if filename == "" || filename == "." || filename == ".." {
		err := fmt.Errorf("无效的目标文件名")
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}

	destDir := filepath.Join(targetRoot, cleanSubdir)
	destPath := filepath.Join(destDir, filename)

	// Guard against path escape outside targetRoot
	relCheck, rErr := filepath.Rel(targetRoot, destPath)
	if rErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		err := fmt.Errorf("目标路径越界，已拒绝写入")
		return ImportResult{SourcePath: srcClean, Error: err.Error()}, err
	}

	policy := strings.ToLower(strings.TrimSpace(req.ConflictPolicy))
	if policy == "" {
		policy = "abort"
	}

	var destExists bool
	if dstInfo, sErr := os.Stat(destPath); sErr == nil {
		if os.SameFile(srcInfo, dstInfo) {
			metaSaved := saveOptionalLoraMeta(rep, filename, req.LoraMeta)
			return ImportResult{
				OK:            true,
				Action:        "skipped",
				SourcePath:    srcClean,
				DestPath:      destPath,
				LoraMetaSaved: metaSaved,
				Message:       "文件已在目标位置，无需重复复制",
			}, nil
		}
		destExists = true
		switch policy {
		case "skip":
			return ImportResult{
				OK:         true,
				Action:     "skipped",
				SourcePath: srcClean,
				DestPath:   destPath,
				Message:    "目标已存在同名文件，已跳过",
			}, nil
		case "overwrite":
			// allowed
		default:
			err := fmt.Errorf("目标已存在同名文件：%s（可选择跳过或覆盖）", destPath)
			return ImportResult{SourcePath: srcClean, DestPath: destPath, Error: err.Error()}, err
		}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return ImportResult{SourcePath: srcClean, DestPath: destPath, Error: err.Error()}, err
	}

	// Fast same-volume Move when TrashSource=true and destination does not need overwrite
	if req.TrashSource && !destExists && sameVolume(srcClean, destPath) {
		if rErr := os.Rename(srcClean, destPath); rErr == nil {
			metaSaved := saveOptionalLoraMeta(rep, filename, req.LoraMeta)
			return ImportResult{
				OK:            true,
				Action:        "moved",
				SourcePath:    srcClean,
				DestPath:      destPath,
				BytesWritten:  srcInfo.Size(),
				SourceTrashed: false,
				LoraMetaSaved: metaSaved,
				Message:       fmt.Sprintf("同卷瞬移归位完成：%s", destPath),
			}, nil
		}
	}

	// Atomic streaming copy: src -> destPath.hopper.part -> verify size -> rename
	written, err := atomicCopyFile(srcClean, destPath, srcInfo.Size())
	if err != nil {
		return ImportResult{SourcePath: srcClean, DestPath: destPath, Error: err.Error()}, err
	}

	trashed := false
	trashNote := ""
	if req.TrashSource {
		if tErr := catalog.TrashFile(srcClean); tErr == nil {
			trashed = true
			trashNote = "，源文件已安全移入回收站"
		} else {
			trashNote = fmt.Sprintf("（源文件移入回收站失败：%v，原件已保留）", tErr)
		}
	}

	metaSaved := saveOptionalLoraMeta(rep, filename, req.LoraMeta)
	return ImportResult{
		OK:            true,
		Action:        "copied",
		SourcePath:    srcClean,
		DestPath:      destPath,
		BytesWritten:  written,
		SourceTrashed: trashed,
		LoraMetaSaved: metaSaved,
		Message:       fmt.Sprintf("已安全复制归位至 %s%s", destPath, trashNote),
	}, nil
}

func atomicCopyFile(srcPath, destPath string, expectedSize int64) (int64, error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer in.Close()

	out, err := os.CreateTemp(filepath.Dir(destPath), filepath.Base(destPath)+".*.hopper.part")
	if err != nil {
		return 0, err
	}
	partPath := out.Name()
	_ = out.Chmod(0o644)

	buf := make([]byte, 4*1024*1024) // 4 MB streaming buffer for multi-GB weights
	written, copyErr := io.CopyBuffer(out, in, buf)
	syncErr := out.Sync()
	closeErr := out.Close()

	if copyErr != nil {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("复制失败: %w", copyErr)
	}
	if syncErr != nil {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("落盘同步失败: %w", syncErr)
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("关闭临时文件失败: %w", closeErr)
	}
	if written != expectedSize {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("字节校验失败：期望 %d，实际写入 %d", expectedSize, written)
	}

	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("原子落盘重命名失败（原有目标文件已保留）: %w", err)
	}
	return written, nil
}

func saveOptionalLoraMeta(rep InspectReport, filename string, custom *catalog.UserLoraMetaRecord) bool {
	if custom != nil {
		rec := *custom
		rec.Filename = filename
		if rec.Arch == "" && rep.Arch != "" && rep.Arch != "Unknown" {
			rec.Arch = rep.Arch
		}
		if rec.Strength <= 0 {
			rec.Strength = rep.SuggestedStrength
			if rec.Strength <= 0 {
				rec.Strength = 0.8
			}
		}
		return catalog.SaveUserLoraMeta(rec) == nil
	}
	if rep.Kind == "lora" && (len(rep.SuggestedTriggers) > 0 || (rep.Arch != "" && rep.Arch != "Unknown")) {
		rec := catalog.UserLoraMetaRecord{
			Filename: filename,
			Arch:     rep.Arch,
			Strength: rep.SuggestedStrength,
			Triggers: rep.SuggestedTriggers,
		}
		return catalog.SaveUserLoraMetaIfMissing(rec) == nil
	}
	return false
}

func sanitizeSubdir(raw string) (string, error) {
	slash := filepath.ToSlash(strings.TrimSpace(raw))
	parts := strings.Split(slash, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		if p == ".." || strings.ContainsAny(p, `:*?"<>|`) {
			return "", fmt.Errorf("子目录包含非法路径段: %q", p)
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return "", fmt.Errorf("子目录不能为空")
	}
	return filepath.Join(clean...), nil
}

func sameVolume(a, b string) bool {
	va := filepath.VolumeName(a)
	vb := filepath.VolumeName(b)
	if va != "" || vb != "" {
		return strings.EqualFold(va, vb)
	}
	return true
}
