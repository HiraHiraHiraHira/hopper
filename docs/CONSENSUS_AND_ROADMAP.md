# Hopper Architectural Consensus & Roadmap

This document records the core product positioning, architectural boundaries, v1 completion baseline, and next-stage evolution plan for **Hopper**.

---

## 1. Product Positioning & Non-Negotiable Principles

Hopper is a **local-first creative studio and agent-native workflow queue** layered cleanly on top of standard ComfyUI and pluggable local CLI engines.

1. **ComfyUI Remains the Node Engine — Hopper Is the Creative Studio & Handoff Layer**
   - Hopper does not replace ComfyUI's graph runtime or re-implement diffusion nodes.
   - Instead, any ComfyUI `workflow_api.json` + declarative `schema.json` becomes a typed **Recipe** usable identically across Desktop Studio, headless CLI, and native MCP.
2. **Single Pure-Go Core, Three Equal Surfaces**
   - One pure-Go engine (`internal/*`) powers:
     - **Hopper Desktop** (MyGo + React native WebView app, 0 VRAM idle)
     - **Hopper CLI** (`hopper ... --json`, headless and scriptable)
     - **Hopper MCP** (`hopper mcp`, zero-dependency JSON-RPC 2.0 stdio server, 13 tools)
   - Closing the desktop app never blocks CLI or MCP execution.
3. **Human–Agent LOA Handoff Boundary (Inbox)**
   - AI agents draft creative concepts, prompt variations, and workflow proposals into `~/.hopper/inbox/*.json` (`hopper draft push` / `hopper_push_draft` / `hopper_register_recipe(require_approval: true)`).
   - Humans visually inspect, adjust parameters, and approve individually or in batch into the single-GPU FIFO queue.
4. **File-First Storyboard & Lineage Board**
   - Projects live as transparent JSON files (`~/.hopper/projects/<slug>/project.json`).
   - Every asset records its `recipe_id` / runner ID, resolved parameters, seed, creator, stage (`reference → draft → selected → final`), and `source_asset_id` parent link — even across different engines (e.g. ComfyUI render → external SeedVR2 upscale → video/audio).
5. **Single-GPU VRAM Discipline & Zero Repository Hardcoding**
   - All execution paths (Desktop, CLI, MCP) share a cross-process GPU execution mutex (`Local\HopperGPUExecutionMutex`) so concurrent runs never collide on constrained single-GPU VRAM (e.g. 8 GB).
   - Zero machine paths, usernames, or hardcoded recipe/runner IDs exist in repository code (`src/`, `cmd/`, `internal/`). All environment configuration lives outside Git in `~/.hopper/config.json`.

---

## 2. v0.1.x Completed Baseline (v1 Consensus — 100% Shipped)

| Pillar | Status | Key Capabilities |
| :--- | :--- | :--- |
| **Dynamic Workflow Engine** | Done | Declarative `schema.json + workflow_api.json`, auto-schema inference, 3-LoRA chain injection, 1-click Variant saving, capability-based UI routing (`recipeMatch.ts`, zero hardcoded IDs) |
| **LOA Handoff Inbox** | Done | File-first drafts & workflow proposals, parameter inspector, single & batch approve/dismiss into FIFO GPU queue |
| **Project Storyboard & Lightbox** | Done | Multi-stage organization, cross-engine `source_asset_id` lineage trail, 1:1 pixel zoom, before/after comparison slider, pure-Go PNG metadata extraction, 1-click parameter reproduction |
| **ComfyUI Native HTTP/WS Client** | Done | Zero-dependency RFC 6455 WebSocket live step & preview streaming, instant interrupt, heterogeneous `/history` `json.RawMessage` parsing (images, SaveVideo/VHS, SaveAudio), heavy-model timeouts |
| **Pluggable External Runners** | Done | Safe argv template substitution (`{{key}}`, `{{output}}`), automatic VRAM handoff, image/video/audio pickers, audio player & 3D mesh stage support |
| **Setup & Discovery** | Done | `hopper init` + Settings 1-click auto-discovery (probes ComfyUI ports, standard install paths, `extra_model_paths.yaml`, local LLM endpoints) + full visual editors for `services` and `runners` |
| **Agent Ecosystem & Release Engineering** | Done | 13 native MCP tools, portable `skills/hopper/SKILL.md`, Windows CI (`go test` + CLI + MyGo desktop build) & automated `v*` GitHub Releases (NSIS installer, portable ZIP, CLI ZIP, `SHA256SUMS.txt`) |

---

## 3. Explicit v1 Scope Guardrails (Intentionally Deferred)

To keep v1 focused, fast, and maintainable, the following were deliberately excluded from v0.1.x:
- In-app canvas mask / brush inpainting editor
- External asset ingestion pipelines (e.g. `harvest` reference intake)
- Automated LoRA training runner presets
- SQLite WAL search index (plain `project.json` stays simpler and fully inspectable until project scale reaches 1,000+ assets)
- Full macOS / Linux native OS wrappers beyond build-tag separation (`lock_other.go`)

---

## 4. Next-Stage Roadmap

### Track A — UI/UX Polish & Taste Co-Evolution (Paired with `haystack`)
Rather than drafting abstract UI rules upfront, refine Hopper's visual craft and ergonomics in real creative sessions and distill durable UI/UX preferences through `haystack` (dogfooding + double-loop learning):
- Aspect-ratio quick presets (`3:4`, `16:9`, `1:1`, `9:16`) alongside manual width/height inputs
- Keyboard shortcuts (submit `Ctrl+Enter`, lightbox navigation `←/→`, quick compare toggle)
- Progressive visual breathing-room and hierarchy audits across Studio, Inbox, Projects, and Settings

### Track B — Broader Open-Source Portability (v0.2)
- Query ComfyUI `/object_info` dynamically to populate available checkpoints, UNETs, VAEs, and LoRAs in recipe forms so new users never hit missing-filename errors
- Split Windows-specific OS glue (`explorer.exe`, `cmd.exe`, `Windows.Forms`, `taskkill`) into `*_windows.go` / `*_darwin.go` / `*_linux.go` for cross-platform builds
- Optional SQLite WAL index sidecar for instant search across large multi-thousand-asset galleries

### Track C — Flagship Creative Studio Differentiators (v0.3+)
- **Canvas Mask & Inpainting Editor**: native brush/erase mask drawing feeding ComfyUI inpaint recipes
- **Storyboard → Timeline Export Bridge**: 1-click export of selected `final` stills, videos, voiceovers, and music tracks to video-editor project drafts (e.g. via MCP)
- **Batch Parameter / LoRA Weight Matrix (XYZ Grid)**: run controlled sweeps across LoRA weights or prompts directly into a Project board for side-by-side selection
- **`harvest` & LoRA Training Runners**: pluggable reference-collection intake and local LoRA fine-tuning jobs under the same single-GPU lock
