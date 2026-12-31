package config

import (
	"path/filepath"
	"testing"
)

func TestParseExtraModelPathsYAML(t *testing.T) {
	sample := `
# Example ComfyUI extra_model_paths.yaml
shared_models:
    base_path: /data/models/shared/
    checkpoints: checkpoints/
    loras: loras/

frontier_pack:
    base_path: "/data/models/frontier"
    diffusion_models: diffusion_models/
`
	roots := ParseExtraModelPathsYAML(sample)
	if len(roots) != 2 {
		t.Fatalf("expected 2 model roots, got %d: %+v", len(roots), roots)
	}
	if roots[0].Label != "shared_models" || roots[0].Path != filepath.Clean("/data/models/shared") {
		t.Fatalf("unexpected first root: %+v", roots[0])
	}
	if roots[1].Label != "frontier_pack" || roots[1].Path != filepath.Clean("/data/models/frontier") {
		t.Fatalf("unexpected second root: %+v", roots[1])
	}
}

func TestApplyDiscoveryDeduplicates(t *testing.T) {
	cfg := Default()
	cfg.ModelRoots = []ModelRoot{
		{Label: "Existing", Path: filepath.Clean("/models/a")},
	}
	disc := DiscoveryResult{
		ComfyURL:    "http://127.0.0.1:8188",
		ComfyOnline: true,
		ModelRoots: []ModelRoot{
			{Label: "Dup", Path: filepath.Clean("/models/a")},
			{Label: "NewB", Path: filepath.Clean("/models/b")},
		},
		GalleryRoots: []GalleryRoot{
			{Label: "ComfyUI Output", Path: filepath.Clean("/comfy/output")},
		},
		PolishEndpoints: []string{"http://127.0.0.1:1234/v1", "http://127.0.0.1:11434/v1"},
	}

	merged, added := ApplyDiscovery(cfg, disc)
	if added != 3 {
		t.Fatalf("expected 3 newly added entries (1 model, 1 gallery, 1 polish), got %d", added)
	}
	if len(merged.ModelRoots) != 2 {
		t.Fatalf("expected 2 model roots after dedup, got %d", len(merged.ModelRoots))
	}
	// Applying a second time must add 0 duplicates
	_, added2 := ApplyDiscovery(merged, disc)
	if added2 != 0 {
		t.Fatalf("expected 0 additions on idempotent second merge, got %d", added2)
	}
}
