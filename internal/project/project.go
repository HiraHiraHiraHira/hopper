package project

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Asset records a creative file (reference, image, video, audio) and its generation lineage inside a Project.
type Asset struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"` // "image" | "video" | "audio" | "reference"
	Path          string         `json:"path"`
	Title         string         `json:"title"`
	Stage         string         `json:"stage"` // "reference" | "draft" | "selected" | "final"
	RecipeID      string         `json:"recipe_id,omitempty"`
	Params        map[string]any `json:"params,omitempty"`
	Seed          int64          `json:"seed,omitempty"`
	SourceAssetID string         `json:"source_asset_id,omitempty"`
	CreatedBy     string         `json:"created_by,omitempty"` // "human" | "agent:harness" | "import"
	Note          string         `json:"note,omitempty"`
	Starred       bool           `json:"starred"`
	Width         int            `json:"width,omitempty"`
	Height        int            `json:"height,omitempty"`
	CreatedAt     string         `json:"created_at"`
}

// Project is a file-first creative storyboard persisted at ~/.hopper/projects/<slug>/project.json.
type Project struct {
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	Assets      []Asset `json:"assets"`
}

// LineageInfo captures an asset's full ancestor chain and direct derivative children.
type LineageInfo struct {
	Asset     Asset   `json:"asset"`
	Ancestors []Asset `json:"ancestors"` // oldest -> immediate parent
	Children  []Asset `json:"children"`  // direct derivatives using this asset as source
}

// Store manages projects under ~/.hopper/projects/<slug>/project.json.
type Store struct {
	mu  sync.RWMutex
	dir string
}

func NewStore(dir string) *Store {
	_ = os.MkdirAll(dir, 0o755)
	return &Store{dir: dir}
}

func (s *Store) SetDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	_ = os.MkdirAll(dir, 0o755)
}

func (s *Store) projectFile(slug string) string {
	return filepath.Join(s.dir, sanitizeSlug(slug), "project.json")
}

func (s *Store) Create(slug, name, description string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cleanSlug := sanitizeSlug(slug)
	if cleanSlug == "" {
		cleanSlug = sanitizeSlug(name)
	}
	if cleanSlug == "" {
		cleanSlug = "proj-" + shortRand(3)
	}
	if strings.TrimSpace(name) == "" {
		name = cleanSlug
	}
	if existing, err := s.readLocked(cleanSlug); err == nil {
		return existing, nil
	}
	now := time.Now().Format(time.RFC3339)
	p := Project{
		Slug:        cleanSlug,
		Name:        strings.TrimSpace(name),
		Description: strings.TrimSpace(description),
		CreatedAt:   now,
		UpdatedAt:   now,
		Assets:      []Asset{},
	}
	if err := s.writeLocked(p); err != nil {
		return Project{}, err
	}
	return p, nil
}

func (s *Store) List() ([]Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Project{}, nil
		}
		return nil, err
	}
	out := make([]Project, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p, err := s.readLocked(e.Name())
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, nil
}

func (s *Store) Get(slug string) (Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readLocked(slug)
}

func (s *Store) FilePath(slug string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.projectFile(slug)
}

func (s *Store) Rename(slug, name, description string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.readLocked(slug)
	if err != nil {
		return Project{}, err
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Project{}, fmt.Errorf("项目名称不能为空")
	}
	p.Name = trimmed
	p.Description = strings.TrimSpace(description)
	p.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.writeLocked(p); err != nil {
		return Project{}, err
	}
	return p, nil
}

// Delete removes the project storyboard manifest directory without touching original media files on disk.
func (s *Store) Delete(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := sanitizeSlug(slug)
	if clean == "" {
		return fmt.Errorf("invalid project slug")
	}
	dir := filepath.Join(s.dir, clean)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("项目不存在")
	}
	return os.RemoveAll(dir)
}

func (s *Store) AddAsset(slug string, a Asset) (Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := s.readLocked(slug)
	if err != nil {
		// Auto-create project if referenced cleanly by CLI/MCP
		cleanSlug := sanitizeSlug(slug)
		if cleanSlug == "" {
			return Asset{}, fmt.Errorf("invalid project slug")
		}
		now := time.Now().Format(time.RFC3339)
		p = Project{
			Slug:      cleanSlug,
			Name:      cleanSlug,
			CreatedAt: now,
			UpdatedAt: now,
			Assets:    []Asset{},
		}
	}
	if a.ID == "" {
		a.ID = "ast_" + time.Now().Format("20060102_150405") + "_" + shortRand(3)
	}
	if a.Kind == "" {
		a.Kind = inferKind(a.Path)
	}
	if a.Stage == "" {
		if a.Kind == "reference" {
			a.Stage = "reference"
		} else {
			a.Stage = "draft"
		}
	}
	if a.Title == "" {
		a.Title = filepath.Base(a.Path)
	}
	if a.CreatedBy == "" {
		a.CreatedBy = "human"
	}
	if a.CreatedAt == "" {
		a.CreatedAt = time.Now().Format(time.RFC3339)
	}

	// Prepend so newest assets appear first
	p.Assets = append([]Asset{a}, p.Assets...)
	p.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.writeLocked(p); err != nil {
		return Asset{}, err
	}
	return a, nil
}

func (s *Store) UpdateAsset(slug, assetID string, stage *string, starred *bool, note *string) (Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := s.readLocked(slug)
	if err != nil {
		return Asset{}, err
	}
	for i := range p.Assets {
		if p.Assets[i].ID == assetID {
			if stage != nil && *stage != "" {
				p.Assets[i].Stage = *stage
			}
			if starred != nil {
				p.Assets[i].Starred = *starred
			}
			if note != nil {
				p.Assets[i].Note = *note
			}
			p.UpdatedAt = time.Now().Format(time.RFC3339)
			if err := s.writeLocked(p); err != nil {
				return Asset{}, err
			}
			return p.Assets[i], nil
		}
	}
	return Asset{}, fmt.Errorf("asset %q not found in project %q", assetID, slug)
}

func (s *Store) RemoveAsset(slug, assetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.readLocked(slug)
	if err != nil {
		return err
	}
	next := make([]Asset, 0, len(p.Assets))
	for _, a := range p.Assets {
		if a.ID != assetID {
			next = append(next, a)
		}
	}
	p.Assets = next
	p.UpdatedAt = time.Now().Format(time.RFC3339)
	return s.writeLocked(p)
}

// TraceLineage walks the source_asset_id ancestor chain and finds direct derivative children.
func (s *Store) TraceLineage(slug, assetID string) (LineageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, err := s.readLocked(slug)
	if err != nil {
		return LineageInfo{}, err
	}
	byID := make(map[string]Asset, len(p.Assets))
	for _, a := range p.Assets {
		byID[a.ID] = a
	}
	target, ok := byID[assetID]
	if !ok {
		return LineageInfo{}, fmt.Errorf("asset %q not found", assetID)
	}
	// Walk ancestors with cycle guard
	ancestors := make([]Asset, 0)
	visited := map[string]bool{target.ID: true}
	cur := target.SourceAssetID
	for cur != "" && !visited[cur] {
		parent, found := byID[cur]
		if !found {
			break
		}
		ancestors = append([]Asset{parent}, ancestors...)
		visited[cur] = true
		cur = parent.SourceAssetID
	}
	children := make([]Asset, 0)
	for _, a := range p.Assets {
		if a.SourceAssetID == target.ID {
			children = append(children, a)
		}
	}
	return LineageInfo{
		Asset:     target,
		Ancestors: ancestors,
		Children:  children,
	}, nil
}

func (s *Store) readLocked(slug string) (Project, error) {
	raw, err := os.ReadFile(s.projectFile(slug))
	if err != nil {
		return Project{}, err
	}
	var p Project
	if err := json.Unmarshal(raw, &p); err != nil {
		return Project{}, err
	}
	if p.Assets == nil {
		p.Assets = []Asset{}
	}
	return p, nil
}

func (s *Store) writeLocked(p Project) error {
	file := s.projectFile(p.Slug)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

func inferKind(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".mp4", ".webm", ".mov", ".mkv", ".gif":
		return "video"
	case ".wav", ".mp3", ".flac", ".ogg", ".m4a":
		return "audio"
	default:
		return "image"
	}
}

func sanitizeSlug(raw string) string {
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

func shortRand(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
