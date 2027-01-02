package catalog

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"hopper/internal/config"
)

type ModelEntry struct {
	Name   string  `json:"name"`
	Rel    string  `json:"rel"`
	Path   string  `json:"path"`
	Root   string  `json:"root"`
	Kind   string  `json:"kind"` // "checkpoint" | "diffusion" | "lora"
	SizeMB float64 `json:"size_mb"`
}

type LoraEntry struct {
	Name        string   `json:"name"`
	Rel         string   `json:"rel"`
	ComfyName   string   `json:"comfy_name"`
	Path        string   `json:"path"`
	Root        string   `json:"root"`
	SizeMB      float64  `json:"size_mb"`
	Arch        string   `json:"arch"`
	Dim         string   `json:"dim,omitempty"`
	Strength    float64  `json:"strength"`
	Triggers    []string `json:"triggers,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	PreviewPath string   `json:"preview_path,omitempty"`
}

type CatalogSnapshot struct {
	Models []ModelEntry `json:"models"`
	Loras  []LoraEntry  `json:"loras"`
}

type GalleryItem struct {
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Root       string  `json:"root"`
	Kind       string  `json:"kind"` // "image" | "video" | "audio"
	SizeKB     float64 `json:"size_kb"`
	MTime      int64   `json:"mtime"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Resolution string  `json:"resolution,omitempty"`
	Starred    bool    `json:"starred"`
}

type PNGMetaInfo struct {
	Found          bool     `json:"found"`
	Model          string   `json:"model,omitempty"`
	Prompt         string   `json:"prompt,omitempty"`
	NegativePrompt string   `json:"negative_prompt,omitempty"`
	Steps          int      `json:"steps,omitempty"`
	Cfg            float64  `json:"cfg,omitempty"`
	Sampler        string   `json:"sampler,omitempty"`
	Scheduler      string   `json:"scheduler,omitempty"`
	Seed           int64    `json:"seed"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	Loras          []string `json:"loras"`
	RawSummary     string   `json:"raw_summary,omitempty"`
}

var (
	imgDimMu    sync.RWMutex
	imgDimCache = map[string][2]int{}

	stMetaMu    sync.RWMutex
	stMetaCache = map[string][2]string{} // [arch, dim]
)

// MoveToRecycleBin sends a file inside configured gallery/output roots to the platform recycle bin / trash.
func MoveToRecycleBin(rawPath string, allowedRoots []string) error {
	clean, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return err
	}
	low := strings.ToLower(clean)
	allowed := false
	for _, r := range allowedRoots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		rAbs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		if strings.HasPrefix(low, strings.ToLower(rAbs)+string(filepath.Separator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("仅允许将已配置输出目录中的作品移入回收站")
	}
	fi, err := os.Stat(clean)
	if err != nil || fi.IsDir() {
		return fmt.Errorf("文件不存在或为目录")
	}
	return moveToRecycleBin(clean)
}

// TrashFile sends an explicitly user-confirmed regular file to the platform recycle bin / trash.
func TrashFile(rawPath string) error {
	clean, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return err
	}
	fi, err := os.Stat(clean)
	if err != nil || fi.IsDir() {
		return fmt.Errorf("文件不存在或为目录")
	}
	return moveToRecycleBin(clean)
}

// UserLoraMetaRecord stores Hopper-owned user metadata for an imported LoRA without mutating external JSONs.
type UserLoraMetaRecord struct {
	Filename string   `json:"filename"`
	Arch     string   `json:"arch,omitempty"`
	Strength float64  `json:"recommended_strength,omitempty"`
	Triggers []string `json:"triggers,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Preview  string   `json:"preview,omitempty"`
}

// SaveUserLoraMeta atomically upserts one LoRA metadata entry into ~/.hopper/user_lora_meta.json.
func SaveUserLoraMeta(rec UserLoraMetaRecord) error {
	return saveUserLoraMeta(rec, true)
}

// SaveUserLoraMetaIfMissing writes default LoRA metadata only when no user-curated entry exists yet.
func SaveUserLoraMetaIfMissing(rec UserLoraMetaRecord) error {
	return saveUserLoraMeta(rec, false)
}

var userLoraMetaMu sync.Mutex

func saveUserLoraMeta(rec UserLoraMetaRecord, overwrite bool) error {
	fn := strings.TrimSpace(filepath.Base(rec.Filename))
	if fn == "" || fn == "." || fn == ".." {
		return fmt.Errorf("lora filename is required")
	}
	userLoraMetaMu.Lock()
	defer userLoraMetaMu.Unlock()

	rec.Filename = fn
	path := config.UserLoraMetaPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	existing := map[string]UserLoraMetaRecord{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	key := strings.ToLower(fn)
	if !overwrite {
		if _, exists := existing[key]; exists {
			return nil
		}
	}
	existing[key] = rec
	b, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ScanCatalog scans configured ModelRoots for checkpoints, diffusion models, and LoRAs in pure Go.
func ScanCatalog(cfg config.Config) CatalogSnapshot {
	metaFiles := append([]string{}, cfg.LoraMetaFiles...)
	metaFiles = append(metaFiles, config.UserLoraMetaPath())
	metaLookup := loadLoraMetaLookup(metaFiles)
	previewLookup := loadPreviewLookup(cfg.PreviewDir)

	models := make([]ModelEntry, 0, 64)
	loras := make([]LoraEntry, 0, 64)
	seenModels := map[string]bool{}
	seenLoras := map[string]bool{}

	for _, mr := range cfg.ModelRoots {
		rootPath := strings.TrimSpace(mr.Path)
		if rootPath == "" {
			continue
		}
		if _, err := os.Stat(rootPath); err != nil {
			continue
		}
		_ = filepath.WalkDir(rootPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".safetensors" && ext != ".gguf" && ext != ".sft" {
				return nil
			}
			rel, _ := filepath.Rel(rootPath, p)
			lowRel := strings.ToLower(filepath.ToSlash(rel))
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			sizeMB := float64(int((float64(fi.Size())/(1024*1024))*10)) / 10.0

			if strings.Contains(lowRel, "lora") {
				comfyName := stripLoraPrefix(rel)
				key := strings.ToLower(comfyName)
				if seenLoras[key] {
					return nil
				}
				seenLoras[key] = true
				arch, dim := inspectSafetensorsMeta(p, d.Name(), lowRel)
				entry := LoraEntry{
					Name:      strings.TrimSuffix(d.Name(), ext),
					Rel:       filepath.ToSlash(rel),
					ComfyName: comfyName,
					Path:      p,
					Root:      mr.Label,
					SizeMB:    sizeMB,
					Arch:      arch,
					Dim:       dim,
					Strength:  0.8,
				}
				if meta, ok := metaLookup[strings.ToLower(d.Name())]; ok {
					if meta.Arch != "" {
						entry.Arch = meta.Arch
					}
					if meta.Strength > 0 {
						entry.Strength = meta.Strength
					}
					if len(meta.Triggers) > 0 {
						entry.Triggers = meta.Triggers
					}
					if meta.Summary != "" {
						entry.Summary = meta.Summary
					}
					if meta.Preview != "" {
						entry.PreviewPath = meta.Preview
					}
				}
				if entry.PreviewPath == "" {
					stem := strings.ToLower(strings.TrimSuffix(d.Name(), ext))
					if prev, ok := previewLookup[stem]; ok {
						entry.PreviewPath = prev
					}
				}
				loras = append(loras, entry)
				return nil
			}

			kind := ""
			if strings.Contains(lowRel, "checkpoint") {
				kind = "checkpoint"
			} else if strings.Contains(lowRel, "diffusion") || strings.Contains(lowRel, "unet") {
				kind = "diffusion"
			} else {
				return nil
			}
			key := strings.ToLower(d.Name())
			if seenModels[key] {
				return nil
			}
			seenModels[key] = true
			models = append(models, ModelEntry{
				Name:   d.Name(),
				Rel:    filepath.ToSlash(rel),
				Path:   p,
				Root:   mr.Label,
				Kind:   kind,
				SizeMB: sizeMB,
			})
			return nil
		})
	}

	sort.Slice(models, func(i, j int) bool {
		return models[i].SizeMB > models[j].SizeMB
	})
	sort.Slice(loras, func(i, j int) bool {
		if (loras[i].PreviewPath != "") != (loras[j].PreviewPath != "") {
			return loras[i].PreviewPath != ""
		}
		if loras[i].Arch != loras[j].Arch {
			return loras[i].Arch < loras[j].Arch
		}
		return strings.ToLower(loras[i].Name) < strings.ToLower(loras[j].Name)
	})
	return CatalogSnapshot{Models: models, Loras: loras}
}

type loraMetaRecord struct {
	Arch     string
	Strength float64
	Triggers []string
	Summary  string
	Preview  string
}

func loadLoraMetaLookup(files []string) map[string]loraMetaRecord {
	out := map[string]loraMetaRecord{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var doc any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		parseRec := func(filename string, m map[string]any) {
			fn := strings.ToLower(filepath.Base(filename))
			if fn == "" {
				return
			}
			rec := loraMetaRecord{}
			if v, ok := m["arch"].(string); ok {
				rec.Arch = v
			}
			if rec.Arch == "" {
				if v, ok := m["base_model"].(string); ok {
					rec.Arch = v
				}
			}
			for _, sk := range []string{"recommended_strength", "recommended_weight", "strength", "weight"} {
				if fl, ok := m[sk].(float64); ok && fl > 0 {
					rec.Strength = fl
					break
				}
			}
			for _, dk := range []string{"summary", "description", "style", "notes"} {
				if s, ok := m[dk].(string); ok && s != "" {
					rec.Summary = s
					break
				}
			}
			if pv, ok := m["preview"].(string); ok && pv != "" {
				rec.Preview = pv
			}
			switch tv := m["triggers"].(type) {
			case []any:
				for _, x := range tv {
					if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
						rec.Triggers = append(rec.Triggers, s)
					}
				}
			case string:
				if strings.TrimSpace(tv) != "" {
					rec.Triggers = []string{strings.TrimSpace(tv)}
				}
			}
			if len(rec.Triggers) == 0 {
				if tw, ok := m["trigger_words"].(string); ok && strings.TrimSpace(tw) != "" {
					rec.Triggers = []string{strings.TrimSpace(tw)}
				}
			}
			out[fn] = rec
		}

		switch root := doc.(type) {
		case map[string]any:
			if arr, ok := root["loras"].([]any); ok {
				for _, item := range arr {
					if m, ok := item.(map[string]any); ok {
						fn, _ := m["file"].(string)
						if fn == "" {
							fn, _ = m["filename"].(string)
						}
						parseRec(fn, m)
					}
				}
			} else {
				for k, v := range root {
					if m, ok := v.(map[string]any); ok {
						parseRec(k, m)
					}
				}
			}
		case []any:
			for _, item := range root {
				if m, ok := item.(map[string]any); ok {
					fn, _ := m["file"].(string)
					if fn == "" {
						fn, _ = m["filename"].(string)
					}
					parseRec(fn, m)
				}
			}
		}
	}
	return out
}

func loadPreviewLookup(previewDir string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(previewDir) == "" {
		return out
	}
	entries, err := os.ReadDir(previewDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(e.Name(), ext))
		out[stem] = filepath.Join(previewDir, e.Name())
	}
	return out
}

func stripLoraPrefix(rel string) string {
	slash := filepath.ToSlash(rel)
	low := strings.ToLower(slash)
	if idx := strings.Index(low, "loras/"); idx >= 0 {
		return filepath.FromSlash(slash[idx+len("loras/"):])
	}
	return rel
}

func inspectSafetensorsMeta(path, name, lowRel string) (string, string) {
	stMetaMu.RLock()
	if cached, ok := stMetaCache[path]; ok {
		stMetaMu.RUnlock()
		return cached[0], cached[1]
	}
	stMetaMu.RUnlock()

	arch := inferArchFromName(name, lowRel)
	dim := ""
	if strings.HasSuffix(strings.ToLower(path), ".safetensors") {
		if f, err := os.Open(path); err == nil {
			var lenBuf [8]byte
			if _, err := io.ReadFull(f, lenBuf[:]); err == nil {
				hdrLen := binary.LittleEndian.Uint64(lenBuf[:])
				if hdrLen > 2 && hdrLen < 4*1024*1024 {
					hdrBytes := make([]byte, hdrLen)
					if _, err := io.ReadFull(f, hdrBytes); err == nil {
						var hdr map[string]any
						if json.Unmarshal(hdrBytes, &hdr) == nil {
							if meta, ok := hdr["__metadata__"].(map[string]any); ok {
								if d, ok := meta["ss_network_dim"].(string); ok {
									dim = d
								}
								if bm, ok := meta["ss_base_model_version"].(string); ok && arch == "Other" {
									arch = normalizeArch(bm)
								}
							}
						}
					}
				}
			}
			_ = f.Close()
		}
	}

	stMetaMu.Lock()
	stMetaCache[path] = [2]string{arch, dim}
	stMetaMu.Unlock()
	return arch, dim
}

func inferArchFromName(name, lowRel string) string {
	s := strings.ToLower(name + " " + lowRel)
	switch {
	case strings.Contains(s, "krea"):
		return "Krea2"
	case strings.Contains(s, "anima"):
		return "Anima"
	case strings.Contains(s, "moss"):
		return "MOSS"
	case strings.Contains(s, "flux"):
		return "FLUX"
	case strings.Contains(s, "z_image") || strings.Contains(s, "z-image") || strings.Contains(s, "zimage"):
		return "Z-Image"
	case strings.Contains(s, "noob") || strings.Contains(s, "illustrious") || strings.Contains(s, "ilxl"):
		return "NoobAI / ILXL"
	case strings.Contains(s, "sdxl") || strings.Contains(s, "xl"):
		return "SDXL"
	case strings.Contains(s, "wan") || strings.Contains(s, "ltx") || strings.Contains(s, "minimax"):
		return "Video"
	default:
		return "Other"
	}
}

func normalizeArch(raw string) string {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "sdxl"):
		return "SDXL"
	case strings.Contains(s, "flux"):
		return "FLUX"
	default:
		return "Other"
	}
}

// ScanGallery scans configured GalleryRoots and returns items newest first.
func ScanGallery(cfg config.Config, rootFilter, kindFilter string, limit int, favorites map[string]bool) []GalleryItem {
	if limit <= 0 {
		limit = 200
	}
	seen := map[string]bool{}
	items := make([]GalleryItem, 0, 128)

	for _, gr := range cfg.GalleryRoots {
		if rootFilter != "" && rootFilter != "all" && gr.Label != rootFilter {
			continue
		}
		if strings.TrimSpace(gr.Path) == "" {
			continue
		}
		if _, err := os.Stat(gr.Path); err != nil {
			continue
		}
		_ = filepath.WalkDir(gr.Path, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			kind := ""
			switch ext {
			case ".png", ".jpg", ".jpeg", ".webp":
				kind = "image"
			case ".mp4", ".webm", ".mov", ".mkv", ".gif":
				kind = "video"
			case ".wav", ".mp3", ".flac", ".ogg", ".m4a":
				kind = "audio"
			default:
				return nil
			}
			if kindFilter != "" && kindFilter != "all" && kind != kindFilter {
				return nil
			}
			low := strings.ToLower(filepath.Clean(p))
			if seen[low] {
				return nil
			}
			seen[low] = true
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			item := GalleryItem{
				Name:    d.Name(),
				Path:    p,
				Root:    gr.Label,
				Kind:    kind,
				SizeKB:  float64(int((float64(fi.Size())/1024.0)*10)) / 10.0,
				MTime:   fi.ModTime().Unix(),
				Starred: favorites[low],
			}
			if kind == "image" {
				if w, h, ok := ReadImageDimsFast(p, item.MTime, fi.Size()); ok {
					item.Width = w
					item.Height = h
					item.Resolution = fmt.Sprintf("%d×%d", w, h)
				}
			}
			items = append(items, item)
			return nil
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].MTime > items[j].MTime
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

// ReadImageDimsFast parses PNG/JPEG/WebP dimensions from the first 64KB without decoding pixels.
func ReadImageDimsFast(path string, mtime int64, size int64) (int, int, bool) {
	key := fmt.Sprintf("%s|%d|%d", strings.ToLower(path), mtime, size)
	imgDimMu.RLock()
	if d, ok := imgDimCache[key]; ok {
		imgDimMu.RUnlock()
		return d[0], d[1], d[0] > 0 && d[1] > 0
	}
	imgDimMu.RUnlock()

	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	var buf [65536]byte
	n, _ := f.Read(buf[:])
	if n < 24 {
		return 0, 0, false
	}
	head := buf[:n]
	var w, h int

	if bytes.Equal(head[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) && string(head[12:16]) == "IHDR" {
		w = int(binary.BigEndian.Uint32(head[16:20]))
		h = int(binary.BigEndian.Uint32(head[20:24]))
	} else if string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		chunk := string(head[12:16])
		if chunk == "VP8X" && n >= 30 {
			w = 1 + int(head[24]) + (int(head[25]) << 8) + (int(head[26]) << 16)
			h = 1 + int(head[27]) + (int(head[28]) << 8) + (int(head[29]) << 16)
		} else if chunk == "VP8 " && n >= 30 {
			w = int(binary.LittleEndian.Uint16(head[26:28])) & 0x3FFF
			h = int(binary.LittleEndian.Uint16(head[28:30])) & 0x3FFF
		} else if chunk == "VP8L" && n >= 25 {
			b0, b1, b2, b3 := int(head[21]), int(head[22]), int(head[23]), int(head[24])
			w = 1 + (((b1 & 0x3F) << 8) | b0)
			h = 1 + (((b3 & 0x0F) << 10) | (b2 << 2) | ((b1 & 0xC0) >> 6))
		}
	} else if head[0] == 0xFF && head[1] == 0xD8 {
		i := 2
		for i+9 < n {
			if head[i] != 0xFF {
				i++
				continue
			}
			for i < n && head[i] == 0xFF {
				i++
			}
			if i >= n {
				break
			}
			marker := head[i]
			i++
			if marker == 0xD8 || marker == 0xD9 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
				continue
			}
			if i+2 > n {
				break
			}
			segLen := int(binary.BigEndian.Uint16(head[i : i+2]))
			if segLen < 2 {
				break
			}
			if (marker >= 0xC0 && marker <= 0xC3) || (marker >= 0xC5 && marker <= 0xC7) || (marker >= 0xC9 && marker <= 0xCB) {
				if i+7 <= n {
					h = int(binary.BigEndian.Uint16(head[i+3 : i+5]))
					w = int(binary.BigEndian.Uint16(head[i+5 : i+7]))
				}
				break
			}
			i += segLen
		}
	}

	imgDimMu.Lock()
	imgDimCache[key] = [2]int{w, h}
	imgDimMu.Unlock()
	return w, h, w > 0 && h > 0
}

// ParsePNGMetadata reads ComfyUI prompt / A1111 parameters text chunks in pure Go.
func ParsePNGMetadata(filePath string) PNGMetaInfo {
	info := PNGMetaInfo{Found: false, Seed: -1, Loras: []string{}}
	f, err := os.Open(filePath)
	if err != nil {
		return info
	}
	defer f.Close()

	sig := make([]byte, 8)
	if _, err := io.ReadFull(f, sig); err != nil || !bytes.Equal(sig, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return info
	}
	chunks := map[string]string{}
	for {
		var hdr [8]byte
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			break
		}
		length := binary.BigEndian.Uint32(hdr[0:4])
		ctype := string(hdr[4:8])
		if ctype == "IHDR" && length >= 8 {
			data := make([]byte, length)
			if _, err := io.ReadFull(f, data); err != nil {
				break
			}
			info.Width = int(binary.BigEndian.Uint32(data[0:4]))
			info.Height = int(binary.BigEndian.Uint32(data[4:8]))
			_, _ = f.Seek(4, io.SeekCurrent)
			continue
		}
		if ctype == "tEXt" || ctype == "iTXt" || ctype == "zTXt" {
			if length > 8*1024*1024 {
				_, _ = f.Seek(int64(length)+4, io.SeekCurrent)
				continue
			}
			data := make([]byte, length)
			if _, err := io.ReadFull(f, data); err != nil {
				break
			}
			_, _ = f.Seek(4, io.SeekCurrent)
			nul := bytes.IndexByte(data, 0)
			if nul <= 0 {
				continue
			}
			key := string(data[:nul])
			rest := data[nul+1:]
			switch ctype {
			case "tEXt":
				chunks[key] = string(rest)
			case "zTXt":
				if len(rest) > 1 && rest[0] == 0 {
					if zr, err := zlib.NewReader(bytes.NewReader(rest[1:])); err == nil {
						if dec, err := io.ReadAll(zr); err == nil {
							chunks[key] = string(dec)
						}
						_ = zr.Close()
					}
				}
			case "iTXt":
				if len(rest) >= 4 {
					compFlag := rest[0]
					p := rest[2:]
					if idx1 := bytes.IndexByte(p, 0); idx1 >= 0 {
						p = p[idx1+1:]
						if idx2 := bytes.IndexByte(p, 0); idx2 >= 0 {
							p = p[idx2+1:]
							if compFlag == 1 {
								if zr, err := zlib.NewReader(bytes.NewReader(p)); err == nil {
									if dec, err := io.ReadAll(zr); err == nil {
										chunks[key] = string(dec)
									}
									_ = zr.Close()
								}
							} else {
								chunks[key] = string(p)
							}
						}
					}
				}
			}
			continue
		}
		if ctype == "IEND" {
			break
		}
		if _, err := f.Seek(int64(length)+4, io.SeekCurrent); err != nil {
			break
		}
	}

	if rawPrompt, ok := chunks["prompt"]; ok && strings.TrimSpace(rawPrompt) != "" {
		var graph map[string]map[string]any
		if json.Unmarshal([]byte(rawPrompt), &graph) == nil {
			extractComfyGraphMeta(graph, &info)
			info.Found = true
			return info
		}
	}
	if params, ok := chunks["parameters"]; ok && strings.TrimSpace(params) != "" {
		info.Found = true
		info.Prompt = params
		info.RawSummary = params
	}
	return info
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case int:
		return int64(x), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil
	}
	return 0, false
}

func extractComfyGraphMeta(graph map[string]map[string]any, info *PNGMetaInfo) {
	var posTexts, negTexts []string
	posIDs := map[string]bool{}
	negIDs := map[string]bool{}

	for _, node := range graph {
		ct, _ := node["class_type"].(string)
		inp, _ := node["inputs"].(map[string]any)
		if inp == nil {
			continue
		}
		switch ct {
		case "KSampler", "KSamplerAdvanced":
			if v, ok := asInt64(inp["seed"]); ok && info.Seed < 0 {
				info.Seed = v
			}
			if v, ok := asInt64(inp["steps"]); ok && info.Steps == 0 {
				info.Steps = int(v)
			}
			if v, ok := asFloat(inp["cfg"]); ok && info.Cfg == 0 {
				info.Cfg = v
			}
			if s, ok := inp["sampler_name"].(string); ok && info.Sampler == "" {
				info.Sampler = s
			}
			if s, ok := inp["scheduler"].(string); ok && info.Scheduler == "" {
				info.Scheduler = s
			}
			if arr, ok := inp["positive"].([]any); ok && len(arr) > 0 {
				if id, ok := arr[0].(string); ok {
					posIDs[id] = true
				}
			}
			if arr, ok := inp["negative"].([]any); ok && len(arr) > 0 {
				if id, ok := arr[0].(string); ok {
					negIDs[id] = true
				}
			}
		case "RandomNoise":
			if v, ok := asInt64(inp["noise_seed"]); ok && info.Seed < 0 {
				info.Seed = v
			}
		case "BasicScheduler":
			if v, ok := asInt64(inp["steps"]); ok && info.Steps == 0 {
				info.Steps = int(v)
			}
		case "CheckpointLoaderSimple":
			if s, ok := inp["ckpt_name"].(string); ok && info.Model == "" {
				info.Model = s
			}
		case "UNETLoader", "UnetLoaderGGUF":
			if s, ok := inp["unet_name"].(string); ok && info.Model == "" {
				info.Model = s
			}
		case "LoraLoaderModelOnly", "LoraLoader":
			if s, ok := inp["lora_name"].(string); ok && s != "" {
				st := 1.0
				if v, ok := asFloat(inp["strength_model"]); ok {
					st = v
				}
				info.Loras = append(info.Loras, fmt.Sprintf("%s:%.2f", s, st))
			}
		}
	}

	for nid, node := range graph {
		ct, _ := node["class_type"].(string)
		inp, _ := node["inputs"].(map[string]any)
		if inp == nil {
			continue
		}
		if ct == "CLIPTextEncode" || strings.Contains(ct, "TextEncode") {
			t, _ := inp["text"].(string)
			if t == "" {
				t, _ = inp["prompt"].(string)
			}
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			if negIDs[nid] && !posIDs[nid] {
				negTexts = append(negTexts, t)
			} else if posIDs[nid] {
				posTexts = append(posTexts, t)
			} else if strings.Contains(strings.ToLower(t), "worst quality") {
				negTexts = append(negTexts, t)
			} else {
				posTexts = append(posTexts, t)
			}
		}
	}
	if len(posTexts) > 0 {
		info.Prompt = posTexts[0]
	}
	if len(negTexts) > 0 {
		info.NegativePrompt = negTexts[0]
	}
	parts := []string{}
	if info.Model != "" {
		parts = append(parts, "Model: "+info.Model)
	}
	if info.Steps > 0 {
		parts = append(parts, fmt.Sprintf("Steps: %d", info.Steps))
	}
	if info.Seed >= 0 {
		parts = append(parts, fmt.Sprintf("Seed: %d", info.Seed))
	}
	info.RawSummary = strings.Join(parts, " · ")
}
