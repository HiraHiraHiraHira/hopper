---
name: hopper
description: Local-first creative studio & agent-native workflow queue for ComfyUI and pluggable local runners. Use when generating or editing images/video/audio/3D via ComfyUI recipes or external local runners, pushing structured creative drafts to a human review inbox (LOA handoff), authoring/registering ComfyUI workflow schemas, managing single-GPU VRAM locks, or organizing storyboard project assets and lineage.
---

# Hopper Agent Skill

Hopper separates **workflow execution** (ComfyUI + pluggable external CLI runners) from **human creative curation** via three equal surfaces backed by one pure-Go engine with cross-process single-GPU locking (`Local\HopperGPUExecutionMutex`):

1. **CLI (`hopper`)** — headless, scriptable, `--json` ready
2. **Native MCP stdio (`hopper mcp`)** — 15 structured tools for AI agents
3. **Desktop Studio (`Hopper`)** — calm visual workbench ([`DESIGN.md`](../../DESIGN.md)), darkroom lightbox, drag-and-drop asset preflight/import, native context menus, live `/object_info` dropdowns, Inbox, and Storyboard Lineage Board

## When to Push a Draft vs. Run Directly (LOA Boundary)

- **Push to Inbox (`hopper draft push` / `hopper_push_draft`)** when:
  - Exploring art direction, visual concepts, or LoRA recipes where the human should visually inspect parameters before spending GPU time.
  - Proposing a new ComfyUI workflow (`--propose` / `require_approval: true`) for human adoption.
- **Run directly (`hopper run` / `hopper_run_recipe` / `hopper_run_runner`)** when:
  - The user explicitly asked to generate, edit, upscale, synthesize audio, or generate 3D now, or approved a concrete shot list.
  - Always check `hopper status --json` (`hopper_status`) first to confirm VRAM headroom and ComfyUI reachability.
  - On 8 GB VRAM GPUs, pass `release_vram_after: true` (or call `hopper_release_vram` / `hopper vram release`) when handing the GPU back to another heavy engine (LLM / SeedVR2 / TTS / 3D).

## Core CLI Patterns

```bash
# 1. Inspect GPU VRAM, ComfyUI status, and pending Inbox count
hopper status --json

# 2. Discover declarative ComfyUI recipes & external runners
hopper recipes list --json
hopper recipes show krea2-turbo-int8
hopper runner list --json

# 3. Search installed LoRAs by architecture
hopper loras list --arch Krea2 --json

# 4. Push a Draft to the human's Hopper Inbox (LOA handoff)
hopper draft push \
  --recipe krea2-turbo-int8 \
  --title "Hero key visual — warm travertine lighting" \
  --project autumn-lookbook \
  --from agent:assistant \
  --note "3:4 editorial framing; tweak steps or LoRA stack before running." \
  --param prompt="minimalist editorial portrait, warm afternoon window shadow, 50mm lens" \
  --param width=1024 --param height=1280 --param steps=10 --json

# 5. Register a new ComfyUI API workflow (auto-infers schema.json if omitted)
hopper recipes register --workflow ./my_flow_api.json --id my-flow --name "My Custom Flow" --propose --json

# 6. Execute a ComfyUI recipe or external runner and record lineage into a Project storyboard
hopper run krea2-turbo-int8 --project autumn-lookbook --param prompt="..." --json
hopper runner run seedvr2-7b --project autumn-lookbook --source-asset ast_xxx --param input="C:\path\to\still.png" --json

# 7. Safely release VRAM after heavy runs (waits for active Hopper GPU lock)
hopper vram release --json

# 8. Fingerprint & preflight any local model / LoRA / workflow before importing
hopper inspect "C:\path\to\model.safetensors" --json
hopper import "C:\path\to\model.safetensors" --json
```

## MCP Tools (`hopper mcp` — 15 tools)

- Discovery & Telemetry: `hopper_status`, `hopper_list_recipes`, `hopper_get_recipe`, `hopper_list_loras`
- Asset Ingestion & Preflight: `hopper_inspect_asset`, `hopper_import_asset`
- Human–Agent Handoff (LOA): `hopper_push_draft`, `hopper_list_inbox`, `hopper_register_recipe`
- Execution & VRAM Control: `hopper_run_recipe` (supports `release_vram_after`), `hopper_run_runner`, `hopper_release_vram`
- Storyboard & Lineage: `hopper_list_projects`, `hopper_create_project`, `hopper_list_assets`

## MCP Configuration

Register `hopper mcp` in any MCP-compatible client (Claude Code, Codex, DeepSeek Harness, Hermes, OpenCode):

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

## File-First Workspace Layout (`~/.hopper/`, overridable via `HOPPER_HOME`)

- `config.json` — ComfyUI URL, model roots, gallery roots, services, external runners (never committed to Git)
- `recipes/<id>/` — `schema.json` + `workflow_api.json`
- `inbox/<id>.json` — pending/approved/completed human–agent handoff items
- `projects/<slug>/project.json` — storyboard assets and `source_asset_id` lineage chains
