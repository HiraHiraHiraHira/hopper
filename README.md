# hopper

**Local-first creative studio & agent-native workflow queue for ComfyUI and pluggable local runners.**

`hopper` sits on top of standard [ComfyUI](https://github.com/comfyanonymous/ComfyUI) without replacing its node graph. Instead of wiring 40 nodes every time you want to produce a shot — or hardcoding Python scripts per model — Hopper turns any ComfyUI `workflow_api.json` into a typed **Recipe** shared equally across a calm native desktop app, a headless CLI, and a built-in MCP server.

---

## Core Ideas

1. **Dynamic Workflow Schema Engine**  
   Drop a ComfyUI `workflow_api.json` + declarative `schema.json` into `~/.hopper/recipes/<id>/` (or drag-and-drop models, LoRAs, and workflows directly into the window for instant header fingerprinting and `/object_info` dependency preflight). The desktop Studio renders typed parameter forms with live ComfyUI model dropdowns, the CLI exposes identical `--param k=v` flags, and AI agents discover and invoke it over MCP — with dynamic multi-LoRA chain splicing and one-click Variant saving.

2. **Human–Agent Handoff Inbox (LOA Boundary)**  
   Agents can push structured creative **Drafts** or **Workflow Proposals** directly to `~/.hopper/inbox/` (`hopper draft push` or MCP `hopper_push_draft`). You inspect the parameters visually, tweak prompts or LoRA weights, and click **Run** (or **Adopt Recipe**) when ready. Closing the GUI never blocks headless CLI or MCP execution.

3. **Calm Desktop Workbench & Storyboard Lineage Board**  
   Built on a frozen visual contract ([`DESIGN.md`](DESIGN.md)), the native desktop app pairs an opaque darkroom lightbox (with automatic titlebar icon inversion and 1:1 comparison), asset drag-and-drop preflight/import, and native-feeling context menus with file-first projects (`~/.hopper/projects/<slug>/project.json`). Every generated output records its recipe ID, resolved parameters, seed, creator, and `source_asset_id` parent so you can trace lineage, compare 1:1 before/after, and reproduce any shot.

4. **Cross-Process Single-GPU VRAM Discipline & Zero Hardcoding**  
   One FIFO GPU queue backed by a cross-process Windows named mutex (`Local\HopperGPUExecutionMutex`) keeps Desktop, CLI, and MCP runs from colliding on a single GPU. It talks directly to ComfyUI's HTTP + WebSocket API (live step progress, preview frames, instant interrupt, mixed-type video/audio history parsing). All machine-specific paths — model directories, gallery folders, services, and optional external CLI runners (e.g. SeedVR2, TTS, 3D, LoRA trainers) — live outside Git in `~/.hopper/config.json`.

---

## Architecture & Roadmap

See [`docs/CONSENSUS_AND_ROADMAP.md`](docs/CONSENSUS_AND_ROADMAP.md) for the full architectural consensus, v0.1.4 baseline, and v0.2/v0.3 roadmap, and [`DESIGN.md`](DESIGN.md) for the frozen visual system.

```
~/.hopper/config.json   (machine-specific paths, never in Git)
        │
        ▼
┌────────────────────────────────────────────────────────┐
│  Hopper Pure-Go Core (internal/*)                      │
│  workflow schema · comfy WS/HTTP · inbox · projects    │
│  VRAM queue · safetensors/PNG scanner · external CLI   │
└───────┬───────────────────────┬────────────────────┬───┘
        │                       │                    │
        ▼                       ▼                    ▼
  Hopper Desktop         hopper CLI (--json)    hopper mcp
  (MyGo + React)         Headless & scriptable  Native JSON-RPC stdio
```

---

## Quick Start

### Prerequisites
- Go 1.24+
- [Bun](https://bun.sh/) (for building the desktop frontend)
- Running [ComfyUI](https://github.com/comfyanonymous/ComfyUI) instance (default `http://127.0.0.1:8188`)

### Build CLI + MCP Server + Desktop App
```powershell
# All-in-one Windows build (tests + hopper.exe + Hopper.exe + optional PATH setup)
.\scripts\build.ps1 -AddToUserPath
```

Or manually:
```bash
go test ./...
go build -o hopper.exe ./cmd/hopper
./hopper.exe init
./hopper.exe status
bun install
mygo build -skip-installer
```

### Run Recipes, Inspect/Import Assets & Manage VRAM
```bash
hopper inspect "C:\path\to\model.safetensors" --json
hopper import "C:\path\to\model.safetensors" --json
hopper run zimage-turbo-int8 --project lookbook-01 --param prompt="..." --json
hopper runner run seedvr2-7b --project lookbook-01 --source-asset ast_xxx --param input_image="still.png" --json
hopper vram release --json
```

### Connect an AI Agent
Install [`skills/hopper/SKILL.md`](skills/hopper/SKILL.md) and register `hopper mcp` (15 native JSON-RPC stdio tools) in your MCP client config:

```json
{
  "mcpServers": {
    "hopper": {
      "command": "hopper",
      "args": ["mcp"]
    }
  }
}
```

---

## CI & Release Pipeline

- **Continuous Integration (`.github/workflows/ci.yml`)**: Every push to `main` and every PR runs `go test -v -count=1 ./...`, frontend unit tests (`npm test`), compiles `hopper.exe`, builds the full MyGo Windows desktop app (`Hopper.exe`), runs a CLI smoke test, and uploads CI artifacts.
- **Automated Releases (`.github/workflows/release.yml`)**: Pushing any `v*` tag (or running `.\scripts\release.ps1 -Version 0.1.4`) builds version-stamped `hopper.exe`, `Hopper.exe`, the Windows NSIS installer (`hopper-setup-<ver>-amd64.exe`), portable desktop/CLI zip archives, and `SHA256SUMS.txt`, and publishes a GitHub Release automatically.

## License

MIT — see [LICENSE](LICENSE).
