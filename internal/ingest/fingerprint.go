package ingest

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxSafetensorsHeaderBytes = 64 * 1024 * 1024

type tensorDesc struct {
	DType string  `json:"dtype"`
	Shape []int64 `json:"shape"`
}

type headerSummary struct {
	Format        string
	TensorCount   int
	Keys          []string
	Shapes        map[string][]int64
	DTypeCounts   map[string]int
	Metadata      map[string]string
	GGUFArch      string
	GGUFFileType  uint32
	HasGGUFType   bool
	GGUFModelName string
}

func parseSafetensorsHeader(path string) (headerSummary, error) {
	f, err := os.Open(path)
	if err != nil {
		return headerSummary{}, err
	}
	defer f.Close()

	var lenBuf [8]byte
	if _, err := io.ReadFull(f, lenBuf[:]); err != nil {
		return headerSummary{}, fmt.Errorf("read safetensors header length: %w", err)
	}
	hdrLen := binary.LittleEndian.Uint64(lenBuf[:])
	if hdrLen < 2 || hdrLen > maxSafetensorsHeaderBytes {
		return headerSummary{}, fmt.Errorf("invalid safetensors header size: %d", hdrLen)
	}
	raw := make([]byte, hdrLen)
	if _, err := io.ReadFull(f, raw); err != nil {
		return headerSummary{}, fmt.Errorf("read safetensors header body: %w", err)
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return headerSummary{}, fmt.Errorf("parse safetensors header json: %w", err)
	}

	sum := headerSummary{
		Format:      "safetensors",
		Keys:        make([]string, 0, len(top)),
		Shapes:      map[string][]int64{},
		DTypeCounts: map[string]int{},
		Metadata:    map[string]string{},
	}

	if metaRaw, ok := top["__metadata__"]; ok {
		var metaMap map[string]any
		if json.Unmarshal(metaRaw, &metaMap) == nil {
			for k, v := range metaMap {
				sum.Metadata[k] = fmt.Sprint(v)
			}
		}
	}

	for k, v := range top {
		if k == "__metadata__" {
			continue
		}
		sum.Keys = append(sum.Keys, k)
		var td tensorDesc
		if json.Unmarshal(v, &td) == nil {
			if td.DType != "" {
				sum.DTypeCounts[td.DType]++
			}
			if len(td.Shape) > 0 && (len(sum.Shapes) < 64 || isDiagnosticShapeKey(k)) {
				sum.Shapes[k] = td.Shape
			}
		}
	}
	sort.Strings(sum.Keys)
	sum.TensorCount = len(sum.Keys)
	return sum, nil
}

func isDiagnosticShapeKey(k string) bool {
	low := strings.ToLower(k)
	return strings.Contains(low, "lora_down") ||
		strings.Contains(low, "lora_a") ||
		strings.Contains(low, "proj_lora1.down") ||
		strings.Contains(low, "to_k") ||
		strings.Contains(low, "attn2.to_k") ||
		strings.Contains(low, "context_embedder") ||
		strings.Contains(low, "label_emb")
}

// parseGGUFHeader decodes GGUF v2/v3 metadata KVs and leading tensor names in pure Go
// without loading large array values (e.g., 150k tokenizer vocab tables) into RAM.
func parseGGUFHeader(path string) (headerSummary, error) {
	f, err := os.Open(path)
	if err != nil {
		return headerSummary{}, err
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 256*1024)
	var magic [4]byte
	if _, err := io.ReadFull(br, magic[:]); err != nil {
		return headerSummary{}, err
	}
	if string(magic[:]) != "GGUF" {
		return headerSummary{}, fmt.Errorf("not a GGUF file (magic=%q)", string(magic[:]))
	}
	var version uint32
	if err := binary.Read(br, binary.LittleEndian, &version); err != nil {
		return headerSummary{}, err
	}
	if version < 2 || version > 3 {
		return headerSummary{}, fmt.Errorf("unsupported GGUF version %d", version)
	}
	var tensorCount, kvCount uint64
	if err := binary.Read(br, binary.LittleEndian, &tensorCount); err != nil {
		return headerSummary{}, err
	}
	if err := binary.Read(br, binary.LittleEndian, &kvCount); err != nil {
		return headerSummary{}, err
	}

	sum := headerSummary{
		Format:      "gguf",
		TensorCount: int(tensorCount),
		Keys:        make([]string, 0, 64),
		Shapes:      map[string][]int64{},
		DTypeCounts: map[string]int{},
		Metadata:    map[string]string{},
	}

	if kvCount > 100000 {
		return sum, fmt.Errorf("suspicious GGUF kv count: %d", kvCount)
	}

	for i := uint64(0); i < kvCount; i++ {
		key, err := readGGUFString(br, 4096)
		if err != nil {
			return sum, err
		}
		var vtype uint32
		if err := binary.Read(br, binary.LittleEndian, &vtype); err != nil {
			return sum, err
		}
		valStr, u32Val, okU32, err := readOrSkipGGUFValue(br, vtype, shouldKeepGGUFKey(key))
		if err != nil {
			return sum, err
		}
		if key == "general.architecture" && valStr != "" {
			sum.GGUFArch = valStr
		}
		if key == "general.name" && valStr != "" {
			sum.GGUFModelName = valStr
		}
		if key == "general.file_type" && okU32 {
			sum.GGUFFileType = u32Val
			sum.HasGGUFType = true
		}
		if shouldKeepGGUFKey(key) && valStr != "" {
			sum.Metadata[key] = valStr
		}
	}

	// Read leading tensor names (up to 96) for structural disambiguation
	limit := tensorCount
	if limit > 96 {
		limit = 96
	}
	for i := uint64(0); i < limit; i++ {
		name, err := readGGUFString(br, 1024)
		if err != nil {
			break
		}
		var ndims uint32
		if err := binary.Read(br, binary.LittleEndian, &ndims); err != nil || ndims > 16 {
			break
		}
		dims := make([]int64, ndims)
		for d := uint32(0); d < ndims; d++ {
			var dim uint64
			if err := binary.Read(br, binary.LittleEndian, &dim); err != nil {
				break
			}
			dims[d] = int64(dim)
		}
		var ggmlType uint32
		var offset uint64
		if err := binary.Read(br, binary.LittleEndian, &ggmlType); err != nil {
			break
		}
		if err := binary.Read(br, binary.LittleEndian, &offset); err != nil {
			break
		}
		sum.Keys = append(sum.Keys, name)
		if len(sum.Shapes) < 32 {
			sum.Shapes[name] = dims
		}
	}
	return sum, nil
}

func shouldKeepGGUFKey(k string) bool {
	return strings.HasPrefix(k, "general.") || k == "model" || k == "dtype" || k == "source.format"
}

func readGGUFString(r *bufio.Reader, maxKeep int) (string, error) {
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", err
	}
	if n > 64*1024*1024 {
		return "", fmt.Errorf("gguf string too large: %d", n)
	}
	if maxKeep <= 0 || int(n) > maxKeep {
		if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
			return "", err
		}
		return "", nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func ggufScalarSize(vtype uint32) (int64, bool) {
	switch vtype {
	case 0, 1, 7: // uint8, int8, bool
		return 1, true
	case 2, 3: // uint16, int16
		return 2, true
	case 4, 5, 6: // uint32, int32, float32
		return 4, true
	case 10, 11, 12: // uint64, int64, float64
		return 8, true
	default:
		return 0, false
	}
}

func readOrSkipGGUFValue(r *bufio.Reader, vtype uint32, keep bool) (string, uint32, bool, error) {
	switch vtype {
	case 0: // uint8
		var v uint8
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatUint(uint64(v), 10), uint32(v), true, err
	case 1: // int8
		var v int8
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatInt(int64(v), 10), 0, false, err
	case 2: // uint16
		var v uint16
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatUint(uint64(v), 10), uint32(v), true, err
	case 3: // int16
		var v int16
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatInt(int64(v), 10), 0, false, err
	case 4: // uint32
		var v uint32
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatUint(uint64(v), 10), v, true, err
	case 5: // int32
		var v int32
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatInt(int64(v), 10), uint32(v), v >= 0, err
	case 6: // float32
		var v float32
		err := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprintf("%g", v), 0, false, err
	case 7: // bool
		var v uint8
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatBool(v != 0), 0, false, err
	case 8: // string
		maxLen := 0
		if keep {
			maxLen = 2048
		}
		s, err := readGGUFString(r, maxLen)
		return s, 0, false, err
	case 9: // array
		var elemType uint32
		var count uint64
		if err := binary.Read(r, binary.LittleEndian, &elemType); err != nil {
			return "", 0, false, err
		}
		if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
			return "", 0, false, err
		}
		if sz, ok := ggufScalarSize(elemType); ok {
			if count > uint64(math.MaxInt64/sz) || count > 100000000 {
				return "", 0, false, fmt.Errorf("gguf array too large: %d", count)
			}
			_, err := io.CopyN(io.Discard, r, int64(count)*sz)
			return "", 0, false, err
		}
		for i := uint64(0); i < count; i++ {
			if _, _, _, err := readOrSkipGGUFValue(r, elemType, false); err != nil {
				return "", 0, false, err
			}
		}
		return "", 0, false, nil
	case 10: // uint64
		var v uint64
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatUint(v, 10), 0, false, err
	case 11: // int64
		var v int64
		err := binary.Read(r, binary.LittleEndian, &v)
		return strconv.FormatInt(v, 10), 0, false, err
	case 12: // float64
		var v float64
		err := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprintf("%g", v), 0, false, err
	default:
		return "", 0, false, fmt.Errorf("unknown gguf value type %d", vtype)
	}
}

func classifyWeights(filename string, sum headerSummary, rep *InspectReport) {
	rep.Format = sum.Format
	rep.TensorCount = sum.TensorCount
	rep.Signals = []string{}
	rep.Metadata = curateMetadata(sum.Metadata)
	rep.DType = inferDType(filename, sum)

	if sum.Format == "gguf" {
		classifyGGUF(filename, sum, rep)
		return
	}
	classifySafetensors(filename, sum, rep)
}

func classifySafetensors(filename string, sum headerSummary, rep *InspectReport) {
	lowName := strings.ToLower(filename)

	var (
		hasDiffModel        bool
		hasCondEmbed0       bool
		hasCondEmbed1       bool
		hasCondStage        bool
		hasFirstStage       bool
		hasEmbeddedVAE      bool
		hasEmbeddedTE       bool
		hasStandaloneVAE    bool
		hasAudioVideoVAE    bool
		hasLatentsStats     bool
		hasDecoderPrefix    bool
		hasTextModelClip    bool
		hasLLMEmbedTokens   bool
		hasT5Encoder        bool
		hasAnimaCrossAttn   bool
		hasAnimaLLMAdapter  bool
		hasCapEmbedder      bool
		hasContextRefiner   bool
		hasKreaQKNorm       bool
		hasKreaTextFusion   bool
		hasMossLayersProj   bool
		hasDoubleBlocks     bool
		hasSingleBlocks     bool
		hasContentModeBlock bool
		hasWanCrossAttn     bool
		hasMinimaxKeys      bool
		hasSeedVR2Keys      bool
		hasAdaLNMod         bool
		hasInputBlocks      bool
		hasDiffusersUnet    bool
		hasLoraTe2          bool
		hasLoraTe1          bool
		hasLoraUnet         bool
		hasScaleTensors     bool

		adapterStandard  int
		adapterPEFT      int
		adapterLoHa      int
		adapterLoKr      int
		adapterXLabs     int
		adapterDiffusers int
		adapterKohya     int
	)

	for _, k := range sum.Keys {
		low := strings.ToLower(k)
		switch {
		case strings.Contains(low, ".lora_up.") || strings.Contains(low, ".lora_down.") || strings.HasSuffix(low, ".lora_up") || strings.HasSuffix(low, ".lora_down"):
			adapterStandard++
		case strings.Contains(low, ".lora_a.") || strings.Contains(low, ".lora_b.") || strings.HasSuffix(low, ".lora_a") || strings.HasSuffix(low, ".lora_b"):
			adapterPEFT++
		case strings.Contains(low, ".hada_w1_a") || strings.HasSuffix(low, ".a1.weight") || strings.HasSuffix(low, ".b1.weight"):
			adapterLoHa++
		case strings.Contains(low, ".lokr_w1") || strings.Contains(low, ".lokr_w2"):
			adapterLoKr++
		case strings.Contains(low, ".proj_lora1.") || strings.Contains(low, ".proj_lora2."):
			adapterXLabs++
		case strings.Contains(low, "_lora.down.") || strings.Contains(low, "_lora.up."):
			adapterDiffusers++
		}
		if strings.HasPrefix(low, "lora_unet_") || strings.HasPrefix(low, "lora_te") {
			adapterKohya++
		}
		if strings.HasPrefix(low, "lora_te2_") {
			hasLoraTe2 = true
		}
		if strings.HasPrefix(low, "lora_te1_") || strings.HasPrefix(low, "lora_te_") {
			hasLoraTe1 = true
		}
		if strings.HasPrefix(low, "lora_unet_") {
			hasLoraUnet = true
		}
		if strings.HasPrefix(low, "unet.down_blocks.") || strings.HasPrefix(low, "unet.up_blocks.") {
			hasDiffusersUnet = true
		}
		if strings.HasPrefix(low, "model.diffusion_model.") {
			hasDiffModel = true
		}
		if strings.HasPrefix(low, "model.diffusion_model.input_blocks.") {
			hasInputBlocks = true
		}
		if strings.HasPrefix(low, "conditioner.embedders.0.") {
			hasCondEmbed0 = true
		}
		if strings.HasPrefix(low, "conditioner.embedders.1.") {
			hasCondEmbed1 = true
		}
		if strings.HasPrefix(low, "cond_stage_model.") {
			hasCondStage = true
		}
		if strings.HasPrefix(low, "first_stage_model.") {
			hasFirstStage = true
		}
		if strings.HasPrefix(low, "vae.decoder.") || strings.HasPrefix(low, "vae.encoder.") {
			hasEmbeddedVAE = true
		}
		if strings.HasPrefix(low, "text_encoders.") {
			hasEmbeddedTE = true
		}
		if strings.HasPrefix(low, "decoder.conv_in") || strings.HasPrefix(low, "decoder.conv_out") {
			hasStandaloneVAE = true
		}
		if strings.HasPrefix(low, "audio_vae.decoder.") || strings.HasPrefix(low, "audio_vae.encoder.") {
			hasAudioVideoVAE = true
		}
		if low == "latents_mean" || low == "latents_std" {
			hasLatentsStats = true
		}
		if strings.HasPrefix(low, "decoder.") {
			hasDecoderPrefix = true
		}
		if strings.HasPrefix(low, "text_model.embeddings.") || strings.HasPrefix(low, "text_model.encoder.") {
			hasTextModelClip = true
		}
		if strings.HasPrefix(low, "model.embed_tokens.") || strings.HasPrefix(low, "model.layers.") ||
			strings.HasPrefix(low, "model.language_model.embed_tokens.") || strings.HasPrefix(low, "model.language_model.layers.") {
			hasLLMEmbedTokens = true
		}
		if strings.HasPrefix(low, "encoder.block.0.layer.") {
			hasT5Encoder = true
		}
		if strings.Contains(low, "adaln_modulation_cross_attn") {
			hasAnimaCrossAttn = true
		}
		if strings.Contains(low, "llm_adapter.") {
			hasAnimaLLMAdapter = true
		}
		if strings.HasPrefix(low, "cap_embedder.") || strings.Contains(low, ".cap_embedder.") {
			hasCapEmbedder = true
		}
		if strings.HasPrefix(low, "context_refiner.") || strings.Contains(low, ".context_refiner.") || strings.Contains(low, ".noise_refiner.") {
			hasContextRefiner = true
		}
		if strings.Contains(low, ".attn.qknorm.") {
			hasKreaQKNorm = true
		}
		if strings.Contains(low, "transformer.text_fusion") || strings.Contains(low, "transformer.time_mod_proj") {
			hasKreaTextFusion = true
		}
		if strings.Contains(low, ".proj.ffn_up_gate") || strings.Contains(low, ".proj.qkv.") || strings.Contains(low, ".proj.ffn_down.") {
			hasMossLayersProj = true
		}
		if strings.HasPrefix(low, "double_blocks.") || strings.Contains(low, ".double_blocks.") || strings.Contains(low, "lora_unet_double_blocks") {
			hasDoubleBlocks = true
		}
		if strings.HasPrefix(low, "single_blocks.") || strings.Contains(low, ".single_blocks.") || strings.Contains(low, "lora_unet_single_blocks") {
			hasSingleBlocks = true
		}
		if strings.Contains(low, "content_mode_blocks.") {
			hasContentModeBlock = true
		}
		if strings.Contains(low, "blocks.0.cross_attn.") {
			hasWanCrossAttn = true
		}
		if strings.Contains(low, "audio_blocks.") || strings.Contains(low, "video_blocks.") {
			hasMinimaxKeys = true
		}
		if strings.Contains(low, ".ada.txt.attn_gate") || strings.Contains(low, ".ada.txt.attn_scale") {
			hasSeedVR2Keys = true
		}
		if strings.Contains(low, "adaln_modulation.") {
			hasAdaLNMod = true
		}
		if strings.HasSuffix(low, ".weight_scale") {
			hasScaleTensors = true
		}
	}

	if hasScaleTensors && rep.DType == "I8" {
		rep.DType = "INT8 (convrot)"
	}

	adapterTotal := adapterStandard + adapterPEFT + adapterLoHa + adapterLoKr + adapterXLabs + adapterDiffusers
	isAdapter := adapterTotal >= 8 || (adapterKohya >= 8 && !hasFirstStage)

	// 1. Adapter (LoRA / PEFT / LoHa / LoKr / XLabs / Diffusers)
	if isAdapter {
		rep.Kind = "lora"
		rep.SuggestedStrength = 0.8
		switch {
		case adapterLoKr > 0:
			rep.AdapterFormat = "LoKr"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:LoKr (%d tensors)", adapterLoKr))
		case adapterLoHa > 0:
			rep.AdapterFormat = "LoHa"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:LoHa (%d tensors)", adapterLoHa))
		case adapterXLabs > 0:
			rep.AdapterFormat = "XLabs"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:XLabs (%d tensors)", adapterXLabs))
		case adapterDiffusers > 0:
			rep.AdapterFormat = "Diffusers"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:Diffusers _lora.down/up (%d tensors)", adapterDiffusers))
		case adapterPEFT > adapterStandard:
			rep.AdapterFormat = "PEFT"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:PEFT lora_A/B (%d tensors)", adapterPEFT))
		default:
			rep.AdapterFormat = "LoRA"
			rep.Signals = append(rep.Signals, fmt.Sprintf("adapter:LoRA up/down (%d tensors)", maxInt(adapterStandard, adapterKohya)))
		}

		rep.SuggestedDim = inferLoraDim(sum)
		rep.SuggestedTriggers = extractSuggestedTriggers(sum.Metadata)
		metaAll := strings.ToLower(sum.Metadata["modelspec.architecture"] + " " + sum.Metadata["ss_base_model_version"] + " " + sum.Metadata["ss_sd_model_name"] + " " + lowName)

		// Structural tensor signatures ALWAYS take priority over filename keywords.
		switch {
		case hasAnimaCrossAttn || hasAnimaLLMAdapter:
			rep.Arch = "Anima"
			rep.Confidence = "high"
			rep.Signals = append(rep.Signals, "tensor:diffusion_model.blocks.*.adaln_modulation_cross_attn")
		case hasKreaTextFusion || hasKreaQKNorm || strings.Contains(lowName, "krea") || strings.Contains(lowName, "_k2_"):
			rep.Arch = "Krea2"
			rep.Confidence = "high"
			if hasKreaTextFusion {
				rep.Signals = append(rep.Signals, "tensor:transformer.text_fusion / time_mod_proj")
			} else {
				rep.Signals = append(rep.Signals, "signal:krea2")
			}
			if strings.Contains(lowName, "style_ref") {
				rep.SuggestedStrength = 1.0
			}
		case hasMossLayersProj || strings.Contains(metaAll, "moss"):
			rep.Arch = "MOSS"
			rep.Confidence = "high"
			rep.Signals = append(rep.Signals, "tensor:layers.*.proj.* (MOSS)")
		case hasDoubleBlocks || hasSingleBlocks:
			rep.Arch = "FLUX.1"
			rep.Confidence = "high"
			rep.Signals = append(rep.Signals, "tensor:double_blocks / single_blocks")
		case hasContextRefiner || (hasAdaLNMod && (strings.Contains(metaAll, "z_image") || strings.Contains(metaAll, "z-image") || strings.Contains(metaAll, "zit") || strings.Contains(metaAll, "z-detail") || strings.Contains(metaAll, "lumina") || hasKeyPrefix(sum.Keys, "diffusion_model.layers."))):
			rep.Arch = "Z-Image"
			rep.Confidence = "high"
			if hasContextRefiner {
				rep.Signals = append(rep.Signals, "tensor:diffusion_model.context_refiner / noise_refiner")
			} else {
				rep.Signals = append(rep.Signals, "tensor:diffusion_model.layers.*.adaLN_modulation")
			}
		case hasLoraTe2 || strings.Contains(metaAll, "sdxl") || strings.Contains(metaAll, "illustrious") || strings.Contains(metaAll, "noob") || strings.Contains(metaAll, "ilxl"):
			if strings.Contains(metaAll, "noob") || strings.Contains(metaAll, "illustrious") || strings.Contains(metaAll, "ilxl") {
				rep.Arch = "NoobAI / ILXL"
			} else {
				rep.Arch = "SDXL"
			}
			rep.Confidence = "high"
			if hasLoraTe2 {
				rep.Signals = append(rep.Signals, "tensor:lora_te2_* (dual text encoder)")
			} else {
				rep.Signals = append(rep.Signals, "meta:sdxl/ilxl")
			}
		case strings.Contains(metaAll, "flux"):
			rep.Arch = "FLUX.1"
			rep.Confidence = "medium"
			rep.Signals = append(rep.Signals, "meta:flux")
		case strings.Contains(metaAll, "minimax") || strings.Contains(metaAll, "viggle"):
			rep.Arch = "MiniMax H3"
			rep.Confidence = "medium"
			rep.Signals = append(rep.Signals, "signal:minimax-video-lora")
		case hasWanCrossAttn || strings.Contains(metaAll, "wan2") || strings.Contains(metaAll, "wan_"):
			rep.Arch = "Wan"
			rep.Confidence = "medium"
			rep.Signals = append(rep.Signals, "tensor:blocks.*.cross_attn")
		case hasLoraUnet || hasLoraTe1 || hasDiffusersUnet:
			if hasCrossAttnDim(sum.Shapes, 2048) || strings.Contains(lowName, "_xl_") || strings.Contains(lowName, "sdxl") {
				rep.Arch = "SDXL"
				rep.Confidence = "high"
				rep.Signals = append(rep.Signals, "tensor:unet/lora_unet (SDXL)")
			} else if hasCrossAttnDim(sum.Shapes, 768) {
				rep.Arch = "SD1.5"
				rep.Confidence = "high"
				rep.Signals = append(rep.Signals, "shape:cross_attn=768 (SD1.5)")
			} else {
				rep.Arch = "SDXL"
				rep.Confidence = "medium"
				rep.Signals = append(rep.Signals, "tensor:lora_unet / diffusers unet")
			}
		default:
			rep.Arch = "Unknown"
			rep.Confidence = "low"
		}
		return
	}

	// 2. Complete Checkpoint (UNet/DiT + Text Encoder + Built-in VAE, including AIO Z-Image checkpoints)
	hasAnyVAE := hasFirstStage || hasEmbeddedVAE
	hasAnyTE := hasCondEmbed0 || hasCondEmbed1 || hasCondStage || hasLLMEmbedTokens || hasEmbeddedTE
	if hasAnyVAE && (hasDiffModel || hasCapEmbedder) && hasAnyTE {
		rep.Kind = "checkpoint"
		rep.Confidence = "high"
		switch {
		case hasCondEmbed1:
			if strings.Contains(lowName, "noob") || strings.Contains(lowName, "illustrious") || strings.Contains(lowName, "ilxl") || strings.Contains(lowName, "nai4") {
				rep.Arch = "NoobAI / ILXL"
			} else {
				rep.Arch = "SDXL"
			}
			rep.Signals = append(rep.Signals,
				"tensor:model.diffusion_model.*",
				"tensor:conditioner.embedders.0 + embedders.1 (CLIP-L + OpenCLIP-G)",
				"tensor:first_stage_model.* (内置 VAE)",
			)
		case hasCapEmbedder:
			rep.Arch = "Z-Image"
			rep.Signals = append(rep.Signals, "tensor:cap_embedder + text_encoders + vae (AIO checkpoint)")
		case hasCondStage:
			rep.Arch = "SD1.5"
			rep.Signals = append(rep.Signals, "tensor:model.diffusion_model + cond_stage_model + first_stage_model")
		default:
			rep.Arch = "SDXL"
			rep.Signals = append(rep.Signals, "tensor:diffusion + conditioner + first_stage_model")
		}
		return
	}

	// 3. Text Encoders (CLIP / T5 / Qwen / Qwen-VL / Gemma) — evaluated BEFORE diffusion filename fallbacks!
	if hasTextModelClip && !hasDiffModel {
		rep.Kind = "text_encoder"
		rep.Arch = "CLIP"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:text_model.embeddings / text_model.encoder")
		return
	}
	if hasT5Encoder && !hasDiffModel {
		rep.Kind = "text_encoder"
		rep.Arch = "T5"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:encoder.block.0.layer.* (T5)")
		return
	}
	if hasLLMEmbedTokens && !hasDiffModel && !hasCapEmbedder {
		rep.Kind = "text_encoder"
		switch {
		case strings.Contains(lowName, "qwen"):
			rep.Arch = "Qwen"
		case strings.Contains(lowName, "gemma"):
			rep.Arch = "Gemma"
		default:
			rep.Arch = "LLM TextEncoder"
		}
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:model[.language_model].embed_tokens + layers.*")
		return
	}

	// 4. Standalone VAE (image / video / audio VAE) — evaluated BEFORE diffusion filename fallbacks!
	if (hasStandaloneVAE || hasAudioVideoVAE || (hasLatentsStats && hasDecoderPrefix)) && !hasDiffModel {
		rep.Kind = "vae"
		rep.Arch = inferVAEArch(lowName, sum.Metadata)
		rep.Confidence = "high"
		if hasAudioVideoVAE {
			rep.Signals = append(rep.Signals, "tensor:audio_vae.decoder / encoder")
		} else if hasLatentsStats {
			rep.Signals = append(rep.Signals, "tensor:latents_mean/std + decoder.*")
		} else {
			rep.Signals = append(rep.Signals, "tensor:decoder.conv_in / decoder.conv_out")
		}
		return
	}
	if strings.Contains(lowName, "vae") && (hasDecoderPrefix || hasKeyPrefix(sum.Keys, "encoder.") || hasKeyPrefix(sum.Keys, "first_stage_model.") || hasKeyPrefix(sum.Keys, "condition_encoder.")) {
		rep.Kind = "vae"
		rep.Arch = inferVAEArch(lowName, sum.Metadata)
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:vae decoder/encoder + name:vae")
		return
	}

	// 5. SeedVR2 / Upscaler weights
	if hasSeedVR2Keys || strings.Contains(lowName, "seedvr") {
		rep.Kind = "upscale"
		rep.Arch = "SeedVR2"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:blocks.*.ada.txt.attn_gate (SeedVR2)")
		return
	}

	// 6. Standalone Diffusion / UNet / DiT Models
	switch {
	case hasAnimaCrossAttn:
		rep.Kind = "diffusion"
		rep.Arch = "Anima"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:model.diffusion_model.blocks.*.adaln_modulation_cross_attn")
		return
	case hasCapEmbedder && (hasContextRefiner || hasAdaLNMod):
		rep.Kind = "diffusion"
		rep.Arch = "Z-Image"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:cap_embedder.* + context_refiner.* (Lumina2/Z-Image)")
		return
	case hasKreaQKNorm:
		rep.Kind = "diffusion"
		rep.Arch = "Krea2"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:blocks.*.attn.qknorm.*")
		return
	case hasMossLayersProj:
		rep.Kind = "diffusion"
		rep.Arch = "MOSS"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:layers.*.proj.ffn_up_gate / qkv")
		return
	case hasContentModeBlock:
		rep.Kind = "diffusion"
		rep.Arch = "FLUX.3 Klein"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:content_mode_blocks.*")
		return
	case hasDoubleBlocks && hasSingleBlocks:
		rep.Kind = "diffusion"
		rep.Arch = "FLUX.1"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:double_blocks.* + single_blocks.*")
		return
	case hasMinimaxKeys || strings.Contains(lowName, "minimax_h3") || strings.Contains(lowName, "relayvsr"):
		rep.Kind = "diffusion"
		rep.Arch = "MiniMax H3"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "signal:minimax_h3/relayvsr diffusion")
		return
	case hasWanCrossAttn:
		rep.Kind = "diffusion"
		rep.Arch = "Wan"
		rep.Confidence = "high"
		rep.Signals = append(rep.Signals, "tensor:blocks.*.cross_attn.*")
		return
	case hasInputBlocks && !hasFirstStage:
		rep.Kind = "diffusion"
		if strings.Contains(lowName, "xl") {
			rep.Arch = "SDXL"
		} else {
			rep.Arch = "SD1.5"
		}
		rep.Confidence = "medium"
		rep.Signals = append(rep.Signals, "tensor:model.diffusion_model.input_blocks.* (no VAE)")
		return
	}

	// 7. Latent Upscale auxiliary weights
	if strings.Contains(lowName, "upscal") {
		rep.Kind = "upscale"
		rep.Arch = "Latent Upscaler"
		rep.Confidence = "medium"
		rep.Signals = append(rep.Signals, "signal:upscaler weights")
		return
	}

	rep.Kind = "unknown"
	rep.Arch = "Unknown"
	rep.Confidence = "low"
	if len(sum.Keys) > 0 {
		rep.Signals = append(rep.Signals, "sample_key:"+sum.Keys[0])
	}
}

func classifyGGUF(filename string, sum headerSummary, rep *InspectReport) {
	arch := strings.ToLower(strings.TrimSpace(sum.GGUFArch))
	lowName := strings.ToLower(filename)
	modelField := strings.ToLower(sum.Metadata["model"])

	hasQKNorm := false
	hasContentMode := false
	hasDouble := false
	hasMossProj := false
	for _, k := range sum.Keys {
		low := strings.ToLower(k)
		if strings.Contains(low, ".attn.qknorm.") {
			hasQKNorm = true
		}
		if strings.Contains(low, "content_mode_blocks.") {
			hasContentMode = true
		}
		if strings.HasPrefix(low, "double_blocks.") {
			hasDouble = true
		}
		if strings.Contains(low, ".proj.qkv.") || strings.Contains(low, ".proj.ffn_") {
			hasMossProj = true
		}
	}

	if arch != "" {
		rep.Signals = append(rep.Signals, "gguf:general.architecture="+arch)
	}

	switch {
	case arch == "qwen3" || arch == "qwen2" || arch == "llama" || strings.HasPrefix(arch, "gemma") || arch == "t5" || arch == "t5encoder":
		rep.Kind = "text_encoder"
		rep.Arch = strings.ToUpper(arch[:1]) + arch[1:]
		rep.Confidence = "high"
		return
	case strings.HasPrefix(arch, "qwen_image"):
		rep.Kind = "diffusion"
		if hasQKNorm || strings.Contains(lowName, "krea") {
			rep.Arch = "Krea2"
			rep.Signals = append(rep.Signals, "tensor:blocks.*.attn.qknorm (Krea2 disambiguated from qwen_image)")
		} else {
			rep.Arch = "Qwen-Image"
		}
		rep.Confidence = "high"
		return
	case arch == "flux":
		rep.Kind = "diffusion"
		if hasContentMode || strings.Contains(modelField, "f3-image") || strings.Contains(lowName, "klein") || strings.Contains(lowName, "flux-3") {
			rep.Arch = "FLUX.3 Klein"
			rep.Signals = append(rep.Signals, "tensor:content_mode_blocks / model=f3-image")
		} else if hasDouble {
			rep.Arch = "FLUX.1"
			rep.Signals = append(rep.Signals, "tensor:double_blocks.*")
		} else {
			rep.Arch = "FLUX.1"
		}
		rep.Confidence = "high"
		return
	case arch == "wan":
		rep.Kind = "diffusion"
		rep.Arch = "Wan"
		rep.Confidence = "high"
		return
	case strings.Contains(arch, "ltx") || strings.Contains(lowName, "ltx"):
		rep.Kind = "diffusion"
		rep.Arch = "LTX"
		rep.Confidence = "high"
		return
	case strings.Contains(arch, "minimax") || strings.Contains(lowName, "minimax_h3"):
		rep.Kind = "diffusion"
		rep.Arch = "MiniMax H3"
		rep.Confidence = "high"
		return
	case hasMossProj || strings.Contains(arch, "moss") || strings.Contains(lowName, "moss"):
		rep.Kind = "diffusion"
		rep.Arch = "MOSS"
		rep.Confidence = "high"
		return
	case strings.Contains(arch, "ming") || strings.Contains(lowName, "ming-image") || strings.Contains(lowName, "ming_image"):
		rep.Kind = "diffusion"
		rep.Arch = "Ming-Image"
		rep.Confidence = "high"
		return
	case strings.Contains(arch, "sdxl"):
		rep.Kind = "diffusion"
		rep.Arch = "SDXL"
		rep.Confidence = "high"
		return
	case strings.Contains(arch, "seedvr") || strings.Contains(lowName, "seedvr"):
		rep.Kind = "upscale"
		rep.Arch = "SeedVR2"
		rep.Confidence = "medium"
		return
	}

	rep.Kind = "unknown"
	rep.Arch = "Unknown"
	rep.Confidence = "low"
}

func inferVAEArch(lowName string, meta map[string]string) string {
	s := lowName + " " + strings.ToLower(meta["modelspec.architecture"])
	switch {
	case strings.Contains(s, "flux2"):
		return "FLUX.2 / MOSS VAE"
	case strings.Contains(s, "flux") || strings.HasPrefix(lowName, "ae.") || strings.Contains(lowName, "_ae."):
		return "FLUX / Z-Image VAE"
	case strings.Contains(s, "qwen"):
		return "Qwen / Krea2 / Anima VAE"
	case strings.Contains(s, "minimax"):
		return "MiniMax H3 VAE"
	case strings.Contains(s, "sdxl"):
		return "SDXL VAE"
	default:
		return "VAE"
	}
}

var quantTagRe = regexp.MustCompile(`(?i)\b(Q[2-8]_[A-Z0-9_]+|BF16|FP16|FP8|F16|F32|INT8|NVFP4|W4A8)\b`)

func inferDType(filename string, sum headerSummary) string {
	if sum.Format == "gguf" {
		if m := quantTagRe.FindString(filename); m != "" {
			return strings.ToUpper(m)
		}
		if sum.HasGGUFType {
			switch sum.GGUFFileType {
			case 0:
				return "F32"
			case 1:
				return "F16"
			case 2:
				return "Q4_0"
			case 7:
				return "Q8_0"
			case 12:
				return "Q4_K_S"
			case 14:
				return "Q4_K_M"
			case 15:
				return "Q5_K_S"
			case 16:
				return "Q5_K_M"
			case 17:
				return "Q6_K"
			case 30:
				return "BF16"
			}
		}
		return "GGUF"
	}
	bestDT := ""
	bestCnt := 0
	for dt, cnt := range sum.DTypeCounts {
		if cnt > bestCnt {
			bestDT = dt
			bestCnt = cnt
		}
	}
	return bestDT
}

func inferLoraDim(sum headerSummary) string {
	if d := strings.TrimSpace(sum.Metadata["ss_network_dim"]); d != "" {
		return d
	}
	for k, sh := range sum.Shapes {
		low := strings.ToLower(k)
		if (strings.Contains(low, "lora_down") || strings.Contains(low, "lora_a") || strings.Contains(low, "proj_lora1.down")) && len(sh) >= 2 {
			rank := sh[0]
			if sh[1] > 0 && sh[1] < rank {
				rank = sh[1]
			}
			if rank > 0 && rank <= 512 {
				return strconv.FormatInt(rank, 10)
			}
		}
	}
	return ""
}

func extractSuggestedTriggers(meta map[string]string) []string {
	if len(meta) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 64 {
			return
		}
		low := strings.ToLower(s)
		if seen[low] {
			return
		}
		seen[low] = true
		out = append(out, s)
	}
	for _, k := range []string{"modelspec.trigger_phrase", "trigger_words", "triggers"} {
		if raw := strings.TrimSpace(meta[k]); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				add(part)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	// Parse Kohya ss_tag_frequency JSON: {"dataset": {"tag1": 40, "tag2": 32}}
	rawFreq := strings.TrimSpace(meta["ss_tag_frequency"])
	if rawFreq == "" {
		return nil
	}
	var outer map[string]map[string]float64
	if json.Unmarshal([]byte(rawFreq), &outer) != nil {
		return nil
	}
	counts := map[string]float64{}
	for _, inner := range outer {
		for tag, cnt := range inner {
			t := strings.TrimSpace(tag)
			if t == "" || isGenericTrainingTag(t) {
				continue
			}
			counts[t] += cnt
		}
	}
	type kv struct {
		tag string
		cnt float64
	}
	ranked := make([]kv, 0, len(counts))
	for t, c := range counts {
		ranked = append(ranked, kv{tag: t, cnt: c})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].cnt != ranked[j].cnt {
			return ranked[i].cnt > ranked[j].cnt
		}
		return ranked[i].tag < ranked[j].tag
	})
	for i := 0; i < len(ranked) && i < 3; i++ {
		add(ranked[i].tag)
	}
	return out
}

func isGenericTrainingTag(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "1girl", "1boy", "solo", "masterpiece", "best quality", "highres", "absurdres",
		"looking at viewer", "simple background", "white background", "upper body", "portrait":
		return true
	}
	return false
}

func curateMetadata(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	keep := []string{
		"modelspec.architecture", "modelspec.title", "modelspec.prediction_type",
		"ss_base_model_version", "ss_sd_model_name", "ss_network_dim", "ss_network_alpha",
		"ss_network_module", "repack", "note", "format",
		"general.architecture", "general.name", "general.basename", "general.size_label", "general.file_type", "model",
	}
	out := map[string]string{}
	for _, k := range keep {
		if v := strings.TrimSpace(meta[k]); v != "" {
			if len(v) > 160 {
				v = v[:160] + "..."
			}
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hasKeyPrefix(keys []string, prefix string) bool {
	for _, k := range keys {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func hasCrossAttnDim(shapes map[string][]int64, target int64) bool {
	for k, sh := range shapes {
		low := strings.ToLower(k)
		if strings.Contains(low, "attn2") && (strings.Contains(low, "to_k") || strings.Contains(low, "to_v")) {
			for _, d := range sh {
				if d == target {
					return true
				}
			}
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// SuggestedSubdirFor maps classified Kind + Arch to clean ComfyUI standard folders.
func SuggestedSubdirFor(kind, arch string) string {
	switch kind {
	case "checkpoint":
		return "checkpoints"
	case "diffusion":
		return "diffusion_models"
	case "vae":
		return "vae"
	case "text_encoder":
		return "text_encoders"
	case "upscale":
		return "upscale_models"
	case "lora":
		switch arch {
		case "NoobAI / ILXL":
			return filepath.ToSlash(filepath.Join("loras", "NoobAI-XL"))
		case "SDXL":
			return filepath.ToSlash(filepath.Join("loras", "SDXL"))
		case "SD1.5":
			return filepath.ToSlash(filepath.Join("loras", "SD1.5"))
		case "Krea2":
			return filepath.ToSlash(filepath.Join("loras", "Krea-2"))
		case "Anima":
			return filepath.ToSlash(filepath.Join("loras", "Anima"))
		case "Z-Image":
			return filepath.ToSlash(filepath.Join("loras", "Z-Image"))
		case "FLUX.1", "FLUX.3 Klein":
			return filepath.ToSlash(filepath.Join("loras", "FLUX"))
		case "MOSS":
			return filepath.ToSlash(filepath.Join("loras", "MOSS"))
		case "Wan":
			return filepath.ToSlash(filepath.Join("loras", "Wan"))
		case "LTX":
			return filepath.ToSlash(filepath.Join("loras", "LTX"))
		case "MiniMax H3":
			return filepath.ToSlash(filepath.Join("loras", "MiniMax"))
		default:
			return "loras"
		}
	default:
		return ""
	}
}
