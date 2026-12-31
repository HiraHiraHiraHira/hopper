package config

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DiscoveryResult summarizes local ComfyUI, model roots, gallery folders, and local LLM endpoints
// detected automatically without any hardcoded machine-specific paths.
type DiscoveryResult struct {
	ComfyURL        string        `json:"comfy_url"`
	ComfyOnline     bool          `json:"comfy_online"`
	ComfyDirs       []string      `json:"comfy_dirs"`
	ModelRoots      []ModelRoot   `json:"model_roots"`
	GalleryRoots    []GalleryRoot `json:"gallery_roots"`
	PolishEndpoints []string      `json:"polish_endpoints"`
	Notes           []string      `json:"notes"`
}

// DiscoverEnvironment probes standard local ComfyUI ports, common install paths,
// ComfyUI extra_model_paths.yaml files, and local OpenAI-compatible LLM endpoints.
func DiscoverEnvironment() DiscoveryResult {
	res := DiscoveryResult{
		ComfyURL:        "http://127.0.0.1:8188",
		ComfyDirs:       []string{},
		ModelRoots:      []ModelRoot{},
		GalleryRoots:    []GalleryRoot{},
		PolishEndpoints: []string{},
		Notes:           []string{},
	}

	cli := &http.Client{Timeout: 650 * time.Millisecond}

	// 1. Probe standard local ComfyUI API endpoints
	for _, u := range []string{"http://127.0.0.1:8188", "http://127.0.0.1:8000"} {
		resp, err := cli.Get(u + "/system_stats")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				res.ComfyURL = u
				res.ComfyOnline = true
				res.Notes = append(res.Notes, fmt.Sprintf("检测到在线 ComfyUI (%s)", u))
				break
			}
		}
	}

	// 2. Scan portable / standard ComfyUI installation patterns
	candidates := candidateComfyDirs()
	seenDir := map[string]bool{}
	seenModel := map[string]bool{}
	seenGallery := map[string]bool{}

	addModel := func(label, p string) {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" {
			return
		}
		if fi, err := os.Stat(clean); err != nil || !fi.IsDir() {
			return
		}
		key := strings.ToLower(clean)
		if seenModel[key] {
			return
		}
		seenModel[key] = true
		if strings.TrimSpace(label) == "" {
			label = filepath.Base(clean)
		}
		res.ModelRoots = append(res.ModelRoots, ModelRoot{Label: label, Path: clean})
	}

	addGallery := func(label, p string) {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" {
			return
		}
		if fi, err := os.Stat(clean); err != nil || !fi.IsDir() {
			return
		}
		key := strings.ToLower(clean)
		if seenGallery[key] {
			return
		}
		seenGallery[key] = true
		res.GalleryRoots = append(res.GalleryRoots, GalleryRoot{Label: label, Path: clean})
	}

	for _, dir := range candidates {
		clean := filepath.Clean(dir)
		key := strings.ToLower(clean)
		if seenDir[key] {
			continue
		}
		if !looksLikeComfyDir(clean) {
			continue
		}
		seenDir[key] = true
		res.ComfyDirs = append(res.ComfyDirs, clean)
		res.Notes = append(res.Notes, fmt.Sprintf("发现 ComfyUI 目录：%s", clean))

		addModel("ComfyUI Models", filepath.Join(clean, "models"))
		addGallery("ComfyUI Output", filepath.Join(clean, "output"))

		// Parse extra_model_paths.yaml if present
		extraYAML := filepath.Join(clean, "extra_model_paths.yaml")
		if raw, err := os.ReadFile(extraYAML); err == nil {
			parsed := ParseExtraModelPathsYAML(string(raw))
			for _, mr := range parsed {
				addModel(mr.Label, mr.Path)
			}
			if len(parsed) > 0 {
				res.Notes = append(res.Notes, fmt.Sprintf("从 extra_model_paths.yaml 解析出 %d 个共享模型根目录", len(parsed)))
			}
		}
	}

	// 3. Probe common local OpenAI-compatible prompt-polishing endpoints
	for _, ep := range []string{
		"http://127.0.0.1:1234/v1",
		"http://127.0.0.1:8080/v1",
		"http://127.0.0.1:11434/v1",
	} {
		resp, err := cli.Get(ep + "/models")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				res.PolishEndpoints = append(res.PolishEndpoints, ep)
				res.Notes = append(res.Notes, fmt.Sprintf("检测到本地润色 LLM 端点：%s", ep))
			}
		}
	}

	if len(res.Notes) == 0 {
		res.Notes = append(res.Notes, "未在常见默认路径发现 ComfyUI，可在下方手动添加目录或设置 COMFYUI_DIR 环境变量后重试。")
	}
	return res
}

// ParseExtraModelPathsYAML extracts labeled base_path entries from a ComfyUI extra_model_paths.yaml file
// using zero external dependencies.
func ParseExtraModelPathsYAML(content string) []ModelRoot {
	var out []ModelRoot
	var curSection string
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		rawLine := scanner.Text()
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Top-level YAML section header (no leading indentation, ends with ':')
		if rawLine[0] != ' ' && rawLine[0] != '\t' && strings.HasSuffix(trimmed, ":") {
			curSection = strings.TrimSuffix(trimmed, ":")
			continue
		}
		if strings.HasPrefix(trimmed, "base_path:") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "base_path:"))
			val = strings.Trim(val, `"'`)
			if val == "" {
				continue
			}
			label := curSection
			if label == "" {
				label = filepath.Base(filepath.Clean(val))
			}
			out = append(out, ModelRoot{
				Label: label,
				Path:  filepath.Clean(val),
			})
		}
	}
	return out
}

// ApplyDiscovery merges newly discovered ComfyUI URL, model roots, gallery roots, and polish endpoints
// into cfg without overwriting or duplicating existing entries.
func ApplyDiscovery(cfg Config, d DiscoveryResult) (Config, int) {
	added := 0
	if d.ComfyOnline && d.ComfyURL != "" {
		cfg.ComfyURL = d.ComfyURL
	}

	seenModels := map[string]bool{}
	for _, mr := range cfg.ModelRoots {
		seenModels[strings.ToLower(filepath.Clean(mr.Path))] = true
	}
	for _, mr := range d.ModelRoots {
		key := strings.ToLower(filepath.Clean(mr.Path))
		if !seenModels[key] {
			seenModels[key] = true
			cfg.ModelRoots = append(cfg.ModelRoots, mr)
			added++
		}
	}

	seenGalleries := map[string]bool{}
	for _, gr := range cfg.GalleryRoots {
		seenGalleries[strings.ToLower(filepath.Clean(gr.Path))] = true
	}
	for _, gr := range d.GalleryRoots {
		key := strings.ToLower(filepath.Clean(gr.Path))
		if !seenGalleries[key] {
			seenGalleries[key] = true
			cfg.GalleryRoots = append(cfg.GalleryRoots, gr)
			added++
		}
	}

	seenEp := map[string]bool{}
	for _, ep := range cfg.PolishEndpoints {
		seenEp[strings.TrimRight(strings.ToLower(ep), "/")] = true
	}
	for _, ep := range d.PolishEndpoints {
		key := strings.TrimRight(strings.ToLower(ep), "/")
		if !seenEp[key] {
			seenEp[key] = true
			cfg.PolishEndpoints = append(cfg.PolishEndpoints, ep)
			added++
		}
	}

	return cfg, added
}

func looksLikeComfyDir(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, "main.py")); err != nil || fi.IsDir() {
		return false
	}
	if fi, err := os.Stat(filepath.Join(dir, "models")); err != nil || !fi.IsDir() {
		return false
	}
	return true
}

func candidateComfyDirs() []string {
	var cands []string
	if env := strings.TrimSpace(os.Getenv("COMFYUI_DIR")); env != "" {
		cands = append(cands, env)
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		cands = append(cands,
			filepath.Join(home, "ComfyUI"),
			filepath.Join(home, "Documents", "ComfyUI"),
			filepath.Join(home, "Desktop", "ComfyUI"),
		)
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
			cands = append(cands,
				filepath.Join(appData, "Programs", "@comfyorgcomfyui-electron", "resources", "ComfyUI"),
			)
		}
		for _, drv := range []string{"C:", "D:", "E:", "F:"} {
			if _, err := os.Stat(drv + `\`); err != nil {
				continue
			}
			cands = append(cands,
				filepath.Join(drv+`\`, "ComfyUI"),
				filepath.Join(drv+`\`, "ComfyUI_windows_portable", "ComfyUI"),
				filepath.Join(drv+`\`, "Comfy-Desktop", "ComfyUI-Installs", "ComfyUI", "ComfyUI"),
			)
		}
	}
	return cands
}
