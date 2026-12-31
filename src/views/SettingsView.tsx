import React, { useEffect, useState } from "react";
import { Copy, FolderOpen, Plus, Save, Trash2 } from "lucide-react";
import { HopperService, type Config } from "../mygo";

interface SettingsViewProps {
  config: Config | null;
  configPath: string;
  onSaved: (next: Config) => void;
  onNotify: (msg: string) => void;
}

const MCP_SNIPPET = `{
  "mcpServers": {
    "hopper": {
      "command": "hopper",
      "args": ["mcp"]
    }
  }
}`;

export const SettingsView: React.FC<SettingsViewProps> = ({
  config,
  configPath,
  onSaved,
  onNotify,
}) => {
  const [draft, setDraft] = useState<Config | null>(config);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setDraft(config);
  }, [config]);

  if (!draft) {
    return <div className="empty-state">加载配置中...</div>;
  }

  const handleSave = async () => {
    setSaving(true);
    try {
      const saved = await HopperService.saveConfig(draft);
      onSaved(saved);
      onNotify("已保存配置至 ~/.hopper/config.json");
    } catch (e) {
      onNotify(String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div style={{ maxWidth: 820, display: "flex", flexDirection: "column", gap: 24 }}>
      {/* Header */}
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
        <div>
          <div className="section-title">本机环境配置（零硬编码，不进入 Git）</div>
          <div className="caption code-text muted" style={{ marginTop: 2 }}>
            {configPath}
          </div>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <button
            className="btn sm"
            onClick={() => HopperService.revealInExplorer(configPath)}
          >
            <FolderOpen size={13} />
            打开文件位置
          </button>
          <button className="btn primary sm" disabled={saving} onClick={handleSave}>
            <Save size={13} />
            {saving ? "保存中..." : "保存配置"}
          </button>
        </div>
      </div>

      {/* Core ComfyUI & Workspace Paths */}
      <div className="panel panel-pad form-stack">
        <div className="section-title">ComfyUI 连接与工作目录</div>
        <div className="form-grid-2">
          <div>
            <div className="field-label">ComfyUI API 地址</div>
            <input
              className="input code-text"
              value={draft.comfy_url}
              onChange={(e) => setDraft({ ...draft, comfy_url: e.target.value })}
            />
          </div>
          <div>
            <div className="field-label">重型任务最低可用显存 (MiB)</div>
            <input
              type="number"
              className="input num"
              value={draft.min_free_vram_mib}
              onChange={(e) =>
                setDraft({ ...draft, min_free_vram_mib: parseInt(e.target.value, 10) || 4000 })
              }
            />
          </div>
        </div>
        <div className="form-grid-2">
          <div>
            <div className="field-label">默认输出目录</div>
            <input
              className="input code-text"
              value={draft.output_dir}
              onChange={(e) => setDraft({ ...draft, output_dir: e.target.value })}
            />
          </div>
          <div>
            <div className="field-label">LoRA 预览图目录</div>
            <input
              className="input code-text"
              value={draft.preview_dir}
              onChange={(e) => setDraft({ ...draft, preview_dir: e.target.value })}
            />
          </div>
        </div>
        <label style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13, cursor: "pointer" }}>
          <input
            type="checkbox"
            checked={draft.comfy_auto_start}
            onChange={(e) => setDraft({ ...draft, comfy_auto_start: e.target.checked })}
          />
          提交任务时若 ComfyUI 未启动，自动释放冲突显存并拉起服务
        </label>
      </div>

      {/* Model Roots */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <span className="section-title">模型与 LoRA 扫描目录</span>
          <button
            className="btn sm"
            onClick={() =>
              setDraft({
                ...draft,
                model_roots: [...(draft.model_roots || []), { label: "New Root", path: "" }],
              })
            }
          >
            <Plus size={12} />
            添加目录
          </button>
        </div>
        {(draft.model_roots || []).map((mr, idx) => (
          <div key={idx} style={{ display: "grid", gridTemplateColumns: "150px 1fr auto", gap: 8 }}>
            <input
              className="input"
              placeholder="标签"
              value={mr.label}
              onChange={(e) => {
                const next = [...draft.model_roots];
                next[idx] = { ...mr, label: e.target.value };
                setDraft({ ...draft, model_roots: next });
              }}
            />
            <input
              className="input code-text"
              placeholder="绝对路径..."
              value={mr.path}
              onChange={(e) => {
                const next = [...draft.model_roots];
                next[idx] = { ...mr, path: e.target.value };
                setDraft({ ...draft, model_roots: next });
              }}
            />
            <button
              className="btn ghost icon-only"
              onClick={() =>
                setDraft({
                  ...draft,
                  model_roots: draft.model_roots.filter((_, i) => i !== idx),
                })
              }
            >
              <Trash2 size={13} />
            </button>
          </div>
        ))}
      </div>

      {/* Gallery Roots */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <span className="section-title">作品画廊目录</span>
          <button
            className="btn sm"
            onClick={() =>
              setDraft({
                ...draft,
                gallery_roots: [...(draft.gallery_roots || []), { label: "Outputs", path: "" }],
              })
            }
          >
            <Plus size={12} />
            添加目录
          </button>
        </div>
        {(draft.gallery_roots || []).map((gr, idx) => (
          <div key={idx} style={{ display: "grid", gridTemplateColumns: "150px 1fr auto", gap: 8 }}>
            <input
              className="input"
              placeholder="名称"
              value={gr.label}
              onChange={(e) => {
                const next = [...draft.gallery_roots];
                next[idx] = { ...gr, label: e.target.value };
                setDraft({ ...draft, gallery_roots: next });
              }}
            />
            <input
              className="input code-text"
              placeholder="绝对路径..."
              value={gr.path}
              onChange={(e) => {
                const next = [...draft.gallery_roots];
                next[idx] = { ...gr, path: e.target.value };
                setDraft({ ...draft, gallery_roots: next });
              }}
            />
            <button
              className="btn ghost icon-only"
              onClick={() =>
                setDraft({
                  ...draft,
                  gallery_roots: draft.gallery_roots.filter((_, i) => i !== idx),
                })
              }
            >
              <Trash2 size={13} />
            </button>
          </div>
        ))}
      </div>

      {/* Agent MCP Quick Connect */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <div>
            <div className="section-title">接入 AI Agent（原生 MCP Server）</div>
            <div className="caption muted">
              将以下配置加入 Claude Code / Codex / DeepSeek Harness / Hermes，即可向 Hopper 推送草稿、注册配方或直接驱动队列。
            </div>
          </div>
          <button
            className="btn sm"
            onClick={() => {
              navigator.clipboard.writeText(MCP_SNIPPET).catch(() => {});
              onNotify("已复制 MCP 配置片段");
            }}
          >
            <Copy size={12} />
            复制配置
          </button>
        </div>
        <pre className="code-block">{MCP_SNIPPET}</pre>
      </div>
    </div>
  );
};
