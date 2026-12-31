---
name: hopper
description: Local-first creative studio & agent-native workflow queue for ComfyUI and pluggable local runners. Use when generating or editing images/video via ComfyUI recipes, pushing structured creative drafts to a human review inbox (LOA handoff), authoring/registering ComfyUI workflow schemas, or organizing storyboard project assets and lineage.
---

# Hopper Agent Skill

Hopper separates **workflow execution** (ComfyUI + optional external runners) from **human creative curation** via three equal surfaces backed by one pure-Go engine:

1. **CLI (`hopper`)** — headless, scriptable, `--json` ready
2. **Native MCP stdio (`hopper mcp`)** — 11 structured tools for AI agents
3. **Desktop Studio (`Hopper`)** — calm visual workbench, Inbox, and Storyboard Lineage Board

## When to Push a Draft vs. Run Directly (LOA Boundary)

- **Push to Inbox (`hopper draft push` / `hopper_push_draft`)** when:
  - Exploring art direction, visual concepts, or LoRA recipes where the human should visually inspect parameters before spending GPU time.
  - Proposing a new ComfyUI workflow (`--propose` / `require_approval: true`) for human adoption.
- **Run directly (`hopper run` / `hopper_run_recipe`)** when:
  - The user explicitly asked to generate/edit/upscale now, or approved a concrete shot list.
  - Always check `hopper status --json` (`hopper_status`) first to confirm VRAM headroom and ComfyUI reachability.

## Core CLI Patterns

```bash
# 1. Inspect GPU VRAM, ComfyUI status, and pending Inbox count
hopper status --json

# 2. Discover declarative ComfyUI recipes & inspect typed fields
hopper recipes list --json
hopper recipes show krea2-turbo-int8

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

# 6. Execute directly and record lineage into a Project storyboard
hopper run krea2-turbo-int8 --project autumn-lookbook --param prompt="..." --json
```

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
