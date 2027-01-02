package catalog

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"hopper/internal/config"
)

func TestSaveUserLoraMetaValidationAndTraversal(t *testing.T) {
	t.Setenv("HOPPER_HOME", t.TempDir())

	for _, bad := range []string{"", "   ", ".", ".."} {
		if err := SaveUserLoraMeta(UserLoraMetaRecord{Filename: bad}); err == nil {
			t.Fatalf("expected error for invalid filename %q, got nil", bad)
		}
	}

	// Path traversal segments should be collapsed to basename inside user_lora_meta.json.
	if err := SaveUserLoraMeta(UserLoraMetaRecord{
		Filename: "../../outside/style_safe.safetensors",
		Arch:     "Krea2",
		Strength: 0.75,
		Triggers: []string{"travertine"},
		Summary:  "warm stone look",
	}); err != nil {
		t.Fatalf("SaveUserLoraMeta failed: %v", err)
	}

	raw, err := os.ReadFile(config.UserLoraMetaPath())
	if err != nil {
		t.Fatalf("failed to read user_lora_meta.json: %v", err)
	}
	var got map[string]UserLoraMetaRecord
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	rec, ok := got["style_safe.safetensors"]
	if !ok {
		t.Fatalf("expected sanitized key style_safe.safetensors, got %+v", got)
	}
	if rec.Filename != "style_safe.safetensors" || rec.Arch != "Krea2" || rec.Strength != 0.75 {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if _, err := os.Stat(config.UserLoraMetaPath() + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected temp file to be renamed away")
	}
}

func TestSaveUserLoraMetaIfMissing(t *testing.T) {
	t.Setenv("HOPPER_HOME", t.TempDir())

	orig := UserLoraMetaRecord{
		Filename: "HeroStyle.safetensors",
		Arch:     "FLUX",
		Strength: 0.65,
		Summary:  "curated note",
	}
	if err := SaveUserLoraMetaIfMissing(orig); err != nil {
		t.Fatalf("first SaveUserLoraMetaIfMissing failed: %v", err)
	}
	// Case-insensitive match must preserve existing curated metadata.
	if err := SaveUserLoraMetaIfMissing(UserLoraMetaRecord{
		Filename: "herostyle.safetensors",
		Arch:     "SDXL",
		Strength: 1.1,
		Summary:  "should not overwrite",
	}); err != nil {
		t.Fatalf("second SaveUserLoraMetaIfMissing failed: %v", err)
	}

	raw, err := os.ReadFile(config.UserLoraMetaPath())
	if err != nil {
		t.Fatalf("read meta failed: %v", err)
	}
	var got map[string]UserLoraMetaRecord
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	rec := got["herostyle.safetensors"]
	if rec.Arch != "FLUX" || rec.Strength != 0.65 || rec.Summary != "curated note" {
		t.Fatalf("curated entry was overwritten: %+v", rec)
	}
}

func TestSaveUserLoraMetaConcurrentAtomicWrites(t *testing.T) {
	t.Setenv("HOPPER_HOME", t.TempDir())

	const workers = 24
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := SaveUserLoraMeta(UserLoraMetaRecord{
				Filename: fmt.Sprintf("lora_%02d.safetensors", idx),
				Arch:     "Krea2",
				Strength: 0.8,
			})
			if err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent SaveUserLoraMeta error: %v", err)
	}
	raw, err := os.ReadFile(config.UserLoraMetaPath())
	if err != nil {
		t.Fatalf("read meta failed: %v", err)
	}
	var got map[string]UserLoraMetaRecord
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("corrupted JSON after concurrent writes: %v", err)
	}
	if len(got) != workers {
		t.Fatalf("expected %d entries, got %d", workers, len(got))
	}
	if _, err := os.Stat(config.UserLoraMetaPath() + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("leftover .tmp file detected after concurrent writes")
	}
}

func writeFakeSafetensors(t *testing.T, path string, metadata map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	hdr := map[string]any{}
	if len(metadata) > 0 {
		hdr["__metadata__"] = metadata
	}
	b, err := json.Marshal(hdr)
	if err != nil {
		t.Fatal(err)
	}
	var lenBuf [8]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(b)))
	data := append(lenBuf[:], b...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanCatalogClassifiesModelsAndLoras(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOPPER_HOME", filepath.Join(tmp, "home"))

	root := filepath.Join(tmp, "models")
	previewDir := filepath.Join(tmp, "previews")
	if err := os.MkdirAll(previewDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFakeSafetensors(t, filepath.Join(root, "checkpoints", "base_xl.safetensors"), nil)
	if err := os.MkdirAll(filepath.Join(root, "diffusion_models"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "diffusion_models", "demo_turbo.gguf"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	// Non-model file should be ignored
	if err := os.WriteFile(filepath.Join(root, "checkpoints", "readme.txt"), []byte("ignore"), 0o644); err != nil {
		t.Fatal(err)
	}
	// LoRA with embedded metadata header
	writeFakeSafetensors(t, filepath.Join(root, "loras", "styles", "custom_pack.safetensors"), map[string]string{
		"ss_network_dim":        "32",
		"ss_base_model_version": "sdxl_base_v1-0",
	})
	previewPath := filepath.Join(previewDir, "custom_pack.png")
	if err := os.WriteFile(previewPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	// LoRA overridden by user_lora_meta.json
	writeFakeSafetensors(t, filepath.Join(root, "loras", "Krea-2", "krea_override.safetensors"), nil)
	if err := SaveUserLoraMeta(UserLoraMetaRecord{
		Filename: "krea_override.safetensors",
		Arch:     "Krea2",
		Strength: 0.55,
		Triggers: []string{"editorial", "film"},
		Summary:  "user curated",
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		ModelRoots: []config.ModelRoot{{Label: "TestRoot", Path: root}},
		PreviewDir: previewDir,
	}
	snap := ScanCatalog(cfg)
	if len(snap.Models) != 2 {
		t.Fatalf("expected 2 models (checkpoint + diffusion), got %d: %+v", len(snap.Models), snap.Models)
	}
	if len(snap.Loras) != 2 {
		t.Fatalf("expected 2 loras, got %d: %+v", len(snap.Loras), snap.Loras)
	}

	byKind := map[string]ModelEntry{}
	for _, m := range snap.Models {
		byKind[m.Kind] = m
	}
	if byKind["checkpoint"].Name != "base_xl.safetensors" || byKind["diffusion"].Name != "demo_turbo.gguf" {
		t.Fatalf("unexpected model classification: %+v", byKind)
	}

	// Previewed LoRA should be sorted first
	if snap.Loras[0].Name != "custom_pack" || snap.Loras[0].PreviewPath != previewPath {
		t.Fatalf("expected custom_pack with preview first, got %+v", snap.Loras[0])
	}
	if snap.Loras[0].Arch != "SDXL" || snap.Loras[0].Dim != "32" {
		t.Fatalf("expected safetensors header metadata SDXL/dim 32, got %+v", snap.Loras[0])
	}
	if snap.Loras[1].Name != "krea_override" || snap.Loras[1].Strength != 0.55 || snap.Loras[1].Summary != "user curated" {
		t.Fatalf("expected user_lora_meta override, got %+v", snap.Loras[1])
	}
}

func TestMoveToRecycleBinRejectsOutsideRoots(t *testing.T) {
	tmp := t.TempDir()
	allowed := filepath.Join(tmp, "outputs")
	outside := filepath.Join(tmp, "outside.png")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MoveToRecycleBin(outside, []string{allowed}); err == nil {
		t.Fatalf("expected MoveToRecycleBin to reject file outside allowedRoots")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain untouched: %v", err)
	}
}

func appendPNGChunk(buf *bytes.Buffer, chunkType string, data []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	buf.Write(lenBuf[:])
	buf.WriteString(chunkType)
	buf.Write(data)
	h := crc32.NewIEEE()
	h.Write([]byte(chunkType))
	h.Write(data)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], h.Sum32())
	buf.Write(crcBuf[:])
}

func buildTestPNG(width, height int, chunks [][2]string) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height))
	ihdr[8] = 8
	ihdr[9] = 2
	appendPNGChunk(&buf, "IHDR", ihdr)
	for _, ch := range chunks {
		appendPNGChunk(&buf, ch[0], []byte(ch[1]))
	}
	appendPNGChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func zlibCompress(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	zw := zlib.NewWriter(&b)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestParsePNGMetadataBoundaries(t *testing.T) {
	tmp := t.TempDir()

	// 1. Missing file
	missing := ParsePNGMetadata(filepath.Join(tmp, "nope.png"))
	if missing.Found || missing.Seed != -1 {
		t.Fatalf("expected missing file Found=false Seed=-1, got %+v", missing)
	}

	// 2. Non-PNG file
	nonPNG := filepath.Join(tmp, "fake.png")
	if err := os.WriteFile(nonPNG, []byte("not a png header"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ParsePNGMetadata(nonPNG); got.Found {
		t.Fatalf("expected non-PNG Found=false, got %+v", got)
	}

	// 3. Valid PNG with IHDR only (no metadata chunks)
	plainPNG := filepath.Join(tmp, "plain.png")
	if err := os.WriteFile(plainPNG, buildTestPNG(1024, 768, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := ParsePNGMetadata(plainPNG)
	if plain.Found || plain.Width != 1024 || plain.Height != 768 {
		t.Fatalf("expected plain PNG Found=false 1024x768, got %+v", plain)
	}

	// 4. ComfyUI graph in tEXt chunk
	graphJSON := `{
		"1": {"class_type": "CheckpointLoaderSimple", "inputs": {"ckpt_name": "demo.safetensors"}},
		"2": {"class_type": "LoraLoaderModelOnly", "inputs": {"lora_name": "film.safetensors", "strength_model": 0.7}},
		"3": {"class_type": "CLIPTextEncode", "inputs": {"text": "quiet travertine lobby"}},
		"4": {"class_type": "CLIPTextEncode", "inputs": {"text": "blurry, watermark"}},
		"5": {"class_type": "KSampler", "inputs": {"seed": 123456, "steps": 20, "cfg": 4.5, "sampler_name": "euler", "scheduler": "simple", "positive": ["3", 0], "negative": ["4", 0]}}
	}`
	comfyPNG := filepath.Join(tmp, "comfy.png")
	if err := os.WriteFile(comfyPNG, buildTestPNG(832, 1216, [][2]string{{"tEXt", "prompt\x00" + graphJSON}}), 0o644); err != nil {
		t.Fatal(err)
	}
	info := ParsePNGMetadata(comfyPNG)
	if !info.Found || info.Model != "demo.safetensors" || info.Seed != 123456 || info.Steps != 20 || info.Cfg != 4.5 {
		t.Fatalf("unexpected ComfyUI PNG metadata: %+v", info)
	}
	if info.Prompt != "quiet travertine lobby" || info.NegativePrompt != "blurry, watermark" {
		t.Fatalf("unexpected prompts: %+v", info)
	}
	if len(info.Loras) != 1 || info.Loras[0] != "film.safetensors:0.70" {
		t.Fatalf("unexpected loras: %+v", info.Loras)
	}

	// 5. A1111 parameters in iTXt (compressed) + zTXt Comfy prompt + corrupt zTXt resilience
	a1111 := filepath.Join(tmp, "a1111.png")
	itxtPayload := "parameters\x00\x01\x00\x00\x00" + zlibCompress(t, "sunlit portrait\nSteps: 28, CFG scale: 7")
	if err := os.WriteFile(a1111, buildTestPNG(512, 512, [][2]string{{"iTXt", itxtPayload}}), 0o644); err != nil {
		t.Fatal(err)
	}
	aInfo := ParsePNGMetadata(a1111)
	if !aInfo.Found || aInfo.RawSummary == "" {
		t.Fatalf("expected compressed iTXt parameters to parse, got %+v", aInfo)
	}

	ztxtPNG := filepath.Join(tmp, "ztxt.png")
	ztxtPayload := "prompt\x00\x00" + zlibCompress(t, graphJSON)
	if err := os.WriteFile(ztxtPNG, buildTestPNG(640, 640, [][2]string{{"zTXt", ztxtPayload}}), 0o644); err != nil {
		t.Fatal(err)
	}
	zInfo := ParsePNGMetadata(ztxtPNG)
	if !zInfo.Found || zInfo.Seed != 123456 {
		t.Fatalf("expected zTXt prompt to parse, got %+v", zInfo)
	}

	corruptPNG := filepath.Join(tmp, "corrupt_ztxt.png")
	if err := os.WriteFile(corruptPNG, buildTestPNG(64, 64, [][2]string{{"zTXt", "prompt\x00\x00not-zlib"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	cInfo := ParsePNGMetadata(corruptPNG)
	if cInfo.Found {
		t.Fatalf("expected corrupt zTXt to fail gracefully with Found=false, got %+v", cInfo)
	}
}
