package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ModelRoot maps a labeled directory containing checkpoints/diffusion_models/loras.
type ModelRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// GalleryRoot maps a labeled media output directory scanned by Hopper's asset browser.
type GalleryRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// ServiceSpec describes a local AI engine that Hopper can start/stop under VRAM mutual exclusion.
type ServiceSpec struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Group        string   `json:"group"` // "visual" | "llm" | "audio3d"
	Category     string   `json:"category"`
	VRAMHeavy    bool     `json:"vram_heavy"`
	Port         int      `json:"port,omitempty"`
	URL          string   `json:"url,omitempty"`
	LaunchCmd    []string `json:"launch_cmd,omitempty"`
	WorkDir      string   `json:"work_dir,omitempty"`
	MatchNames   []string `json:"match_names,omitempty"`
	MatchCmdline []string `json:"match_cmdline,omitempty"`
}

// RunnerSpec describes an optional external CLI runner (e.g., SeedVR2, TTS, 3D, LoRA trainer).
type RunnerSpec struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Category    string            `json:"category"` // "upscale" | "audio" | "3d" | "train" | "edit" | "custom"
	Description string            `json:"description,omitempty"`
	Command     []string          `json:"command"`            // e.g. ["python", "run_seedvr2.py", "--input", "{{input}}", "--output", "{{output}}"]
	WorkDir     string            `json:"work_dir,omitempty"` // optional cwd
	Env         map[string]string `json:"env,omitempty"`
	VRAMHeavy   bool              `json:"vram_heavy"`
	Fields      []RunnerField     `json:"fields,omitempty"`
}

// RunnerField defines a typed parameter for an external runner.
type RunnerField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // "string" | "text" | "textarea" | "number" | "integer" | "slider" | "select" | "image" | "video" | "audio" | "file" | "boolean"
	Default     any      `json:"default,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	Options     []string `json:"options,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Advanced    bool     `json:"advanced,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Description string   `json:"description,omitempty"`
}

// ShortcutSpec defines a quick external app or folder launcher in the sidebar footer.
type ShortcutSpec struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind,omitempty"` // "app" | "folder"
}

// Config is the single portable user configuration persisted at ~/.hopper/config.json.
type Config struct {
	Version          string         `json:"version"`
	ComfyURL         string         `json:"comfy_url"`
	ComfyAutoStart   bool           `json:"comfy_auto_start"`
	ComfyServiceKey  string         `json:"comfy_service_key"`
	MinFreeVRAMMiB   int            `json:"min_free_vram_mib"`
	OutputDir        string         `json:"output_dir"`
	PreviewDir       string         `json:"preview_dir"`
	RecipesDir       string         `json:"recipes_dir"`
	InboxDir         string         `json:"inbox_dir"`
	ProjectsDir      string         `json:"projects_dir"`
	ExtraRecipesDirs []string       `json:"extra_recipes_dirs,omitempty"`
	ImportRoot       string         `json:"import_root,omitempty"`
	ModelRoots       []ModelRoot    `json:"model_roots"`
	LoraMetaFiles    []string       `json:"lora_meta_files,omitempty"`
	GalleryRoots     []GalleryRoot  `json:"gallery_roots"`
	Services         []ServiceSpec  `json:"services"`
	Runners          []RunnerSpec   `json:"runners"`
	Shortcuts        []ShortcutSpec `json:"shortcuts"`
	PolishEndpoints  []string       `json:"polish_endpoints"`
	HTTPPort         int            `json:"http_port"`
	Theme            string         `json:"theme"`
}

// HomeDir returns the active Hopper data directory (HOPPER_HOME or ~/.hopper).
func HomeDir() string {
	if env := strings.TrimSpace(os.Getenv("HOPPER_HOME")); env != "" {
		return filepath.Clean(env)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".hopper"
	}
	return filepath.Join(home, ".hopper")
}

// ConfigPath returns the path to config.json.
func ConfigPath() string {
	return filepath.Join(HomeDir(), "config.json")
}

// UserLoraMetaPath returns the Hopper-owned sidecar metadata file for user-imported LoRAs.
func UserLoraMetaPath() string {
	return filepath.Join(HomeDir(), "user_lora_meta.json")
}

// ResolveImportRoot returns the preferred writable root directory for importing new models/LoRAs.
func (c Config) ResolveImportRoot() string {
	if r := strings.TrimSpace(c.ImportRoot); r != "" {
		return filepath.Clean(r)
	}
	for _, mr := range c.ModelRoots {
		p := strings.TrimSpace(mr.Path)
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return filepath.Clean(p)
		}
	}
	for _, mr := range c.ModelRoots {
		if p := strings.TrimSpace(mr.Path); p != "" {
			return filepath.Clean(p)
		}
	}
	return ""
}

// Default returns a clean, portable zero-hardcode configuration.
func Default() Config {
	root := HomeDir()
	return Config{
		Version:         "0.1.4",
		ComfyURL:        "http://127.0.0.1:8188",
		ComfyAutoStart:  true,
		ComfyServiceKey: "comfyui",
		MinFreeVRAMMiB:  4000,
		OutputDir:       filepath.Join(root, "outputs"),
		PreviewDir:      filepath.Join(root, "previews"),
		RecipesDir:      filepath.Join(root, "recipes"),
		InboxDir:        filepath.Join(root, "inbox"),
		ProjectsDir:     filepath.Join(root, "projects"),
		ModelRoots:      []ModelRoot{},
		LoraMetaFiles:   []string{},
		GalleryRoots: []GalleryRoot{
			{Label: "Hopper Outputs", Path: filepath.Join(root, "outputs")},
		},
		Services:        []ServiceSpec{},
		Runners:         []RunnerSpec{},
		Shortcuts:       []ShortcutSpec{},
		PolishEndpoints: []string{"http://127.0.0.1:1234/v1", "http://127.0.0.1:8080/v1"},
		HTTPPort:        7865,
		Theme:           "light",
	}
}

// EnsureLayout creates all standard Hopper workspace directories.
func (c *Config) EnsureLayout() error {
	dirs := []string{
		HomeDir(),
		c.OutputDir,
		c.PreviewDir,
		c.RecipesDir,
		c.InboxDir,
		c.ProjectsDir,
	}
	for _, d := range dirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// Load reads ~/.hopper/config.json, filling defaults for missing fields.
func Load() (Config, error) {
	cfg := Default()
	path := ConfigPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			_ = cfg.EnsureLayout()
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Default(), err
	}
	def := Default()
	if cfg.ComfyURL == "" {
		cfg.ComfyURL = def.ComfyURL
	}
	if cfg.OutputDir == "" {
		cfg.OutputDir = def.OutputDir
	}
	if cfg.PreviewDir == "" {
		cfg.PreviewDir = def.PreviewDir
	}
	if cfg.RecipesDir == "" {
		cfg.RecipesDir = def.RecipesDir
	}
	if cfg.InboxDir == "" {
		cfg.InboxDir = def.InboxDir
	}
	if cfg.ProjectsDir == "" {
		cfg.ProjectsDir = def.ProjectsDir
	}
	if cfg.HTTPPort <= 0 {
		cfg.HTTPPort = def.HTTPPort
	}
	if cfg.MinFreeVRAMMiB <= 0 {
		cfg.MinFreeVRAMMiB = def.MinFreeVRAMMiB
	}
	if len(cfg.PolishEndpoints) == 0 {
		cfg.PolishEndpoints = def.PolishEndpoints
	}
	_ = cfg.EnsureLayout()
	return cfg, nil
}

// Save atomically persists config.json.
func Save(cfg Config) error {
	if err := cfg.EnsureLayout(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, ConfigPath())
}
