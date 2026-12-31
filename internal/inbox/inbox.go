package inbox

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

	"hopper/internal/workflow"
)

// Item represents an Agent-to-Human LOA handoff item in ~/.hopper/inbox/<id>.json.
type Item struct {
	ID               string           `json:"id"`
	Kind             string           `json:"kind"`   // "draft" | "recipe_proposal"
	Status           string           `json:"status"` // "pending" | "approved" | "running" | "done" | "dismissed"
	Title            string           `json:"title"`
	From             string           `json:"from"` // e.g. "agent:harness", "agent:hermes", "human"
	Note             string           `json:"note,omitempty"`
	RecipeID         string           `json:"recipe_id,omitempty"`
	ProjectSlug      string           `json:"project_slug,omitempty"`
	SourceAssetID    string           `json:"source_asset_id,omitempty"`
	Params           map[string]any   `json:"params,omitempty"`
	ProposedSchema   *workflow.Schema `json:"proposed_schema,omitempty"`
	ProposedWorkflow map[string]any   `json:"proposed_workflow,omitempty"`
	JobID            string           `json:"job_id,omitempty"`
	OutputPaths      []string         `json:"output_paths,omitempty"`
	Error            string           `json:"error,omitempty"`
	CreatedAt        string           `json:"created_at"`
	UpdatedAt        string           `json:"updated_at"`
}

// Store manages file-first inbox items on disk so CLI, MCP, and GUI share state cleanly.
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

func (s *Store) itemPath(id string) string {
	safe := filepath.Base(strings.TrimSpace(id))
	return filepath.Join(s.dir, safe+".json")
}

// Push writes a new inbox draft or workflow proposal to disk.
func (s *Store) Push(item Item) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Item{}, err
	}
	now := time.Now().Format(time.RFC3339)
	if strings.TrimSpace(item.ID) == "" {
		item.ID = "inb_" + time.Now().Format("20060102_150405") + "_" + shortRand(3)
	}
	if item.Kind == "" {
		if item.ProposedSchema != nil {
			item.Kind = "recipe_proposal"
		} else {
			item.Kind = "draft"
		}
	}
	if item.Status == "" {
		item.Status = "pending"
	}
	if item.From == "" {
		item.From = "agent"
	}
	if item.Title == "" {
		if item.RecipeID != "" {
			item.Title = "草稿 · " + item.RecipeID
		} else if item.ProposedSchema != nil {
			item.Title = "新配方提案 · " + item.ProposedSchema.Name
		} else {
			item.Title = "未命名提案"
		}
	}
	if item.Params == nil {
		item.Params = map[string]any{}
	}
	item.CreatedAt = now
	item.UpdatedAt = now

	if err := s.writeLocked(item); err != nil {
		return Item{}, err
	}
	return item, nil
}

// List returns inbox items sorted newest first, optionally filtered by status ("all" or empty returns all).
func (s *Store) List(statusFilter string) ([]Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Item{}, nil
		}
		return nil, err
	}
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var it Item
		if json.Unmarshal(raw, &it) != nil {
			continue
		}
		if statusFilter != "" && statusFilter != "all" && it.Status != statusFilter {
			continue
		}
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		// Pending items stay prioritized, then newest first
		pi := items[i].Status == "pending" || items[i].Status == "running"
		pj := items[j].Status == "pending" || items[j].Status == "running"
		if pi != pj {
			return pi
		}
		return items[i].CreatedAt > items[j].CreatedAt
	})
	return items, nil
}

func (s *Store) PendingCount() int {
	list, err := s.List("pending")
	if err != nil {
		return 0
	}
	return len(list)
}

func (s *Store) Get(id string) (Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readLocked(id)
}

// UpdateParams updates a draft's parameters and optional target project before approval.
func (s *Store) UpdateParams(id string, params map[string]any, projectSlug string) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, err := s.readLocked(id)
	if err != nil {
		return Item{}, err
	}
	if params != nil {
		it.Params = params
	}
	if projectSlug != "" {
		it.ProjectSlug = projectSlug
	}
	it.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.writeLocked(it); err != nil {
		return Item{}, err
	}
	return it, nil
}

// SetStatus updates execution state, outputs, or error details on an inbox item.
func (s *Store) SetStatus(id, status, jobID string, outputs []string, errMsg string) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, err := s.readLocked(id)
	if err != nil {
		return Item{}, err
	}
	it.Status = status
	if jobID != "" {
		it.JobID = jobID
	}
	if len(outputs) > 0 {
		it.OutputPaths = outputs
	}
	it.Error = errMsg
	it.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.writeLocked(it); err != nil {
		return Item{}, err
	}
	return it, nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.itemPath(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Store) readLocked(id string) (Item, error) {
	raw, err := os.ReadFile(s.itemPath(id))
	if err != nil {
		return Item{}, fmt.Errorf("inbox item %q not found: %w", id, err)
	}
	var it Item
	if err := json.Unmarshal(raw, &it); err != nil {
		return Item{}, err
	}
	return it, nil
}

func (s *Store) writeLocked(it Item) error {
	b, err := json.MarshalIndent(it, "", "  ")
	if err != nil {
		return err
	}
	p := s.itemPath(it.ID)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func shortRand(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
