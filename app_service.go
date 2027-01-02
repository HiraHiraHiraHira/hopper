package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"hopper/internal/catalog"
	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/gpu"
	"hopper/internal/inbox"
	"hopper/internal/ingest"
	"hopper/internal/project"
	"hopper/internal/workflow"
	"hopper/recipes"
)

type FileDropPayload struct {
	Paths []string `json:"paths"`
}

// HopperService is the MyGo-bound Go backend shared by the desktop UI and local file server.
type HopperService struct {
	mu           sync.RWMutex
	cfg          config.Config
	inboxStore   *inbox.Store
	projectStore *project.Store
	queue        *gpu.Queue
	lastSnap     gpu.TelemetrySnapshot

	catalogCache *catalog.CatalogSnapshot
	catalogAt    time.Time

	objInfoCache *comfy.ObjectInfo
	objInfoAt    time.Time

	mainWin   *mygo.Window
	flyoutWin *mygo.Window
	onQuit    func()

	allowedMu      sync.RWMutex
	sessionAllowed map[string]bool

	favMu     sync.RWMutex
	favorites map[string]bool
}

func NewHopperService() *HopperService {
	cfg, _ := config.Load()
	inb := inbox.NewStore(cfg.InboxDir)
	proj := project.NewStore(cfg.ProjectsDir)

	s := &HopperService{
		cfg:            cfg,
		inboxStore:     inb,
		projectStore:   proj,
		sessionAllowed: map[string]bool{},
		favorites:      map[string]bool{},
	}
	s.loadFavorites()
	s.queue = gpu.NewQueue(
		s.GetConfig,
		s.loadAllRecipesSlice,
		inb,
		proj,
		func(snap gpu.QueueSnapshot) {
			s.mu.RLock()
			mw := s.mainWin
			s.mu.RUnlock()
			if mw != nil && !mw.IsDestroyed() {
				_ = QueueEvent.Emit(mw, snap)
			}
		},
	)
	return s
}

func (s *HopperService) setWindows(mainWin *mygo.Window, onQuit func()) {
	s.mu.Lock()
	s.mainWin = mainWin
	s.onQuit = onQuit
	s.mu.Unlock()
}

func (s *HopperService) setFlyout(flyout *mygo.Window) {
	s.mu.Lock()
	s.flyoutWin = flyout
	s.mu.Unlock()
}

func (s *HopperService) loadAllRecipesSlice() []workflow.Recipe {
	cfg := s.GetConfig()
	builtin, _ := recipes.LoadBuiltin()
	dirs := append([]string{cfg.RecipesDir}, cfg.ExtraRecipesDirs...)
	userRecs, _ := workflow.LoadAll(dirs)
	for i := range userRecs {
		userRecs[i].Source = "user"
	}
	return workflow.MergeRecipes(builtin, userRecs)
}

// --- Config ---

func (s *HopperService) GetConfig() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *HopperService) GetConfigPath() string {
	return config.ConfigPath()
}

func (s *HopperService) SaveConfig(next config.Config) (config.Config, error) {
	if err := config.Save(next); err != nil {
		return s.GetConfig(), err
	}
	reloaded, err := config.Load()
	if err != nil {
		return next, err
	}
	s.mu.Lock()
	s.cfg = reloaded
	s.catalogCache = nil
	s.objInfoCache = nil
	s.mu.Unlock()
	s.inboxStore.SetDir(reloaded.InboxDir)
	s.projectStore.SetDir(reloaded.ProjectsDir)
	return reloaded, nil
}

// AutoDetectEnvironment probes local ComfyUI, extra_model_paths.yaml, and local LLM endpoints.
func (s *HopperService) AutoDetectEnvironment() config.DiscoveryResult {
	return config.DiscoverEnvironment()
}

// --- Telemetry & Services ---

func (s *HopperService) collectSnapshot() gpu.TelemetrySnapshot {
	cfg := s.GetConfig()
	gpuSt, procs := gpu.QueryGPU(cfg.MinFreeVRAMMiB)
	disks := gpu.QueryDisks(cfg)
	svcs, active := gpu.QueryServices(cfg.Services)
	qSnap := s.queue.Snapshot()
	comfyOK := comfy.NewClient(cfg.ComfyURL).Ping()
	snap := gpu.TelemetrySnapshot{
		Timestamp:    time.Now().UnixMilli(),
		GPU:          gpuSt,
		Processes:    procs,
		Disks:        disks,
		Services:     svcs,
		ComfyOnline:  comfyOK,
		ActiveCount:  active,
		PendingInbox: s.inboxStore.PendingCount(),
		QueuePending: len(qSnap.Pending),
		QueueRunning: qSnap.Running != nil,
	}
	s.mu.Lock()
	s.lastSnap = snap
	s.mu.Unlock()
	return snap
}

func (s *HopperService) GetTelemetry() gpu.TelemetrySnapshot {
	s.mu.RLock()
	snap := s.lastSnap
	s.mu.RUnlock()
	if snap.Timestamp == 0 {
		return s.collectSnapshot()
	}
	return snap
}

func (s *HopperService) RefreshTelemetry() gpu.TelemetrySnapshot {
	return s.collectSnapshot()
}

func (s *HopperService) StartService(key string, exclusive bool) error {
	return gpu.StartService(s.GetConfig(), key, exclusive)
}

func (s *HopperService) StopService(key string) error {
	return gpu.StopService(s.GetConfig(), key)
}

func (s *HopperService) ReleaseVRAM(excludeKey string) (gpu.Status, error) {
	return gpu.ReleaseVRAM(s.GetConfig(), excludeKey)
}

func (s *HopperService) KillGPUProcess(pid int) error {
	return gpu.KillPID(pid)
}

// --- Declarative Recipes ---

func (s *HopperService) GetRecipes() []workflow.Recipe {
	return s.loadAllRecipesSlice()
}

func (s *HopperService) SaveRecipeVariant(baseID, newID, newName string, overrides map[string]any) (workflow.Recipe, error) {
	all := s.loadAllRecipesSlice()
	for _, r := range all {
		if r.Schema.ID == baseID {
			return workflow.SaveVariant(s.GetConfig().RecipesDir, r, newID, newName, overrides)
		}
	}
	return workflow.Recipe{}, fmt.Errorf("base recipe %q not found", baseID)
}

func (s *HopperService) InferRecipeSchema(id, name, rawWorkflowJSON string) (workflow.Schema, error) {
	var wf map[string]any
	if err := json.Unmarshal([]byte(rawWorkflowJSON), &wf); err != nil {
		return workflow.Schema{}, fmt.Errorf("无效的 ComfyUI API JSON：%w", err)
	}
	return workflow.InferSchema(id, name, wf), nil
}

func (s *HopperService) ImportComfyWorkflow(id, name, rawWorkflowJSON, rawSchemaJSON string) (workflow.Recipe, error) {
	var wf map[string]any
	if err := json.Unmarshal([]byte(rawWorkflowJSON), &wf); err != nil {
		return workflow.Recipe{}, fmt.Errorf("无效的 ComfyUI workflow_api.json：%w", err)
	}
	var sc workflow.Schema
	if strings.TrimSpace(rawSchemaJSON) != "" {
		if err := json.Unmarshal([]byte(rawSchemaJSON), &sc); err != nil {
			return workflow.Recipe{}, fmt.Errorf("无效的 schema.json：%w", err)
		}
	} else {
		sc = workflow.InferSchema(id, name, wf)
	}
	if strings.TrimSpace(id) != "" {
		sc.ID = id
	}
	if strings.TrimSpace(name) != "" {
		sc.Name = name
	}
	return workflow.SaveRecipe(s.GetConfig().RecipesDir, sc, wf)
}

func (s *HopperService) DeleteUserRecipe(id string) error {
	dir := filepath.Join(s.GetConfig().RecipesDir, filepath.Base(strings.TrimSpace(id)))
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("用户配方不存在")
	}
	return os.RemoveAll(dir)
}

// RenameRecipe updates a recipe's display name and description.
// For built-in recipes, it saves an upgrade-safe user override under ~/.hopper/recipes/<id>/.
func (s *HopperService) RenameRecipe(id, newName, newDescription string) (workflow.Recipe, error) {
	trimmedName := strings.TrimSpace(newName)
	if trimmedName == "" {
		return workflow.Recipe{}, fmt.Errorf("配方名称不能为空")
	}
	all := s.loadAllRecipesSlice()
	for _, r := range all {
		if r.Schema.ID == id {
			sc := r.Schema
			sc.Name = trimmedName
			sc.Description = strings.TrimSpace(newDescription)
			if sc.Author == "" || sc.Author == "builtin" {
				sc.Author = "user"
			}
			saved, err := workflow.SaveRecipe(s.GetConfig().RecipesDir, sc, r.WorkflowAPI)
			if err != nil {
				return workflow.Recipe{}, err
			}
			if r.Source == "builtin" || r.OverridesBuiltin {
				saved.OverridesBuiltin = true
			}
			return saved, nil
		}
	}
	return workflow.Recipe{}, fmt.Errorf("未找到配方 %q", id)
}

// UpdateLoraMeta saves user-edited recommended strength, trigger words, and notes into ~/.hopper/user_lora_meta.json.
func (s *HopperService) UpdateLoraMeta(rec catalog.UserLoraMetaRecord) error {
	if err := catalog.SaveUserLoraMeta(rec); err != nil {
		return err
	}
	s.mu.Lock()
	s.catalogCache = nil
	s.mu.Unlock()
	return nil
}

// --- Execution Queue ---

func (s *HopperService) GetQueue() gpu.QueueSnapshot {
	return s.queue.Snapshot()
}

func (s *HopperService) EnqueueRecipe(recipeID string, params map[string]any, projectSlug, sourceAssetID, inboxItemID, title string) gpu.JobItem {
	item, _ := s.queue.Enqueue(gpu.JobRequest{
		Kind:          "recipe",
		RecipeID:      recipeID,
		Title:         title,
		Params:        params,
		ProjectSlug:   projectSlug,
		SourceAssetID: sourceAssetID,
		InboxItemID:   inboxItemID,
		CreatedBy:     "human",
	})
	return item
}

func (s *HopperService) EnqueueRunner(runnerID string, params map[string]any, projectSlug, sourceAssetID, title string) gpu.JobItem {
	item, _ := s.queue.Enqueue(gpu.JobRequest{
		Kind:          "runner",
		RunnerID:      runnerID,
		Title:         title,
		Params:        params,
		ProjectSlug:   projectSlug,
		SourceAssetID: sourceAssetID,
		CreatedBy:     "human",
	})
	return item
}

func (s *HopperService) CancelJob(jobID string) bool {
	return s.queue.Cancel(jobID)
}

// --- LOA Handoff Inbox ---

func (s *HopperService) ListInbox(status string) ([]inbox.Item, error) {
	return s.inboxStore.List(status)
}

func (s *HopperService) PushInboxDraft(item inbox.Item) (inbox.Item, error) {
	return s.inboxStore.Push(item)
}

func (s *HopperService) UpdateInboxParams(id string, params map[string]any, projectSlug string) (inbox.Item, error) {
	return s.inboxStore.UpdateParams(id, params, projectSlug)
}

// ApproveInboxItem executes a draft in the GPU queue or installs a proposed workflow recipe.
func (s *HopperService) ApproveInboxItem(id string) (map[string]any, error) {
	it, err := s.inboxStore.Get(id)
	if err != nil {
		return nil, err
	}
	if it.Kind == "recipe_proposal" {
		if it.ProposedSchema == nil || len(it.ProposedWorkflow) == 0 {
			return nil, fmt.Errorf("配方提案缺少 schema 或 workflow_api")
		}
		rec, err := workflow.SaveRecipe(s.GetConfig().RecipesDir, *it.ProposedSchema, it.ProposedWorkflow)
		if err != nil {
			return nil, err
		}
		updated, _ := s.inboxStore.SetStatus(id, "done", "", nil, "")
		return map[string]any{"kind": "recipe_proposal", "recipe": rec.Schema, "item": updated}, nil
	}

	job, _ := s.queue.Enqueue(gpu.JobRequest{
		Kind:          "recipe",
		RecipeID:      it.RecipeID,
		Title:         it.Title,
		Params:        it.Params,
		ProjectSlug:   it.ProjectSlug,
		SourceAssetID: it.SourceAssetID,
		InboxItemID:   it.ID,
		CreatedBy:     it.From,
	})
	updated, _ := s.inboxStore.SetStatus(id, "running", job.ID, nil, "")
	return map[string]any{"kind": "draft", "job": job, "item": updated}, nil
}

func (s *HopperService) DismissInboxItem(id string) (inbox.Item, error) {
	return s.inboxStore.SetStatus(id, "dismissed", "", nil, "")
}

// ApproveInboxBatch sequentially approves multiple pending inbox items into the single-GPU FIFO queue
// or adopts recipe proposals safely.
func (s *HopperService) ApproveInboxBatch(ids []string) map[string]any {
	approved := 0
	var errs []string
	for _, id := range ids {
		it, err := s.inboxStore.Get(id)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if it.Status != "pending" {
			continue
		}
		if _, err := s.ApproveInboxItem(id); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", it.Title, err))
			continue
		}
		approved++
	}
	return map[string]any{
		"approved": approved,
		"failed":   len(errs),
		"errors":   errs,
	}
}

// DismissInboxBatch archives multiple inbox items at once.
func (s *HopperService) DismissInboxBatch(ids []string) int {
	count := 0
	for _, id := range ids {
		if _, err := s.inboxStore.SetStatus(id, "dismissed", "", nil, ""); err == nil {
			count++
		}
	}
	return count
}

func (s *HopperService) DeleteInboxItem(id string) error {
	return s.inboxStore.Delete(id)
}

// --- Projects & Lineage ---

func (s *HopperService) ListProjects() ([]project.Project, error) {
	return s.projectStore.List()
}

func (s *HopperService) CreateProject(slug, name, desc string) (project.Project, error) {
	return s.projectStore.Create(slug, name, desc)
}

func (s *HopperService) RenameProject(slug, name, desc string) (project.Project, error) {
	return s.projectStore.Rename(slug, name, desc)
}

func (s *HopperService) DeleteProject(slug string) error {
	return s.projectStore.Delete(slug)
}

func (s *HopperService) GetProjectFilePath(slug string) string {
	return s.projectStore.FilePath(slug)
}

func (s *HopperService) AddProjectAsset(slug string, a project.Asset) (project.Asset, error) {
	if a.Path != "" && a.Width == 0 {
		if fi, err := os.Stat(a.Path); err == nil {
			if w, h, ok := catalog.ReadImageDimsFast(a.Path, fi.ModTime().Unix(), fi.Size()); ok {
				a.Width = w
				a.Height = h
			}
		}
	}
	return s.projectStore.AddAsset(slug, a)
}

func (s *HopperService) UpdateProjectAsset(slug, assetID, stage string, starred bool, note string) (project.Asset, error) {
	st := stage
	star := starred
	nt := note
	return s.projectStore.UpdateAsset(slug, assetID, &st, &star, &nt)
}

func (s *HopperService) RemoveProjectAsset(slug, assetID string) error {
	return s.projectStore.RemoveAsset(slug, assetID)
}

func (s *HopperService) GetAssetLineage(slug, assetID string) (project.LineageInfo, error) {
	return s.projectStore.TraceLineage(slug, assetID)
}

// --- Catalog, Gallery, Metadata & Trash ---

func (s *HopperService) GetCatalog(force bool) catalog.CatalogSnapshot {
	s.mu.RLock()
	if !force && s.catalogCache != nil && time.Since(s.catalogAt) < 45*time.Second {
		cached := *s.catalogCache
		s.mu.RUnlock()
		return cached
	}
	s.mu.RUnlock()

	snap := catalog.ScanCatalog(s.GetConfig())
	s.mu.Lock()
	s.catalogCache = &snap
	s.catalogAt = time.Now()
	s.mu.Unlock()
	return snap
}

// --- ComfyUI /object_info Hydration & Asset Ingestion ---

func (s *HopperService) GetComfyObjectInfo(force bool) comfy.ObjectInfo {
	s.mu.RLock()
	if !force && s.objInfoCache != nil && time.Since(s.objInfoAt) < 45*time.Second {
		cached := *s.objInfoCache
		s.mu.RUnlock()
		return cached
	}
	s.mu.RUnlock()

	cfg := s.GetConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	oi, err := comfy.NewClient(cfg.ComfyURL).FetchObjectInfo(ctx)
	if err != nil {
		return comfy.ObjectInfo{Online: false, Nodes: map[string]comfy.NodeInfo{}}
	}
	s.mu.Lock()
	s.objInfoCache = &oi
	s.objInfoAt = time.Now()
	s.mu.Unlock()
	return oi
}

// GetRecipeFieldOptions hydrates dynamic dropdown choices for model/sampler fields in a recipe
// using ComfyUI /object_info (with graceful offline fallback to scanned local model_roots).
func (s *HopperService) GetRecipeFieldOptions(recipeID string, force bool) map[string][]string {
	out := map[string][]string{}
	recs := s.loadAllRecipesSlice()
	var target *workflow.Recipe
	for i := range recs {
		if recs[i].Schema.ID == recipeID {
			target = &recs[i]
			break
		}
	}
	if target == nil {
		return out
	}

	oi := s.GetComfyObjectInfo(force)
	var cat *catalog.CatalogSnapshot
	getCat := func() catalog.CatalogSnapshot {
		if cat == nil {
			snap := s.GetCatalog(false)
			cat = &snap
		}
		return *cat
	}

	for _, f := range target.Schema.Fields {
		if f.NodeID == "" || f.InputKey == "" {
			continue
		}
		if f.Type == "textarea" || f.Type == "integer" || f.Type == "number" || f.Type == "slider" || f.Type == "boolean" || f.Type == "image" || f.Type == "lora_stack" {
			continue
		}
		nodeRaw, ok := target.WorkflowAPI[f.NodeID]
		if !ok {
			continue
		}
		nodeMap, ok := nodeRaw.(map[string]any)
		if !ok {
			continue
		}
		classType, _ := nodeMap["class_type"].(string)
		if classType == "" {
			continue
		}

		opts := oi.InputOptions(classType, f.InputKey)
		if len(opts) == 0 && !oi.Online {
			// Offline graceful fallback from local catalog
			snap := getCat()
			switch f.InputKey {
			case "ckpt_name":
				for _, m := range snap.Models {
					if m.Kind == "checkpoint" {
						opts = append(opts, m.Name)
					}
				}
			case "unet_name":
				for _, m := range snap.Models {
					if m.Kind == "diffusion" {
						opts = append(opts, m.Name)
					}
				}
			case "lora_name":
				for _, lr := range snap.Loras {
					opts = append(opts, lr.ComfyName)
				}
			}
		}
		if len(opts) > 0 {
			out[f.Key] = opts
		}
	}
	return out
}

// InspectAssets deterministically fingerprints and preflights one or more dropped/picked files
// or wrapper folders containing models, LoRAs, or ComfyUI workflows.
func (s *HopperService) InspectAssets(paths []string) ([]ingest.InspectReport, error) {
	if len(paths) == 0 {
		return []ingest.InspectReport{}, nil
	}
	expanded, err := ingest.ExpandAssetPaths(paths, 2)
	if err != nil {
		return []ingest.InspectReport{}, err
	}
	if len(expanded) == 0 {
		return []ingest.InspectReport{}, fmt.Errorf("未在拖入的文件或目录中发现可导入的模型、LoRA 或工作流")
	}
	s.AllowSessionFiles(expanded)
	cfg := s.GetConfig()
	recs := s.loadAllRecipesSlice()
	oi := s.GetComfyObjectInfo(false)

	reports := make([]ingest.InspectReport, 0, len(expanded))
	for _, p := range expanded {
		rep, err := ingest.Inspect(cfg, recs, p, ingest.Options{
			ObjectInfo:     &oi,
			SkipComfyProbe: !oi.Online,
		})
		if err != nil {
			return reports, err
		}
		reports = append(reports, rep)
	}
	return reports, nil
}

// ImportAsset executes an atomic copy/move import or workflow registration and refreshes caches.
func (s *HopperService) ImportAsset(req ingest.ImportRequest) (ingest.ImportResult, error) {
	cfg := s.GetConfig()
	recs := s.loadAllRecipesSlice()
	res, err := ingest.Import(cfg, recs, req)
	if err != nil {
		return res, err
	}

	// Remember chosen TargetRoot if import_root wasn't explicitly pinned yet
	if strings.TrimSpace(req.TargetRoot) != "" && strings.TrimSpace(cfg.ImportRoot) == "" && res.Action != "registered_recipe" {
		cfg.ImportRoot = filepath.Clean(req.TargetRoot)
		if err := config.Save(cfg); err == nil {
			s.mu.Lock()
			s.cfg = cfg
			s.mu.Unlock()
		}
	}

	s.mu.Lock()
	s.catalogCache = nil
	s.objInfoCache = nil
	s.mu.Unlock()
	return res, nil
}

func (s *HopperService) PickAssetFiles() ([]string, error) {
	filter := "Models, LoRAs & Workflows|*.safetensors;*.gguf;*.sft;*.pth;*.pt;*.json|All Files|*.*"
	picked, err := pickAssetFiles(filter)
	if err != nil {
		return nil, err
	}
	if len(picked) > 0 {
		s.AllowSessionFiles(picked)
	}
	return picked, nil
}

// CheckImportConflict checks live whether a target root + subdir + filename already exists on disk.
func (s *HopperService) CheckImportConflict(sourcePath, targetRoot, subdir, filename string) bool {
	if strings.TrimSpace(targetRoot) == "" || strings.TrimSpace(filename) == "" {
		return false
	}
	cleanRoot := filepath.Clean(strings.TrimSpace(targetRoot))
	dest := filepath.Join(cleanRoot, filepath.FromSlash(strings.TrimSpace(subdir)), filepath.Base(filename))
	if rel, err := filepath.Rel(cleanRoot, dest); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	dstInfo, err := os.Stat(dest)
	if err != nil {
		return false
	}
	if srcInfo, sErr := os.Stat(strings.TrimSpace(sourcePath)); sErr == nil && os.SameFile(srcInfo, dstInfo) {
		return false
	}
	return true
}

func (s *HopperService) GetGallery(rootFilter, kindFilter string, limit int) []catalog.GalleryItem {
	s.favMu.RLock()
	favCopy := make(map[string]bool, len(s.favorites))
	for k, v := range s.favorites {
		favCopy[k] = v
	}
	s.favMu.RUnlock()
	return catalog.ScanGallery(s.GetConfig(), rootFilter, kindFilter, limit, favCopy)
}

func (s *HopperService) ParsePNGMetadata(rawPath string) catalog.PNGMetaInfo {
	safe, ok := s.isSafeMediaPath(rawPath)
	if !ok {
		return catalog.PNGMetaInfo{Found: false, Seed: -1, Loras: []string{}}
	}
	return catalog.ParsePNGMetadata(safe)
}

func (s *HopperService) favoritesFile() string {
	return filepath.Join(config.HomeDir(), "favorites.json")
}

func (s *HopperService) loadFavorites() {
	s.favMu.Lock()
	defer s.favMu.Unlock()
	raw, err := os.ReadFile(s.favoritesFile())
	if err != nil {
		return
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		for _, p := range list {
			s.favorites[strings.ToLower(filepath.Clean(p))] = true
		}
	}
}

func (s *HopperService) ToggleFavorite(rawPath string) bool {
	clean, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return false
	}
	low := strings.ToLower(clean)
	s.favMu.Lock()
	next := !s.favorites[low]
	if next {
		s.favorites[low] = true
	} else {
		delete(s.favorites, low)
	}
	list := make([]string, 0, len(s.favorites))
	for k, v := range s.favorites {
		if v {
			list = append(list, k)
		}
	}
	sort.Strings(list)
	b, _ := json.MarshalIndent(list, "", "  ")
	_ = os.WriteFile(s.favoritesFile(), b, 0o644)
	s.favMu.Unlock()
	return next
}

func (s *HopperService) MoveToRecycleBin(rawPath string) error {
	cfg := s.GetConfig()
	roots := []string{cfg.OutputDir}
	for _, gr := range cfg.GalleryRoots {
		roots = append(roots, gr.Path)
	}
	return catalog.MoveToRecycleBin(rawPath, roots)
}

// --- Local Prompt Polishing via OpenAI-compatible Local LLM ---

func (s *HopperService) PolishPrompt(rawPrompt, style string) (string, error) {
	rawPrompt = strings.TrimSpace(rawPrompt)
	if rawPrompt == "" {
		return "", fmt.Errorf("请先输入简短描述")
	}
	cfg := s.GetConfig()
	cli := &http.Client{Timeout: 18 * time.Second}
	sys := "You are an expert prompt craftsperson for modern diffusion models. Rewrite the user's idea into a vivid, concrete, cohesive English visual prompt with lighting, lens, composition, and surface detail. Return ONLY the refined prompt text."
	if style == "anime" {
		sys = "You are an expert Danbooru & anime illustration prompt director. Expand the user's idea into clean, precise anime tags and lighting cues. Return ONLY the prompt."
	} else if style == "chinese" {
		sys = "你是专业视觉导演。请把用户的一句话扩写为画面感极强、光影和材质明确的中文生图提示词，仅输出提示词正文。"
	}

	for _, ep := range cfg.PolishEndpoints {
		base := strings.TrimRight(strings.TrimSpace(ep), "/")
		if base == "" {
			continue
		}
		mResp, err := cli.Get(base + "/models")
		if err != nil || mResp.StatusCode != 200 {
			if mResp != nil {
				mResp.Body.Close()
			}
			continue
		}
		mRaw, _ := io.ReadAll(mResp.Body)
		mResp.Body.Close()
		var ml struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(mRaw, &ml) != nil || len(ml.Data) == 0 {
			continue
		}
		body, _ := json.Marshal(map[string]any{
			"model": ml.Data[0].ID,
			"messages": []map[string]string{
				{"role": "system", "content": sys},
				{"role": "user", "content": rawPrompt},
			},
			"temperature": 0.65,
			"max_tokens":  280,
		})
		resp, err := cli.Post(base+"/chat/completions", "application/json", bytes.NewReader(body))
		if err != nil || resp.StatusCode != 200 {
			if resp != nil {
				resp.Body.Close()
			}
			continue
		}
		cRaw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var cr struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(cRaw, &cr) == nil && len(cr.Choices) > 0 {
			txt := strings.TrimSpace(cr.Choices[0].Message.Content)
			if idx := strings.LastIndex(txt, "</think>"); idx >= 0 {
				txt = strings.TrimSpace(txt[idx+len("</think>"):])
			}
			if txt != "" {
				return txt, nil
			}
		}
	}
	return "", fmt.Errorf("未检测到在线本地润色 LLM（可在设置中配置 OpenAI 兼容端点）")
}

// --- Desktop Helpers & Native Dialogs ---

func (s *HopperService) AllowSessionFiles(paths []string) {
	s.allowedMu.Lock()
	defer s.allowedMu.Unlock()
	for _, p := range paths {
		if clean, err := filepath.Abs(filepath.Clean(p)); err == nil {
			s.sessionAllowed[strings.ToLower(clean)] = true
		}
	}
}

func (s *HopperService) PickMediaFile(kind string) (string, error) {
	filter := "Media Files|*.png;*.jpg;*.jpeg;*.webp;*.mp4;*.webm;*.mov;*.wav;*.mp3;*.flac;*.glb|All Files|*.*"
	if kind == "image" {
		filter = "Images|*.png;*.jpg;*.jpeg;*.webp|All Files|*.*"
	} else if kind == "video" {
		filter = "Videos|*.mp4;*.webm;*.mov;*.mkv|All Files|*.*"
	} else if kind == "audio" {
		filter = "Audio|*.wav;*.mp3;*.flac;*.ogg;*.m4a|All Files|*.*"
	} else if kind == "json" {
		filter = "ComfyUI Workflow JSON|*.json|All Files|*.*"
	} else if kind == "asset" {
		filter = "Models, LoRAs & Workflows|*.safetensors;*.gguf;*.sft;*.pth;*.pt;*.json|All Files|*.*"
	}
	picked, err := pickMediaFile(filter)
	if err != nil {
		return "", err
	}
	if picked != "" {
		s.AllowSessionFiles([]string{picked})
	}
	return picked, nil
}

func (s *HopperService) ReadTextFile(rawPath string) (string, error) {
	clean, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return "", err
	}
	s.allowedMu.RLock()
	ok := s.sessionAllowed[strings.ToLower(clean)]
	s.allowedMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("未授权读取此路径")
	}
	b, err := os.ReadFile(clean)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *HopperService) OpenPath(rawPath string) error {
	if strings.TrimSpace(rawPath) == "" {
		return nil
	}
	return openPath(rawPath)
}

func (s *HopperService) RevealInExplorer(rawPath string) error {
	if strings.TrimSpace(rawPath) == "" {
		return nil
	}
	return revealInExplorer(rawPath)
}

func (s *HopperService) OpenURL(rawURL string) error {
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		return fmt.Errorf("invalid url")
	}
	return openURL(rawURL)
}

func (s *HopperService) LaunchShortcut(key string) error {
	for _, sc := range s.GetConfig().Shortcuts {
		if sc.Key == key {
			return s.OpenPath(sc.Path)
		}
	}
	return fmt.Errorf("shortcut %q not found", key)
}

func (s *HopperService) ShowMainWindow() {
	s.mu.RLock()
	mw := s.mainWin
	fw := s.flyoutWin
	s.mu.RUnlock()
	if fw != nil && !fw.IsDestroyed() {
		fw.Hide()
	}
	if mw != nil && !mw.IsDestroyed() {
		mw.Show()
		mw.Focus()
	}
}

func (s *HopperService) HideMainWindow() {
	s.mu.RLock()
	mw := s.mainWin
	s.mu.RUnlock()
	if mw != nil && !mw.IsDestroyed() {
		mw.Hide()
	}
}

// SetWindowButtonsTheme syncs native Windows frameless caption glyphs (─ □ ×)
// with the surface underneath the top-right titlebar area (e.g. darkroom Lightbox in light app).
func (s *HopperService) SetWindowButtonsTheme(theme string) {
	s.mu.RLock()
	mw := s.mainWin
	s.mu.RUnlock()
	if mw == nil || mw.IsDestroyed() {
		return
	}
	var src mygo.ThemeSource
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "dark":
		src = mygo.ThemeDark
	case "light":
		src = mygo.ThemeLight
	default:
		src = mygo.ThemeSystem
	}
	mw.SetWindowButtonsTheme(src)
}

func (s *HopperService) QuitApp() {
	s.mu.RLock()
	fn := s.onQuit
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (s *HopperService) GetFileURL(rawPath string) string {
	if strings.TrimSpace(rawPath) == "" {
		return ""
	}
	port := s.GetConfig().HTTPPort
	if port <= 0 {
		port = 7865
	}
	return fmt.Sprintf("http://127.0.0.1:%d/api/file?path=%s", port, url.QueryEscape(rawPath))
}

func (s *HopperService) isSafeMediaPath(rawPath string) (string, bool) {
	if strings.TrimSpace(rawPath) == "" {
		return "", false
	}
	clean, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return "", false
	}
	low := strings.ToLower(clean)

	s.allowedMu.RLock()
	if s.sessionAllowed[low] {
		s.allowedMu.RUnlock()
		return clean, true
	}
	s.allowedMu.RUnlock()

	cfg := s.GetConfig()
	roots := []string{cfg.OutputDir, cfg.PreviewDir, cfg.ProjectsDir, config.HomeDir()}
	for _, gr := range cfg.GalleryRoots {
		roots = append(roots, gr.Path)
	}
	for _, mr := range cfg.ModelRoots {
		roots = append(roots, mr.Path)
	}
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		if rAbs, err := filepath.Abs(r); err == nil {
			rLow := strings.ToLower(rAbs)
			if low == rLow || strings.HasPrefix(low, rLow+`\`) {
				return clean, true
			}
		}
	}

	// Also allow any file explicitly referenced in a project's assets list
	if projs, err := s.projectStore.List(); err == nil {
		for _, p := range projs {
			for _, a := range p.Assets {
				if aAbs, err := filepath.Abs(a.Path); err == nil && strings.EqualFold(aAbs, clean) {
					return clean, true
				}
			}
		}
	}
	return "", false
}

func (s *HopperService) startLocalHTTPServer() {
	port := s.GetConfig().HTTPPort
	if port <= 0 {
		port = 7865
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/focus", func(w http.ResponseWriter, r *http.Request) {
		s.ShowMainWindow()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		safe, ok := s.isSafeMediaPath(r.URL.Query().Get("path"))
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, safe)
	})
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"app":"hopper"}`))
	})

	go func() {
		srv := &http.Server{
			Addr:    fmt.Sprintf("127.0.0.1:%d", port),
			Handler: mux,
		}
		_ = srv.ListenAndServe()
	}()
}
