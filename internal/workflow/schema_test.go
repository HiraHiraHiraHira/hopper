package workflow

import (
	"testing"
)

func TestInjectAndLoraSplicing(t *testing.T) {
	minW, maxW := 512.0, 2048.0
	rec := Recipe{
		Schema: Schema{
			ID:        "test-recipe",
			Name:      "Test Recipe",
			Category:  "image",
			MediaKind: "image",
			LoraAnchor: &LoraAnchor{
				SourceNodeID:   "1",
				SourceSlot:     0,
				TargetNodeID:   "7",
				TargetInputKey: "model",
				StartNodeID:    900,
			},
			Fields: []FieldSpec{
				{Key: "prompt", Type: "textarea", NodeID: "4", InputKey: "text", Default: "default prompt"},
				{Key: "width", Type: "integer", NodeID: "6", InputKey: "width", Default: 1024, Min: &minW, Max: &maxW, AlignTo: 16},
				{Key: "seed", Type: "integer", NodeID: "7", InputKey: "seed", Default: -1},
				{Key: "loras", Type: "lora_stack"},
			},
		},
		WorkflowAPI: map[string]any{
			"1": map[string]any{"class_type": "UNETLoader", "inputs": map[string]any{"unet_name": "base.safetensors"}},
			"4": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": ""}},
			"6": map[string]any{"class_type": "EmptyLatentImage", "inputs": map[string]any{"width": 1024, "height": 1024}},
			"7": map[string]any{"class_type": "KSampler", "inputs": map[string]any{"model": []any{"1", 0}, "seed": 1}},
		},
	}

	res, err := Inject(rec, map[string]any{
		"prompt": "editorial portrait",
		"width":  1033, // must align down to 1024
		"seed":   -1,
		"loras":  "styles/film.safetensors:0.85, styles/grain.safetensors:0.5",
	}, nil)
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}
	if res.Seed <= 0 {
		t.Fatalf("expected randomized positive seed, got %d", res.Seed)
	}
	if res.ResolvedParams["width"] != int64(1024) {
		t.Fatalf("expected width aligned to 1024, got %v", res.ResolvedParams["width"])
	}
	if _, ok := res.Graph["900"]; !ok {
		t.Fatalf("expected spliced LoRA node 900")
	}
	if _, ok := res.Graph["901"]; !ok {
		t.Fatalf("expected spliced LoRA node 901")
	}
	ks := res.Graph["7"].(map[string]any)["inputs"].(map[string]any)
	modelRef := ks["model"].([]any)
	if modelRef[0] != "901" {
		t.Fatalf("expected KSampler model rewired to 901, got %v", modelRef)
	}
}

func TestSaveRecipeAndVariant(t *testing.T) {
	dir := t.TempDir()
	wf := map[string]any{
		"1": map[string]any{"class_type": "UNETLoader", "inputs": map[string]any{"unet_name": "m.safetensors"}},
		"4": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": "hello"}},
		"7": map[string]any{"class_type": "KSampler", "inputs": map[string]any{"model": []any{"1", 0}, "positive": []any{"4", 0}, "steps": 8, "cfg": 1.0, "seed": 1}},
	}
	sc := InferSchema("my_base", "My Base", wf)
	rec, err := SaveRecipe(dir, sc, wf)
	if err != nil {
		t.Fatalf("SaveRecipe failed: %v", err)
	}
	variant, err := SaveVariant(dir, rec, "my-variant", "My Variant", map[string]any{"steps": 12})
	if err != nil {
		t.Fatalf("SaveVariant failed: %v", err)
	}
	if variant.Schema.ID != "my-variant" {
		t.Fatalf("unexpected variant id: %s", variant.Schema.ID)
	}
	all, err := LoadAll([]string{dir})
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 loaded recipes, got %d (err=%v)", len(all), err)
	}

	// Verify MergeRecipes marks user override of builtin recipe cleanly
	merged := MergeRecipes(
		[]Recipe{{Schema: Schema{ID: "demo", Name: "Builtin Demo", Category: "image"}, Source: "builtin"}},
		[]Recipe{{Schema: Schema{ID: "demo", Name: "Renamed Demo", Category: "image"}, Source: "user"}},
	)
	if len(merged) != 1 || merged[0].Schema.Name != "Renamed Demo" || !merged[0].OverridesBuiltin {
		t.Fatalf("expected OverridesBuiltin=true on merged override, got %+v", merged)
	}
}
