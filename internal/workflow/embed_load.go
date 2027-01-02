package workflow

import (
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// LoadFromFS loads embedded built-in recipes from an fs.FS containing <id>/schema.json and <id>/workflow_api.json.
func LoadFromFS(fsys fs.FS) ([]Recipe, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	out := make([]Recipe, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sb, err := fs.ReadFile(fsys, path.Join(e.Name(), "schema.json"))
		if err != nil {
			continue
		}
		wb, err := fs.ReadFile(fsys, path.Join(e.Name(), "workflow_api.json"))
		if err != nil {
			continue
		}
		var sc Schema
		if json.Unmarshal(sb, &sc) != nil {
			continue
		}
		if sc.ID == "" {
			sc.ID = e.Name()
		}
		if sc.MediaKind == "" {
			if sc.Category == "video" {
				sc.MediaKind = "video"
			} else if sc.Category == "audio" {
				sc.MediaKind = "audio"
			} else {
				sc.MediaKind = "image"
			}
		}
		var wf map[string]any
		if json.Unmarshal(wb, &wf) != nil {
			continue
		}
		out = append(out, Recipe{
			Schema:      sc,
			Dir:         "builtin:" + e.Name(),
			Source:      "builtin",
			WorkflowAPI: wf,
		})
	}
	return out, nil
}

// MergeRecipes overlays later recipe slices on top of earlier ones by Schema.ID (user overrides builtin).
func MergeRecipes(groups ...[]Recipe) []Recipe {
	byID := make(map[string]Recipe)
	for _, g := range groups {
		for _, r := range g {
			if r.Schema.ID == "" {
				continue
			}
			if prev, exists := byID[r.Schema.ID]; exists && prev.Source == "builtin" && r.Source != "builtin" {
				r.OverridesBuiltin = true
			}
			byID[r.Schema.ID] = r
		}
	}
	out := make([]Recipe, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	catOrder := map[string]int{
		"image":   1,
		"edit":    2,
		"upscale": 3,
		"video":   4,
		"audio":   5,
	}
	sort.Slice(out, func(i, j int) bool {
		ci, cj := catOrder[out[i].Schema.Category], catOrder[out[j].Schema.Category]
		if ci != cj {
			if ci == 0 {
				ci = 99
			}
			if cj == 0 {
				cj = 99
			}
			return ci < cj
		}
		return strings.ToLower(out[i].Schema.Name) < strings.ToLower(out[j].Schema.Name)
	})
	return out
}
