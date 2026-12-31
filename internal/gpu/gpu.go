package gpu

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/inbox"
	"hopper/internal/project"
	"hopper/internal/runner"
	"hopper/internal/workflow"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")
)

type Status struct {
	OK           bool    `json:"ok"`
	GPUName      string  `json:"gpu_name"`
	TotalMiB     int     `json:"total_mib"`
	UsedMiB      int     `json:"used_mib"`
	FreeMiB      int     `json:"free_mib"`
	UsedPct      float64 `json:"used_pct"`
	GPUUtilPct   int     `json:"gpu_util_pct"`
	TempC        int     `json:"temp_c"`
	SafeForHeavy bool    `json:"safe_for_heavy"`
	Error        string  `json:"error,omitempty"`
}

type Process struct {
	PID     int    `json:"pid"`
	Name    string `json:"name"`
	UsedMiB int    `json:"used_mib"`
	CanKill bool   `json:"can_kill"`
}

type DiskInfo struct {
	Drive    string  `json:"drive"`
	TotalGiB float64 `json:"total_gib"`
	UsedGiB  float64 `json:"used_gib"`
	FreeGiB  float64 `json:"free_gib"`
	UsedPct  float64 `json:"used_pct"`
}

type ServiceState struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Category  string `json:"category"`
	Port      int    `json:"port,omitempty"`
	URL       string `json:"url,omitempty"`
	VRAMHeavy bool   `json:"vram_heavy"`
	Running   bool   `json:"running"`
}

type TelemetrySnapshot struct {
	Timestamp     int64          `json:"timestamp"`
	GPU           Status         `json:"gpu"`
	Processes     []Process      `json:"processes"`
	Disks         []DiskInfo     `json:"disks"`
	Services      []ServiceState `json:"services"`
	ComfyOnline   bool           `json:"comfy_online"`
	ActiveCount   int            `json:"active_count"`
	PendingInbox  int            `json:"pending_inbox"`
	QueuePending  int            `json:"queue_pending"`
	QueueRunning  bool           `json:"queue_running"`
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func findNvidiaSMI() string {
	for _, c := range []string{
		`C:\Windows\System32\nvidia-smi.exe`,
		`C:\Program Files\NVIDIA Corporation\NVSMI\nvidia-smi.exe`,
	} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "nvidia-smi"
}

func QueryGPU(minFreeMiB int) (Status, []Process) {
	if minFreeMiB <= 0 {
		minFreeMiB = 4000
	}
	smi := findNvidiaSMI()
	st := Status{OK: false}
	out, err := hiddenCmd(smi,
		"--query-gpu=name,memory.total,memory.used,memory.free,utilization.gpu,temperature.gpu",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		st.Error = err.Error()
		return st, []Process{}
	}
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(string(out)), "\n")[0])
	parts := strings.Split(line, ",")
	if len(parts) >= 6 {
		total, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
		used, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
		free, _ := strconv.Atoi(strings.TrimSpace(parts[3]))
		util, _ := strconv.Atoi(strings.TrimSpace(parts[4]))
		tempF, _ := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64)
		pct := 0.0
		if total > 0 {
			pct = float64(int((float64(used)/float64(total))*1000)) / 10.0
		}
		st = Status{
			OK:           true,
			GPUName:      strings.TrimSpace(parts[0]),
			TotalMiB:     total,
			UsedMiB:      used,
			FreeMiB:      free,
			UsedPct:      pct,
			GPUUtilPct:   util,
			TempC:        int(tempF + 0.5),
			SafeForHeavy: free >= minFreeMiB,
		}
	}

	procs := make([]Process, 0)
	pOut, pErr := hiddenCmd(smi,
		"--query-compute-apps=pid,process_name,used_memory",
		"--format=csv,noheader,nounits",
	).Output()
	myPID := os.Getpid()
	if pErr == nil {
		for _, ln := range strings.Split(strings.TrimSpace(string(pOut)), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" {
				continue
			}
			cols := strings.Split(ln, ",")
			if len(cols) < 3 {
				continue
			}
			pid, _ := strconv.Atoi(strings.TrimSpace(cols[0]))
			name := filepath.Base(strings.TrimSpace(cols[1]))
			mem, _ := strconv.Atoi(strings.TrimSpace(cols[2]))
			low := strings.ToLower(name)
			canKill := pid != myPID &&
				!strings.Contains(low, "dwm.exe") &&
				!strings.Contains(low, "explorer.exe") &&
				!strings.Contains(low, "csrss.exe") &&
				!strings.Contains(low, "hopper")
			procs = append(procs, Process{
				PID:     pid,
				Name:    name,
				UsedMiB: mem,
				CanKill: canKill,
			})
		}
	}
	return st, procs
}

// QueryDisks inspects existing fixed drives relevant to the active configuration (plus C:).
func QueryDisks(cfg config.Config) []DiskInfo {
	seen := map[string]bool{"C:": true}
	addFromPath := func(p string) {
		vol := strings.ToUpper(filepath.VolumeName(p))
		if len(vol) == 2 && vol[1] == ':' {
			seen[vol] = true
		}
	}
	addFromPath(cfg.OutputDir)
	for _, r := range cfg.ModelRoots {
		addFromPath(r.Path)
	}
	for _, r := range cfg.GalleryRoots {
		addFromPath(r.Path)
	}
	for _, d := range []string{"C:", "D:", "E:"} {
		if _, err := os.Stat(d + `\`); err == nil {
			seen[d] = true
		}
	}
	drives := make([]string, 0, len(seen))
	for k := range seen {
		drives = append(drives, k)
	}
	sort.Strings(drives)

	res := make([]DiskInfo, 0, len(drives))
	for _, d := range drives {
		ptr, err := syscall.UTF16PtrFromString(d + `\`)
		if err != nil {
			continue
		}
		var freeBytes, totalBytes, totalFree uint64
		r1, _, _ := procGetDiskFreeSpaceEx.Call(
			uintptr(unsafe.Pointer(ptr)),
			uintptr(unsafe.Pointer(&freeBytes)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r1 == 0 || totalBytes == 0 {
			continue
		}
		const gib = 1024.0 * 1024.0 * 1024.0
		tot := float64(totalBytes) / gib
		free := float64(freeBytes) / gib
		used := tot - free
		res = append(res, DiskInfo{
			Drive:    d,
			TotalGiB: float64(int(tot*10)) / 10.0,
			UsedGiB:  float64(int(used*10)) / 10.0,
			FreeGiB:  float64(int(free*100)) / 100.0,
			UsedPct:  float64(int((used/tot)*1000)) / 10.0,
		})
	}
	return res
}

func TCPPortOpen(port int) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 160*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func runningImageNames() map[string]bool {
	out, err := hiddenCmd("tasklist", "/FO", "CSV", "/NH").Output()
	m := make(map[string]bool)
	if err != nil {
		return m
	}
	for _, ln := range strings.Split(string(out), "\n") {
		ln = strings.TrimSpace(ln)
		if !strings.HasPrefix(ln, "\"") {
			continue
		}
		end := strings.Index(ln[1:], "\"")
		if end > 0 {
			m[strings.ToLower(ln[1:1+end])] = true
		}
	}
	return m
}

func QueryServices(specs []config.ServiceSpec) ([]ServiceState, int) {
	imgs := runningImageNames()
	out := make([]ServiceState, 0, len(specs))
	active := 0
	for _, sp := range specs {
		running := false
		if sp.Port > 0 {
			running = TCPPortOpen(sp.Port)
		}
		if !running {
			for _, name := range sp.MatchNames {
				if imgs[strings.ToLower(name)] {
					running = true
					break
				}
			}
		}
		if running {
			active++
		}
		out = append(out, ServiceState{
			Key:       sp.Key,
			Name:      sp.Name,
			Group:     sp.Group,
			Category:  sp.Category,
			Port:      sp.Port,
			URL:       sp.URL,
			VRAMHeavy: sp.VRAMHeavy,
			Running:   running,
		})
	}
	return out, active
}

func KillPID(pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return fmt.Errorf("invalid pid")
	}
	return hiddenCmd("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
}

func killPortOwner(port int) {
	if port <= 0 {
		return
	}
	out, err := hiddenCmd("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return
	}
	target := fmt.Sprintf(":%d", port)
	myPID := os.Getpid()
	killed := map[int]bool{}
	for _, ln := range strings.Split(string(out), "\n") {
		if !strings.Contains(ln, "LISTENING") {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 5 {
			continue
		}
		if strings.HasSuffix(fields[1], target) {
			pid, err := strconv.Atoi(fields[len(fields)-1])
			if err == nil && pid > 4 && pid != myPID && !killed[pid] {
				killed[pid] = true
				_ = KillPID(pid)
			}
		}
	}
}

func StopService(cfg config.Config, key string) error {
	for _, sp := range cfg.Services {
		if sp.Key != key {
			continue
		}
		if sp.Key == cfg.ComfyServiceKey {
			_ = comfy.NewClient(cfg.ComfyURL).FreeMemory()
		}
		if sp.Port > 0 {
			killPortOwner(sp.Port)
		}
		for _, img := range sp.MatchNames {
			_ = hiddenCmd("taskkill", "/F", "/T", "/IM", img).Run()
		}
		return nil
	}
	return fmt.Errorf("service %q not configured", key)
}

func ReleaseVRAM(cfg config.Config, excludeKey string) (Status, error) {
	// Ask ComfyUI to drop models first if running
	cli := comfy.NewClient(cfg.ComfyURL)
	if cli.Ping() {
		_ = cli.FreeMemory()
	}
	for _, sp := range cfg.Services {
		if !sp.VRAMHeavy || sp.Key == excludeKey {
			continue
		}
		if sp.Port > 0 && TCPPortOpen(sp.Port) {
			killPortOwner(sp.Port)
		}
		for _, img := range sp.MatchNames {
			_ = hiddenCmd("taskkill", "/F", "/T", "/IM", img).Run()
		}
	}
	time.Sleep(700 * time.Millisecond)
	st, _ := QueryGPU(cfg.MinFreeVRAMMiB)
	return st, nil
}

func StartService(cfg config.Config, key string, exclusive bool) error {
	var target *config.ServiceSpec
	for i := range cfg.Services {
		if cfg.Services[i].Key == key {
			target = &cfg.Services[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("service %q not configured", key)
	}
	if exclusive && target.VRAMHeavy {
		_, _ = ReleaseVRAM(cfg, key)
	}
	if len(target.LaunchCmd) == 0 {
		return fmt.Errorf("service %q has no launch_cmd configured", key)
	}
	cmd := exec.Command(target.LaunchCmd[0], target.LaunchCmd[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if target.WorkDir != "" {
		cmd.Dir = target.WorkDir
	}
	return cmd.Start()
}

// ReleaseVRAMLocked waits for any active Hopper GPU execution across GUI/CLI/MCP
// before unloading ComfyUI and stopping heavy GPU services, preventing mid-run kills.
func ReleaseVRAMLocked(ctx context.Context, cfg config.Config, excludeKey string) (Status, error) {
	unlock, err := AcquireGPULock(ctx)
	if err != nil {
		return Status{OK: false, Error: err.Error()}, err
	}
	defer unlock()
	return ReleaseVRAM(cfg, excludeKey)
}

// --- Single-GPU FIFO Queue ---

type JobRequest struct {
	Kind             string         `json:"kind"` // "recipe" | "runner"
	RecipeID         string         `json:"recipe_id,omitempty"`
	RunnerID         string         `json:"runner_id,omitempty"`
	Title            string         `json:"title,omitempty"`
	Params           map[string]any `json:"params"`
	ProjectSlug      string         `json:"project_slug,omitempty"`
	SourceAssetID    string         `json:"source_asset_id,omitempty"`
	InboxItemID      string         `json:"inbox_item_id,omitempty"`
	CreatedBy        string         `json:"created_by,omitempty"`
	ReleaseVRAMAfter bool           `json:"release_vram_after,omitempty"`
}

type JobItem struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	RecipeID      string         `json:"recipe_id,omitempty"`
	RunnerID      string         `json:"runner_id,omitempty"`
	Title         string         `json:"title"`
	Status        string         `json:"status"` // "queued" | "running" | "done" | "error" | "canceled"
	Stage         string         `json:"stage"`
	Percent       int            `json:"percent"`
	Step          int            `json:"step,omitempty"`
	MaxSteps      int            `json:"max_steps,omitempty"`
	PreviewURI    string         `json:"preview_uri,omitempty"`
	Outputs       []string       `json:"outputs,omitempty"`
	Seed          int64          `json:"seed,omitempty"`
	ProjectSlug   string         `json:"project_slug,omitempty"`
	InboxItemID   string         `json:"inbox_item_id,omitempty"`
	Error         string         `json:"error,omitempty"`
	ElapsedSec    float64        `json:"elapsed_sec,omitempty"`
	CreatedAt     string         `json:"created_at"`
	ResolvedParam map[string]any `json:"resolved_params,omitempty"`
}

type QueueSnapshot struct {
	Running *JobItem  `json:"running"`
	Pending []JobItem `json:"pending"`
	History []JobItem `json:"history"`
}

type queuedTask struct {
	req    JobRequest
	item   JobItem
	doneCh chan JobItem
}

// Queue executes one GPU job at a time with real-time ComfyUI WebSocket streaming & cancel support.
type Queue struct {
	mu           sync.Mutex
	getCfg       func() config.Config
	getRecipes   func() []workflow.Recipe
	inboxStore   *inbox.Store
	projectStore *project.Store
	onUpdate     func(QueueSnapshot)

	running   *queuedTask
	cancelCur context.CancelFunc
	pending   []*queuedTask
	history   []JobItem
	wakeCh    chan struct{}
}

func NewQueue(
	getCfg func() config.Config,
	getRecipes func() []workflow.Recipe,
	inboxStore *inbox.Store,
	projectStore *project.Store,
	onUpdate func(QueueSnapshot),
) *Queue {
	q := &Queue{
		getCfg:       getCfg,
		getRecipes:   getRecipes,
		inboxStore:   inboxStore,
		projectStore: projectStore,
		onUpdate:     onUpdate,
		wakeCh:       make(chan struct{}, 32),
	}
	go q.loop()
	return q
}

func (q *Queue) Enqueue(req JobRequest) (JobItem, <-chan JobItem) {
	if req.Kind == "" {
		if req.RunnerID != "" {
			req.Kind = "runner"
		} else {
			req.Kind = "recipe"
		}
	}
	if req.CreatedBy == "" {
		req.CreatedBy = "human"
	}
	title := req.Title
	if title == "" {
		if req.RecipeID != "" {
			title = req.RecipeID
		} else {
			title = req.RunnerID
		}
	}
	item := JobItem{
		ID:          fmt.Sprintf("job_%d", time.Now().UnixMilli()),
		Kind:        req.Kind,
		RecipeID:    req.RecipeID,
		RunnerID:    req.RunnerID,
		Title:       title,
		Status:      "queued",
		Stage:       "排队中，等待独占 GPU...",
		Percent:     0,
		ProjectSlug: req.ProjectSlug,
		InboxItemID: req.InboxItemID,
		CreatedAt:   time.Now().Format(time.RFC3339),
	}
	t := &queuedTask{req: req, item: item, doneCh: make(chan JobItem, 1)}

	q.mu.Lock()
	q.pending = append(q.pending, t)
	snap := q.snapshotLocked()
	q.mu.Unlock()

	if q.onUpdate != nil {
		q.onUpdate(snap)
	}
	select {
	case q.wakeCh <- struct{}{}:
	default:
	}
	return item, t.doneCh
}

func (q *Queue) Cancel(jobID string) bool {
	q.mu.Lock()
	if q.running != nil && (jobID == "" || q.running.item.ID == jobID) {
		cancel := q.cancelCur
		q.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		_ = comfy.NewClient(q.getCfg().ComfyURL).Interrupt()
		return true
	}
	for i, t := range q.pending {
		if t.item.ID == jobID {
			q.pending = append(q.pending[:i], q.pending[i+1:]...)
			t.item.Status = "canceled"
			t.item.Stage = "已取消"
			t.doneCh <- t.item
			q.history = append([]JobItem{t.item}, q.history...)
			snap := q.snapshotLocked()
			q.mu.Unlock()
			if q.onUpdate != nil {
				q.onUpdate(snap)
			}
			return true
		}
	}
	q.mu.Unlock()
	return false
}

func (q *Queue) Snapshot() QueueSnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.snapshotLocked()
}

func (q *Queue) snapshotLocked() QueueSnapshot {
	var runCopy *JobItem
	if q.running != nil {
		c := q.running.item
		runCopy = &c
	}
	pend := make([]JobItem, 0, len(q.pending))
	for _, t := range q.pending {
		pend = append(pend, t.item)
	}
	hist := make([]JobItem, len(q.history))
	copy(hist, q.history)
	return QueueSnapshot{
		Running: runCopy,
		Pending: pend,
		History: hist,
	}
}

func (q *Queue) notify() {
	if q.onUpdate == nil {
		return
	}
	q.mu.Lock()
	snap := q.snapshotLocked()
	q.mu.Unlock()
	q.onUpdate(snap)
}

func (q *Queue) loop() {
	for range q.wakeCh {
		for {
			q.mu.Lock()
			if len(q.pending) == 0 {
				q.mu.Unlock()
				break
			}
			task := q.pending[0]
			q.pending = q.pending[1:]
			ctx, cancel := context.WithCancel(context.Background())
			task.item.Status = "running"
			task.item.Stage = "正在检查 GPU 与引擎..."
			task.item.Percent = 3
			q.running = task
			q.cancelCur = cancel
			q.mu.Unlock()

			q.notify()
			q.executeTask(ctx, task)
			cancel()

			q.mu.Lock()
			q.running = nil
			q.cancelCur = nil
			q.history = append([]JobItem{task.item}, q.history...)
			if len(q.history) > 40 {
				q.history = q.history[:40]
			}
			q.mu.Unlock()

			task.doneCh <- task.item
			close(task.doneCh)
			q.notify()
		}
	}
}

func (q *Queue) executeTask(ctx context.Context, task *queuedTask) {
	cfg := q.getCfg()
	t0 := time.Now()
	if task.req.InboxItemID != "" && q.inboxStore != nil {
		_, _ = q.inboxStore.SetStatus(task.req.InboxItemID, "running", task.item.ID, nil, "")
	}

	q.updateRunning(task, "等待跨进程 GPU 独占锁...", 4, 0, 0, "")
	unlockGPU, lockErr := AcquireGPULock(ctx)
	if lockErr != nil {
		task.item.ElapsedSec = float64(int(time.Since(t0).Seconds()*100)) / 100.0
		if ctx.Err() == context.Canceled {
			task.item.Status = "canceled"
			task.item.Stage = "已手动中断"
		} else {
			task.item.Status = "error"
			task.item.Stage = "GPU 锁获取失败"
			task.item.Error = lockErr.Error()
		}
		if task.req.InboxItemID != "" && q.inboxStore != nil {
			_, _ = q.inboxStore.SetStatus(task.req.InboxItemID, "pending", task.item.ID, nil, task.item.Error)
		}
		return
	}
	defer unlockGPU()

	var outputs []string
	var resolved map[string]any
	var seed int64
	var runErr error

	if task.req.Kind == "runner" {
		outputs, runErr = q.runExternalRunner(ctx, cfg, task)
		resolved = task.req.Params
	} else {
		outputs, resolved, seed, runErr = q.runComfyRecipe(ctx, cfg, task)
	}

	if task.req.ReleaseVRAMAfter {
		q.updateRunning(task, "释放显存中...", 98, 0, 0, "")
		_, _ = ReleaseVRAM(cfg, "")
	}

	task.item.ElapsedSec = float64(int(time.Since(t0).Seconds()*100)) / 100.0
	task.item.ResolvedParam = resolved
	task.item.Seed = seed

	if runErr != nil {
		if ctx.Err() == context.Canceled {
			task.item.Status = "canceled"
			task.item.Stage = "已手动中断"
		} else {
			task.item.Status = "error"
			task.item.Stage = "执行失败"
			task.item.Error = runErr.Error()
		}
		if task.req.InboxItemID != "" && q.inboxStore != nil {
			_, _ = q.inboxStore.SetStatus(task.req.InboxItemID, "pending", task.item.ID, nil, task.item.Error)
		}
		return
	}

	task.item.Status = "done"
	task.item.Stage = "已完成"
	task.item.Percent = 100
	task.item.Outputs = outputs

	// Record lineage into Project store automatically
	if task.req.ProjectSlug != "" && q.projectStore != nil {
		sourceID := task.req.RecipeID
		if sourceID == "" {
			sourceID = task.req.RunnerID
		}
		for _, outPath := range outputs {
			_, _ = q.projectStore.AddAsset(task.req.ProjectSlug, project.Asset{
				Path:          outPath,
				Title:         task.item.Title,
				Stage:         "draft",
				RecipeID:      sourceID,
				Params:        resolved,
				Seed:          seed,
				SourceAssetID: task.req.SourceAssetID,
				CreatedBy:     task.req.CreatedBy,
			})
		}
	}

	// Mark Inbox item done with produced paths
	if task.req.InboxItemID != "" && q.inboxStore != nil {
		_, _ = q.inboxStore.SetStatus(task.req.InboxItemID, "done", task.item.ID, outputs, "")
	}
}

func (q *Queue) runExternalRunner(ctx context.Context, cfg config.Config, task *queuedTask) ([]string, error) {
	var spec *config.RunnerSpec
	for i := range cfg.Runners {
		if cfg.Runners[i].ID == task.req.RunnerID {
			spec = &cfg.Runners[i]
			break
		}
	}
	if spec == nil {
		return nil, fmt.Errorf("runner %q not configured in ~/.hopper/config.json", task.req.RunnerID)
	}
	if spec.VRAMHeavy {
		q.updateRunning(task, "释放冲突显存中...", 10, 0, 0, "")
		_, _ = ReleaseVRAM(cfg, "")
	}
	q.updateRunning(task, "正在运行外部引擎："+spec.Name, 30, 0, 0, "")
	res, err := runner.Execute(ctx, *spec, task.req.Params, cfg.OutputDir)
	if err != nil {
		return nil, err
	}
	return res.Outputs, nil
}

func (q *Queue) runComfyRecipe(ctx context.Context, cfg config.Config, task *queuedTask) ([]string, map[string]any, int64, error) {
	recipes := q.getRecipes()
	var rec *workflow.Recipe
	for i := range recipes {
		if recipes[i].Schema.ID == task.req.RecipeID {
			rec = &recipes[i]
			break
		}
	}
	if rec == nil {
		return nil, nil, 0, fmt.Errorf("recipe %q not found", task.req.RecipeID)
	}

	cli := comfy.NewClient(cfg.ComfyURL)
	if !cli.Ping() {
		if !cfg.ComfyAutoStart {
			return nil, nil, 0, fmt.Errorf("ComfyUI (%s) 未运行，请先启动或在设置中开启自动启动", cfg.ComfyURL)
		}
		q.updateRunning(task, "正在释放显存并自动拉起 ComfyUI...", 5, 0, 0, "")
		if err := StartService(cfg, cfg.ComfyServiceKey, true); err != nil {
			return nil, nil, 0, fmt.Errorf("无法自动启动 ComfyUI：%w", err)
		}
		deadline := time.Now().Add(90 * time.Second)
		ready := false
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return nil, nil, 0, ctx.Err()
			default:
			}
			if cli.Ping() {
				ready = true
				break
			}
			time.Sleep(1500 * time.Millisecond)
		}
		if !ready {
			return nil, nil, 0, fmt.Errorf("ComfyUI 在 90 秒内未就绪")
		}
	}

	// Upload any local image/video/audio fields to ComfyUI /upload/image
	uploaded := make(map[string]string)
	for _, f := range rec.Schema.Fields {
		if f.Type != "image" && f.Type != "video" && f.Type != "audio" {
			continue
		}
		rawVal, ok := task.req.Params[f.Key]
		if !ok || rawVal == nil {
			continue
		}
		localPath := strings.TrimSpace(fmt.Sprint(rawVal))
		if localPath == "" {
			continue
		}
		if _, err := os.Stat(localPath); err == nil {
			q.updateRunning(task, "上传输入图片到 ComfyUI...", 8, 0, 0, "")
			name, err := cli.UploadImage(localPath)
			if err != nil {
				return nil, nil, 0, err
			}
			uploaded[f.Key] = name
		}
	}

	injected, err := workflow.Inject(*rec, task.req.Params, uploaded)
	if err != nil {
		return nil, nil, 0, err
	}

	destDir := cfg.OutputDir
	if task.req.ProjectSlug != "" {
		destDir = filepath.Join(cfg.OutputDir, task.req.ProjectSlug)
	}

	res, err := cli.Execute(ctx, injected.Graph, destDir, rec.Schema.MediaKind, func(ev comfy.ProgressEvent) {
		q.updateRunning(task, ev.Stage, ev.Percent, ev.Step, ev.MaxSteps, ev.PreviewURI)
	})
	if err != nil {
		return nil, injected.ResolvedParams, injected.Seed, err
	}
	return res.Outputs, injected.ResolvedParams, injected.Seed, nil
}

func (q *Queue) updateRunning(task *queuedTask, stage string, pct, step, maxSteps int, previewURI string) {
	q.mu.Lock()
	if stage != "" {
		task.item.Stage = stage
	}
	if pct > 0 {
		task.item.Percent = pct
	}
	if maxSteps > 0 {
		task.item.Step = step
		task.item.MaxSteps = maxSteps
	}
	if previewURI != "" {
		task.item.PreviewURI = previewURI
	}
	snap := q.snapshotLocked()
	q.mu.Unlock()
	if q.onUpdate != nil {
		q.onUpdate(snap)
	}
}
