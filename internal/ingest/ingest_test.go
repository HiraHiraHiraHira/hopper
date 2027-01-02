package ingest

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hopper/internal/catalog"
	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/workflow"
)

func writeFakeSafetensors(t *testing.T, path string, meta map[string]string, tensors map[string]struct {
	dtype string
	shape []int64
}) {
	t.Helper()
	hdr := map[string]any{}
	if len(meta) > 0 {
		hdr["__metadata__"] = meta
	}
	for k, td := range tensors {
		dt := td.dtype
		if dt == "" {
			dt = "F16"
		}
		sh := td.shape
		if len(sh) == 0 {
			sh = []int64{4, 4}
		}
		hdr[k] = map[string]any{
			"dtype":        dt,
			"shape":        sh,
			"data_offsets": []int{0, 0},
		}
	}
	hdrBytes, err := json.Marshal(hdr)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint64(len(hdrBytes)))
	buf.Write(hdrBytes)
	buf.Write([]byte("PAYLOAD"))
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeFakeGGUF(t *testing.T, path string, kvs map[string]any, tensorNames []string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("GGUF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(3))
	_ = binary.Write(&buf, binary.LittleEndian, uint64(len(tensorNames)))
	_ = binary.Write(&buf, binary.LittleEndian, uint64(len(kvs)))

	writeStr := func(s string) {
		_ = binary.Write(&buf, binary.LittleEndian, uint64(len(s)))
		buf.WriteString(s)
	}

	for k, v := range kvs {
		writeStr(k)
		switch tv := v.(type) {
		case string:
			_ = binary.Write(&buf, binary.LittleEndian, uint32(8))
			writeStr(tv)
		case uint32:
			_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
			_ = binary.Write(&buf, binary.LittleEndian, tv)
		case []string:
			_ = binary.Write(&buf, binary.LittleEndian, uint32(9))
			_ = binary.Write(&buf, binary.LittleEndian, uint32(8))
			_ = binary.Write(&buf, binary.LittleEndian, uint64(len(tv)))
			for _, s := range tv {
				writeStr(s)
			}
		}
	}
	for _, name := range tensorNames {
		writeStr(name)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(2))
		_ = binary.Write(&buf, binary.LittleEndian, uint64(64))
		_ = binary.Write(&buf, binary.LittleEndian, uint64(64))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
		_ = binary.Write(&buf, binary.LittleEndian, uint64(0))
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFingerprintSafetensorsFamilies(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.ModelRoots = []config.ModelRoot{{Label: "TestRoot", Path: tmp}}
	cfg.ImportRoot = tmp

	recipes := []workflow.Recipe{
		{
			Schema: workflow.Schema{
				ID: "noobai-xl-eps", Name: "NoobAI", Arch: "NoobAI / ILXL",
				LoraAnchor: &workflow.LoraAnchor{SourceNodeID: "1", TargetNodeID: "6", TargetInputKey: "model"},
			},
			WorkflowAPI: map[string]any{"1": map[string]any{"class_type": "CheckpointLoaderSimple"}},
		},
		{
			Schema: workflow.Schema{
				ID: "krea2-turbo-int8", Name: "Krea2", Arch: "Krea2",
				LoraAnchor: &workflow.LoraAnchor{SourceNodeID: "1", TargetNodeID: "6", TargetInputKey: "model"},
			},
			WorkflowAPI: map[string]any{"1": map[string]any{"class_type": "UNETLoader"}},
		},
		{
			Schema: workflow.Schema{
				ID: "zimage-turbo-int8", Name: "Z-Image", Arch: "Z-Image",
				LoraAnchor: &workflow.LoraAnchor{SourceNodeID: "1", TargetNodeID: "6", TargetInputKey: "model"},
			},
			WorkflowAPI: map[string]any{"1": map[string]any{"class_type": "UNETLoader"}},
		},
	}

	// 1. Complete SDXL / NAI4 checkpoint
	ckpt := filepath.Join(tmp, "nai4lite.safetensors")
	writeFakeSafetensors(t, ckpt, map[string]string{"repack": "nai4lite_repacked"}, map[string]struct {
		dtype string
		shape []int64
	}{
		"model.diffusion_model.input_blocks.0.0.weight":  {"F16", []int64{320, 4, 3, 3}},
		"conditioner.embedders.0.transformer.weight":     {"F16", []int64{768, 768}},
		"conditioner.embedders.1.model.transformer.bias": {"F16", []int64{1280}},
		"first_stage_model.decoder.conv_out.weight":      {"F16", []int64{3, 128, 3, 3}},
	})
	rep, err := Inspect(cfg, recipes, ckpt, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != "checkpoint" || rep.Arch != "NoobAI / ILXL" || rep.SuggestedSubdir != "checkpoints" || rep.Status != "ready" {
		t.Fatalf("unexpected SDXL checkpoint report: %+v", rep)
	}
	if len(rep.CompatibleRecipes) != 1 || rep.CompatibleRecipes[0].ID != "noobai-xl-eps" {
		t.Fatalf("expected compatible noobai recipe, got %+v", rep.CompatibleRecipes)
	}

	// 2. LoHa Illustrious LoRA with ss_tag_frequency
	loha := filepath.Join(tmp, "shinkai_style.safetensors")
	lohaTensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 6; i++ {
		prefix := "lora_te2_text_model_layer_" + string(rune('0'+i))
		lohaTensors[prefix+".a1.weight"] = struct {
			dtype string
			shape []int64
		}{"F16", []int64{24, 128}}
		lohaTensors[prefix+".b1.weight"] = struct {
			dtype string
			shape []int64
		}{"F16", []int64{24, 128}}
	}
	writeFakeSafetensors(t, loha, map[string]string{
		"modelspec.architecture": "stable-diffusion-xl-v1-base",
		"ss_network_dim":         "24",
		"ss_tag_frequency":       `{"ds": {"1girl": 100, "nzq4": 88, "twilight sky": 50}}`,
	}, lohaTensors)
	repLoha, err := Inspect(cfg, recipes, loha, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repLoha.Kind != "lora" || repLoha.AdapterFormat != "LoHa" || repLoha.SuggestedDim != "24" {
		t.Fatalf("unexpected LoHa report: %+v", repLoha)
	}
	if len(repLoha.SuggestedTriggers) == 0 || repLoha.SuggestedTriggers[0] != "nzq4" {
		t.Fatalf("expected top non-generic trigger 'nzq4', got %+v", repLoha.SuggestedTriggers)
	}

	// 3. Z-Image LoKr adapter
	lokr := filepath.Join(tmp, "zit_fdpo_v1.safetensors")
	lokrTensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 10; i++ {
		lokrTensors["diffusion_model.layers."+string(rune('0'+i))+".adaLN_modulation.0.lokr_w1"] = struct {
			dtype string
			shape []int64
		}{"BF16", []int64{16, 16}}
	}
	writeFakeSafetensors(t, lokr, nil, lokrTensors)
	repLokr, err := Inspect(cfg, recipes, lokr, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repLokr.Kind != "lora" || repLokr.AdapterFormat != "LoKr" || repLokr.Arch != "Z-Image" || repLokr.SuggestedSubdir != "loras/Z-Image" {
		t.Fatalf("unexpected Z-Image LoKr report: %+v", repLokr)
	}

	// 4. XLabs FLUX LoRA
	xlabs := filepath.Join(tmp, "boreal_flux.safetensors")
	xlabsTensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 10; i++ {
		xlabsTensors["double_blocks."+string(rune('0'+i))+".processor.proj_lora1.down.weight"] = struct {
			dtype string
			shape []int64
		}{"BF16", []int64{16, 3072}}
	}
	writeFakeSafetensors(t, xlabs, nil, xlabsTensors)
	repXLabs, err := Inspect(cfg, recipes, xlabs, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repXLabs.Kind != "lora" || repXLabs.AdapterFormat != "XLabs" || repXLabs.Arch != "FLUX.1" || repXLabs.SuggestedDim != "16" {
		t.Fatalf("unexpected XLabs FLUX LoRA report: %+v", repXLabs)
	}

	// 5. Diffusers LoRA (_lora.down/.up) + tensor priority over misleading filename
	diffLora := filepath.Join(tmp, "06_real_skin_candid_xl_imperfect.safetensors")
	diffTensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 10; i++ {
		diffTensors["unet.down_blocks.1.attentions.0.transformer_blocks."+string(rune('0'+i))+".attn1.processor.to_k_lora.down.weight"] = struct {
			dtype string
			shape []int64
		}{"F16", []int64{16, 640}}
	}
	writeFakeSafetensors(t, diffLora, nil, diffTensors)
	repDiff, err := Inspect(cfg, recipes, diffLora, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repDiff.Kind != "lora" || repDiff.AdapterFormat != "Diffusers" || repDiff.Arch != "SDXL" {
		t.Fatalf("unexpected Diffusers LoRA report: %+v", repDiff)
	}

	// 6. lora_te2 must win over misleading "flux" substring in filename
	ilxlMisleading := filepath.Join(tmp, "10_flux_or_ilxl_Mechanism-Illustious.safetensors")
	misTensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 10; i++ {
		misTensors["lora_te2_text_model_layer_"+string(rune('0'+i))+".lora_down.weight"] = struct {
			dtype string
			shape []int64
		}{"F16", []int64{32, 1280}}
	}
	writeFakeSafetensors(t, ilxlMisleading, nil, misTensors)
	repMis, err := Inspect(cfg, recipes, ilxlMisleading, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repMis.Kind != "lora" || repMis.Arch != "NoobAI / ILXL" {
		t.Fatalf("expected lora_te2 tensor signature to win over 'flux' filename token, got %+v", repMis)
	}

	// 7. Multimodal Qwen-VL text encoder (model.language_model.*)
	qvl := filepath.Join(tmp, "qwen3vl_4b_int8_convrot.safetensors")
	writeFakeSafetensors(t, qvl, nil, map[string]struct {
		dtype string
		shape []int64
	}{
		"model.language_model.embed_tokens.weight":        {"I8", []int64{151936, 2560}},
		"model.language_model.layers.0.mlp.down_proj.weight": {"I8", []int64{2560, 9728}},
		"model.visual.blocks.0.attn.qkv.weight":           {"F16", []int64{1152, 1152}},
	})
	repQVL, err := Inspect(cfg, recipes, qvl, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repQVL.Kind != "text_encoder" || repQVL.Arch != "Qwen" {
		t.Fatalf("expected Qwen-VL text_encoder, got %+v", repQVL)
	}
}

func TestFingerprintGGUFDisambiguation(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.ModelRoots = []config.ModelRoot{{Label: "TestRoot", Path: tmp}}
	cfg.ImportRoot = tmp

	// Krea2 GGUF reports general.architecture=qwen_image but has blocks.0.attn.qknorm
	kreaPath := filepath.Join(tmp, "krea2_turbo-Q4_K_M.gguf")
	writeFakeGGUF(t, kreaPath, map[string]any{
		"general.architecture": "qwen_image",
		"general.file_type":    uint32(14),
	}, []string{"blocks.0.attn.qknorm.knorm.scale", "blocks.0.attn.wk.weight"})

	rep, err := Inspect(cfg, nil, kreaPath, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != "diffusion" || rep.Arch != "Krea2" || rep.DType != "Q4_K_M" {
		t.Fatalf("expected Krea2 diffusion Q4_K_M, got %+v", rep)
	}

	// FLUX.3 Klein GGUF reports general.architecture=flux but has content_mode_blocks
	kleinPath := filepath.Join(tmp, "flux-3-image-klein-UD-Q4_K_XL.gguf")
	writeFakeGGUF(t, kleinPath, map[string]any{
		"general.architecture": "flux",
		"model":                "f3-image-small+",
	}, []string{"content_mode_blocks.image.0.attn_out.weight"})
	repKlein, err := Inspect(cfg, nil, kleinPath, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repKlein.Kind != "diffusion" || repKlein.Arch != "FLUX.3 Klein" {
		t.Fatalf("expected FLUX.3 Klein, got %+v", repKlein)
	}

	// Qwen3 GGUF text encoder with tokenizer string array skipped cleanly
	qwenPath := filepath.Join(tmp, "Qwen3-4B-UD-Q5_K_XL.gguf")
	writeFakeGGUF(t, qwenPath, map[string]any{
		"general.architecture": "qwen3",
		"tokenizer.ggml.tokens": []string{"<bos>", "hello", "world", "<eos>"},
	}, []string{"token_embd.weight", "blk.0.attn_q.weight"})
	repQwen, err := Inspect(cfg, nil, qwenPath, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if repQwen.Kind != "text_encoder" || repQwen.Arch != "Qwen3" || repQwen.SuggestedSubdir != "text_encoders" {
		t.Fatalf("expected Qwen3 text_encoder, got %+v", repQwen)
	}
}

func TestWorkflowInspectionAPIAndUI(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.ModelRoots = []config.ModelRoot{{Label: "Root", Path: tmp}}

	oi := comfy.ObjectInfo{
		Online: true,
		Nodes: map[string]comfy.NodeInfo{
			"CheckpointLoaderSimple": {
				Name: "CheckpointLoaderSimple",
				Inputs: map[string]comfy.NodeInputSpec{
					"ckpt_name": {Type: "COMBO", Options: []string{"NoobAI-XL-v1.1.safetensors"}},
				},
			},
			"CLIPTextEncode": {Name: "CLIPTextEncode"},
			"KSampler":       {Name: "KSampler"},
		},
	}

	// API format with 1 missing custom node and 1 missing checkpoint
	apiPath := filepath.Join(tmp, "custom_api.json")
	apiJSON := `{
		"1": {"class_type": "CheckpointLoaderSimple", "inputs": {"ckpt_name": "missing_ckpt.safetensors"}},
		"2": {"class_type": "FancyCustomNode", "inputs": {}},
		"3": {"class_type": "CLIPTextEncode", "inputs": {"text": "hello"}},
		"4": {"class_type": "KSampler", "inputs": {"steps": 20, "cfg": 5.0, "positive": ["3", 0], "model": ["1", 0]}}
	}`
	_ = os.WriteFile(apiPath, []byte(apiJSON), 0o644)
	repAPI, err := Inspect(cfg, nil, apiPath, Options{ObjectInfo: &oi})
	if err != nil {
		t.Fatal(err)
	}
	if repAPI.Format != "comfy_api_workflow" || repAPI.Workflow == nil || len(repAPI.Workflow.MissingNodes) != 1 || repAPI.Workflow.MissingNodes[0] != "FancyCustomNode" {
		t.Fatalf("unexpected API workflow report: %+v", repAPI)
	}
	if len(repAPI.Workflow.MissingModels) != 1 || repAPI.Status != "needs_ai" {
		t.Fatalf("expected 1 missing model and needs_ai, got %+v", repAPI.Workflow)
	}

	// LiteGraph UI format with bypassed node (mode=4)
	uiPath := filepath.Join(tmp, "ui_graph.json")
	uiJSON := `{
		"nodes": [
			{"id": 1, "type": "CheckpointLoaderSimple", "mode": 0, "widgets_values": ["NoobAI-XL-v1.1.safetensors"]},
			{"id": 2, "type": "CheckpointLoaderSimple", "mode": 4, "widgets_values": ["other.safetensors"]},
			{"id": 3, "type": "Note", "mode": 0, "widgets_values": ["readme"]}
		],
		"links": []
	}`
	_ = os.WriteFile(uiPath, []byte(uiJSON), 0o644)
	repUI, err := Inspect(cfg, nil, uiPath, Options{ObjectInfo: &oi})
	if err != nil {
		t.Fatal(err)
	}
	if repUI.Format != "comfy_ui_workflow" || repUI.Workflow == nil || repUI.Workflow.BypassedNodeCount != 1 || repUI.Workflow.CanDirectImport {
		t.Fatalf("unexpected UI workflow report: %+v", repUI)
	}
	if repUI.Status != "needs_ai" {
		t.Fatalf("expected UI workflow to escalate to needs_ai, got %s", repUI.Status)
	}
}

func TestAtomicImportCopyConflictAndLoraMeta(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOPPER_HOME", home)
	srcDir := t.TempDir()
	rootDir := t.TempDir()

	cfg := config.Default()
	cfg.ModelRoots = []config.ModelRoot{{Label: "Main", Path: rootDir}}
	cfg.ImportRoot = rootDir
	cfg.RecipesDir = filepath.Join(home, "recipes")

	srcLora := filepath.Join(srcDir, "test_krea2_style.safetensors")
	tensors := map[string]struct {
		dtype string
		shape []int64
	}{}
	for i := 0; i < 10; i++ {
		tensors["transformer.text_fusion."+string(rune('0'+i))+".lora_A.weight"] = struct {
			dtype string
			shape []int64
		}{"F16", []int64{16, 512}}
	}
	writeFakeSafetensors(t, srcLora, nil, tensors)

	// 1. Default safe copy (preserves source) + LoRA metadata write
	res, err := Import(cfg, nil, ImportRequest{
		SourcePath: srcLora,
		LoraMeta: &catalog.UserLoraMetaRecord{
			Strength: 0.75,
			Triggers: []string{"teststyle"},
			Summary:  "Imported via unit test",
		},
	})
	if err != nil || !res.OK || res.Action != "copied" || !res.LoraMetaSaved {
		t.Fatalf("expected safe copy + meta save, got res=%+v err=%v", res, err)
	}
	expectedDest := filepath.Join(rootDir, "loras", "Krea-2", "test_krea2_style.safetensors")
	if res.DestPath != expectedDest {
		t.Fatalf("unexpected dest path: %s (want %s)", res.DestPath, expectedDest)
	}
	if _, err := os.Stat(srcLora); err != nil {
		t.Fatalf("expected source file to be preserved on default copy")
	}
	if _, err := os.Stat(expectedDest + ".hopper.part"); !os.IsNotExist(err) {
		t.Fatalf("expected no lingering .hopper.part temp file")
	}

	// Verify ScanCatalog picks up the saved user_lora_meta.json entry
	snap := catalog.ScanCatalog(cfg)
	if len(snap.Loras) != 1 || snap.Loras[0].Strength != 0.75 || len(snap.Loras[0].Triggers) != 1 || snap.Loras[0].Triggers[0] != "teststyle" {
		t.Fatalf("expected ScanCatalog to hydrate user lora meta, got %+v", snap.Loras)
	}

	// 2. Conflict abort by default
	if _, err := Import(cfg, nil, ImportRequest{SourcePath: srcLora}); err == nil {
		t.Fatalf("expected default conflict abort error")
	}
	// 3. Conflict skip
	resSkip, err := Import(cfg, nil, ImportRequest{SourcePath: srcLora, ConflictPolicy: "skip"})
	if err != nil || !resSkip.OK || resSkip.Action != "skipped" {
		t.Fatalf("expected skip result, got res=%+v err=%v", resSkip, err)
	}
	// 4. Conflict overwrite without LoraMeta must preserve previously curated user_lora_meta.json entry
	resOver, err := Import(cfg, nil, ImportRequest{SourcePath: srcLora, ConflictPolicy: "overwrite"})
	if err != nil || !resOver.OK || resOver.Action != "copied" {
		t.Fatalf("expected overwrite copy, got res=%+v err=%v", resOver, err)
	}
	snapAfter := catalog.ScanCatalog(cfg)
	if len(snapAfter.Loras) != 1 || snapAfter.Loras[0].Strength != 0.75 || len(snapAfter.Loras[0].Triggers) != 1 || snapAfter.Loras[0].Triggers[0] != "teststyle" {
		t.Fatalf("expected overwrite without custom LoraMeta to preserve curated metadata, got %+v", snapAfter.Loras)
	}
}

func TestExpandAndUnwrapWrapperFolders(t *testing.T) {
	tmp := t.TempDir()
	// Mimic downloader creating a same-named wrapper folder: foo.safetensors/foo.safetensors
	wrapDir := filepath.Join(tmp, "lumanAnime.safetensors")
	if err := os.MkdirAll(wrapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(wrapDir, "lumanAnime.safetensors")
	writeFakeSafetensors(t, inner, nil, map[string]struct {
		dtype string
		shape []int64
	}{
		"model.diffusion_model.input_blocks.0.0.weight":  {"F16", []int64{320, 4, 3, 3}},
		"conditioner.embedders.0.transformer.weight":     {"F16", []int64{768, 768}},
		"conditioner.embedders.1.model.transformer.bias": {"F16", []int64{1280}},
		"first_stage_model.decoder.conv_out.weight":      {"F16", []int64{3, 128, 3, 3}},
	})

	// Multi-file folder with a nested file and a non-asset readme
	packDir := filepath.Join(tmp, "lora_pack")
	if err := os.MkdirAll(filepath.Join(packDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(packDir, "readme.txt"), []byte("ignore"), 0o644)
	_ = os.WriteFile(filepath.Join(packDir, "flow.json"), []byte(`{"1":{"class_type":"KSampler","inputs":{}}}`), 0o644)
	writeFakeSafetensors(t, filepath.Join(packDir, "sub", "b.safetensors"), nil, map[string]struct {
		dtype string
		shape []int64
	}{
		"decoder.conv_in.weight":  {"F16", []int64{128, 4, 3, 3}},
		"decoder.conv_out.weight": {"F16", []int64{3, 128, 3, 3}},
	})

	expanded, err := ExpandAssetPaths([]string{wrapDir, packDir}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(expanded) != 3 {
		t.Fatalf("expected 3 expanded assets, got %d: %+v", len(expanded), expanded)
	}

	// Single-file wrapper dir passed directly to Inspect must unwrap seamlessly
	cfg := config.Default()
	cfg.ModelRoots = []config.ModelRoot{{Label: "Root", Path: t.TempDir()}}
	rep, err := Inspect(cfg, nil, wrapDir, Options{SkipComfyProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Path != inner || rep.Kind != "checkpoint" || rep.Arch != "SDXL" {
		t.Fatalf("expected wrapper dir to unwrap to inner SDXL checkpoint, got %+v", rep)
	}
}

func TestIngestGuardsEdgeCases(t *testing.T) {
	// 1. isInsideAnyRoot handles trailing separator on root path cleanly
	root := t.TempDir()
	rootWithSep := root + string(filepath.Separator)
	inside := filepath.Join(root, "checkpoints", "a.safetensors")
	if !isInsideAnyRoot(inside, []config.ModelRoot{{Label: "Root", Path: rootWithSep}}) {
		t.Fatalf("expected %s to be inside %s", inside, rootWithSep)
	}

	// 2. readOrSkipGGUFValue rejects absurd scalar array counts instead of overflowing int64
	var bad bytes.Buffer
	_ = binary.Write(&bad, binary.LittleEndian, uint32(4))           // uint32 elem type
	_ = binary.Write(&bad, binary.LittleEndian, uint64(1<<62))       // overflows count*4
	if _, _, _, err := readOrSkipGGUFValue(bufio.NewReader(&bad), 9, false); err == nil {
		t.Fatalf("expected oversized GGUF array count to return error")
	}

	// 3. atomicCopyFile replaces existing destination cleanly with no lingering .hopper.part files
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	_ = os.WriteFile(src, []byte("new-payload"), 0o644)
	_ = os.WriteFile(dst, []byte("old-payload"), 0o644)
	n, err := atomicCopyFile(src, dst, int64(len("new-payload")))
	if err != nil || n != int64(len("new-payload")) {
		t.Fatalf("atomicCopyFile overwrite failed: n=%d err=%v", n, err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "new-payload" {
		t.Fatalf("unexpected dst content: %q", string(got))
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.hopper.part"))
	if len(matches) != 0 {
		t.Fatalf("expected no lingering .hopper.part files, got %v", matches)
	}
}
