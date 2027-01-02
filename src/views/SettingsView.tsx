import React, { useEffect, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  Copy,
  FolderOpen,
  Plus,
  Radar,
  Save,
  Trash2,
} from "lucide-react";
import {
  HopperService,
  type Config,
  type DiscoveryResult,
  type RunnerField,
  type RunnerSpec,
  type ServiceSpec,
} from "../mygo";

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
  const [detecting, setDetecting] = useState(false);
  const [discoveryNotes, setDiscoveryNotes] = useState<string[]>([]);
  const [expandedService, setExpandedService] = useState<number | null>(null);
  const [expandedRunner, setExpandedRunner] = useState<number | null>(null);
  const [runnerFieldsText, setRunnerFieldsText] = useState<Record<number, string>>({});
  const [runnerFieldsError, setRunnerFieldsError] = useState<Record<number, string>>({});

  useEffect(() => {
    setDraft(config);
    if (config?.runners) {
      const nextMap: Record<number, string> = {};
      config.runners.forEach((rn, i) => {
        nextMap[i] = JSON.stringify(rn.fields || [], null, 2);
      });
      setRunnerFieldsText(nextMap);
      setRunnerFieldsError({});
    }
  }, [config]);

  if (!draft) {
    return <div className="empty-state">加载配置中...</div>;
  }

  const isDirty = Boolean(config && JSON.stringify(draft) !== JSON.stringify(config));
  const hasJsonError = Object.values(runnerFieldsError).some(Boolean);

  const handleSave = async () => {
    const errEntries = Object.entries(runnerFieldsError).filter(([, msg]) => Boolean(msg));
    if (errEntries.length > 0) {
      onNotify(`保存前请先修正外部引擎字段 JSON 格式错误：${errEntries[0][1]}`);
      return;
    }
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

  const handleAutoDetect = async () => {
    setDetecting(true);
    try {
      const res: DiscoveryResult = await HopperService.autoDetectEnvironment();
      setDiscoveryNotes(res.notes || []);
      let added = 0;

      const nextModels = [...(draft.model_roots || [])];
      const modelSet = new Set(nextModels.map((m) => m.path.trim().toLowerCase()));
      for (const mr of res.model_roots || []) {
        const key = mr.path.trim().toLowerCase();
        if (key && !modelSet.has(key)) {
          modelSet.add(key);
          nextModels.push(mr);
          added++;
        }
      }

      const nextGalleries = [...(draft.gallery_roots || [])];
      const galSet = new Set(nextGalleries.map((g) => g.path.trim().toLowerCase()));
      for (const gr of res.gallery_roots || []) {
        const key = gr.path.trim().toLowerCase();
        if (key && !galSet.has(key)) {
          galSet.add(key);
          nextGalleries.push(gr);
          added++;
        }
      }

      const nextEndpoints = [...(draft.polish_endpoints || [])];
      const epSet = new Set(nextEndpoints.map((e) => e.trim().replace(/\/+$/, "").toLowerCase()));
      for (const ep of res.polish_endpoints || []) {
        const key = ep.trim().replace(/\/+$/, "").toLowerCase();
        if (key && !epSet.has(key)) {
          epSet.add(key);
          nextEndpoints.push(ep);
          added++;
        }
      }

      setDraft({
        ...draft,
        comfy_url: res.comfy_online && res.comfy_url ? res.comfy_url : draft.comfy_url,
        model_roots: nextModels,
        gallery_roots: nextGalleries,
        polish_endpoints: nextEndpoints,
      });

      onNotify(
        added > 0
          ? `探测完成：合并新增 ${added} 项路径/端点（点击「保存配置」生效）`
          : "探测完成：当前配置已包含所有检测到的本机路径"
      );
    } catch (e) {
      onNotify(String(e));
    } finally {
      setDetecting(false);
    }
  };

  const updateService = (idx: number, patch: Partial<ServiceSpec>) => {
    const next = [...(draft.services || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, services: next });
  };

  const updateRunner = (idx: number, patch: Partial<RunnerSpec>) => {
    const next = [...(draft.runners || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, runners: next });
  };

  const handleRunnerFieldsChange = (idx: number, raw: string) => {
    setRunnerFieldsText((prev) => ({ ...prev, [idx]: raw }));
    try {
      const parsed = JSON.parse(raw || "[]");
      if (!Array.isArray(parsed)) {
        setRunnerFieldsError((prev) => ({ ...prev, [idx]: "fields 必须是 JSON 数组" }));
        return;
      }
      setRunnerFieldsError((prev) => ({ ...prev, [idx]: "" }));
      updateRunner(idx, { fields: parsed as RunnerField[] });
    } catch (err) {
      setRunnerFieldsError((prev) => ({
        ...prev,
        [idx]: err instanceof Error ? err.message : "JSON 语法错误",
      }));
    }
  };

  return (
    <div style={{ maxWidth: 860, display: "flex", flexDirection: "column", gap: 24 }}>
      {/* Header */}
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
        <div>
          <div className="section-title">本机环境配置（零硬编码，不进入 Git）</div>
          <div className="caption code-text muted" style={{ marginTop: 2 }}>
            {configPath}
          </div>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <button className="btn sm" disabled={detecting} onClick={handleAutoDetect}>
            <Radar size={13} />
            {detecting ? "探测中..." : "自动探测环境"}
          </button>
          <button
            className="btn sm"
            onClick={() => HopperService.revealInExplorer(configPath)}
          >
            <FolderOpen size={13} />
            打开文件位置
          </button>
          <button
            className="btn primary sm"
            disabled={saving || !isDirty || hasJsonError}
            onClick={handleSave}
          >
            <Save size={13} />
            {saving ? "保存中..." : isDirty ? "保存配置" : "已是最新"}
          </button>
        </div>
      </div>

      {discoveryNotes.length > 0 && (
        <div className="panel panel-pad" style={{ background: "var(--bg-subtle)", display: "flex", flexDirection: "column", gap: 4 }}>
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
            <span className="field-label" style={{ margin: 0 }}>自动探测结果</span>
            <button className="btn ghost sm" onClick={() => setDiscoveryNotes([])}>
              收起
            </button>
          </div>
          {discoveryNotes.map((note, i) => (
            <div key={i} className="caption" style={{ color: "var(--text-primary)" }}>
              · {note}
            </div>
          ))}
        </div>
      )}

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
        <div>
          <div className="field-label">默认导入接收目录</div>
          <select
            className="select code-text"
            value={draft.import_root || ""}
            onChange={(e) => setDraft({ ...draft, import_root: e.target.value })}
          >
            <option value="">自动（使用首个有效模型目录）</option>
            {(draft.model_roots || [])
              .filter((mr) => mr.path.trim() !== "")
              .map((mr) => (
                <option key={mr.path} value={mr.path}>
                  {mr.label} — {mr.path}
                </option>
              ))}
          </select>
          <div className="caption muted" style={{ marginTop: 4 }}>
            拖入新底模、扩散模型或 LoRA 时默认归入此根目录下的标准分类子目录，导入确认前可随时更改。
          </div>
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

      {/* Local Services Management */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <div>
            <div className="section-title">本地 AI 服务调度表（{(draft.services || []).length}）</div>
            <div className="caption muted">管理「算力与引擎」页可一键启停、受单卡显存互斥保护的本地服务。</div>
          </div>
          <button
            className="btn sm"
            onClick={() => {
              const nextIdx = (draft.services || []).length;
              setDraft({
                ...draft,
                services: [
                  ...(draft.services || []),
                  {
                    key: `service-${nextIdx + 1}`,
                    name: "新本地服务",
                    group: "visual",
                    category: "本地引擎",
                    vram_heavy: true,
                    port: 0,
                    url: "",
                    launch_cmd: [],
                    match_names: [],
                  },
                ],
              });
              setExpandedService(nextIdx);
            }}
          >
            <Plus size={12} />
            添加服务
          </button>
        </div>

        {(draft.services || []).length === 0 ? (
          <div className="caption muted">暂无自定义服务；点击「添加服务」可接入 ComfyUI、本地 LLM 或 WebUI 引擎。</div>
        ) : (
          <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            {(draft.services || []).map((svc, idx) => {
              const isOpen = expandedService === idx;
              return (
                <div key={`${svc.key}-${idx}`} className="panel" style={{ padding: "10px 12px", display: "flex", flexDirection: "column", gap: 10 }}>
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                    <button
                      type="button"
                      className="btn ghost sm"
                      style={{ flex: 1, justifyContent: "flex-start", paddingLeft: 4 }}
                      onClick={() => setExpandedService(isOpen ? null : idx)}
                    >
                      {isOpen ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                      <span style={{ fontWeight: 550 }}>{svc.name || svc.key}</span>
                      <span className="tag code-text">{svc.key}</span>
                      <span className="tag">{svc.group || "visual"}</span>
                      {svc.port ? <span className="caption num muted">:{svc.port}</span> : null}
                      {svc.vram_heavy && <span className="tag warn">重显存</span>}
                    </button>
                    <button
                      className="btn ghost icon-only"
                      title="删除此服务"
                      onClick={() => {
                        setDraft({
                          ...draft,
                          services: draft.services.filter((_, i) => i !== idx),
                        });
                        if (expandedService === idx) setExpandedService(null);
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>

                  {isOpen && (
                    <div className="form-stack" style={{ paddingTop: 6, borderTop: "1px solid var(--border-subtle)" }}>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">服务标识 (key)</div>
                          <input
                            className="input code-text"
                            value={svc.key}
                            onChange={(e) => updateService(idx, { key: e.target.value })}
                          />
                        </div>
                        <div>
                          <div className="field-label">显示名称</div>
                          <input
                            className="input"
                            value={svc.name}
                            onChange={(e) => updateService(idx, { name: e.target.value })}
                          />
                        </div>
                      </div>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">分组</div>
                          <select
                            className="select"
                            value={svc.group || "visual"}
                            onChange={(e) => updateService(idx, { group: e.target.value })}
                          >
                            <option value="visual">visual（图像 / 视频）</option>
                            <option value="llm">llm（本地大模型）</option>
                            <option value="audio3d">audio3d（语音 / 音乐 / 3D）</option>
                          </select>
                        </div>
                        <div>
                          <div className="field-label">说明标签</div>
                          <input
                            className="input"
                            value={svc.category || ""}
                            onChange={(e) => updateService(idx, { category: e.target.value })}
                          />
                        </div>
                      </div>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">监听端口 (0 表示桌面窗口)</div>
                          <input
                            type="number"
                            className="input num"
                            value={svc.port || 0}
                            onChange={(e) => updateService(idx, { port: parseInt(e.target.value, 10) || 0 })}
                          />
                        </div>
                        <div>
                          <div className="field-label">访问地址（可选）</div>
                          <input
                            className="input code-text"
                            placeholder="http://127.0.0.1:8188"
                            value={svc.url || ""}
                            onChange={(e) => updateService(idx, { url: e.target.value })}
                          />
                        </div>
                      </div>
                      <div>
                        <div className="field-label">启动命令（每行一个参数，避免 Shell 注入）</div>
                        <textarea
                          className="textarea code-text selectable"
                          style={{ minHeight: 74, fontSize: 12 }}
                          placeholder={"cmd.exe\n/c\nC:\\path\\to\\start.bat"}
                          value={(svc.launch_cmd || []).join("\n")}
                          onChange={(e) =>
                            updateService(idx, {
                              launch_cmd: e.target.value
                                .split(/\r?\n/)
                                .map((s) => s.trim())
                                .filter(Boolean),
                            })
                          }
                        />
                      </div>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">进程名匹配（逗号分隔，用于释放显存）</div>
                          <input
                            className="input code-text"
                            placeholder="App.exe"
                            value={(svc.match_names || []).join(", ")}
                            onChange={(e) =>
                              updateService(idx, {
                                match_names: e.target.value
                                  .split(",")
                                  .map((s) => s.trim())
                                  .filter(Boolean),
                              })
                            }
                          />
                        </div>
                        <label style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13, cursor: "pointer", paddingTop: 22 }}>
                          <input
                            type="checkbox"
                            checked={Boolean(svc.vram_heavy)}
                            onChange={(e) => updateService(idx, { vram_heavy: e.target.checked })}
                          />
                          重显存服务（启动时互斥释放其他重型引擎）
                        </label>
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Pluggable External CLI Runners */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <div>
            <div className="section-title">可插拔外部引擎 Runner（{(draft.runners || []).length}）</div>
            <div className="caption muted">接入 SeedVR2、TTS、3D 或 LoRA 训练脚本，自动在创作台、CLI 与 MCP 中生效。</div>
          </div>
          <button
            className="btn sm"
            onClick={() => {
              const nextIdx = (draft.runners || []).length;
              const newRunner: RunnerSpec = {
                id: `runner-${nextIdx + 1}`,
                name: "新外部引擎",
                category: "custom",
                description: "通过 {{field_key}} 与 {{output}} 注入参数。",
                command: ["python", "script.py", "--output", "{{output}}"],
                work_dir: "",
                vram_heavy: true,
                fields: [{ key: "input_image", label: "输入图片", type: "image", required: true }],
              };
              setDraft({
                ...draft,
                runners: [...(draft.runners || []), newRunner],
              });
              setRunnerFieldsText((prev) => ({
                ...prev,
                [nextIdx]: JSON.stringify(newRunner.fields, null, 2),
              }));
              setExpandedRunner(nextIdx);
            }}
          >
            <Plus size={12} />
            添加外部引擎
          </button>
        </div>

        {(draft.runners || []).length === 0 ? (
          <div className="caption muted">暂无外部引擎；点击「添加外部引擎」可将任意命令行脚本接入 Hopper 队列与 MCP。</div>
        ) : (
          <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            {(draft.runners || []).map((rn, idx) => {
              const isOpen = expandedRunner === idx;
              const fieldsErr = runnerFieldsError[idx];
              return (
                <div key={`${rn.id}-${idx}`} className="panel" style={{ padding: "10px 12px", display: "flex", flexDirection: "column", gap: 10 }}>
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                    <button
                      type="button"
                      className="btn ghost sm"
                      style={{ flex: 1, justifyContent: "flex-start", paddingLeft: 4 }}
                      onClick={() => setExpandedRunner(isOpen ? null : idx)}
                    >
                      {isOpen ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                      <span style={{ fontWeight: 550 }}>{rn.name || rn.id}</span>
                      <span className="tag code-text">{rn.id}</span>
                      <span className="tag">{rn.category || "custom"}</span>
                      <span className="caption num muted">{(rn.fields || []).length} 参数</span>
                      {rn.vram_heavy && <span className="tag warn">重显存</span>}
                    </button>
                    <button
                      className="btn ghost icon-only"
                      title="删除此 Runner"
                      onClick={() => {
                        const filtered = draft.runners.filter((_, i) => i !== idx);
                        setDraft({ ...draft, runners: filtered });
                        const rebuiltText: Record<number, string> = {};
                        filtered.forEach((item, i) => {
                          rebuiltText[i] = JSON.stringify(item.fields || [], null, 2);
                        });
                        setRunnerFieldsText(rebuiltText);
                        setRunnerFieldsError({});
                        if (expandedRunner === idx) setExpandedRunner(null);
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>

                  {isOpen && (
                    <div className="form-stack" style={{ paddingTop: 6, borderTop: "1px solid var(--border-subtle)" }}>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">Runner ID</div>
                          <input
                            className="input code-text"
                            value={rn.id}
                            onChange={(e) => updateRunner(idx, { id: e.target.value })}
                          />
                        </div>
                        <div>
                          <div className="field-label">显示名称</div>
                          <input
                            className="input"
                            value={rn.name}
                            onChange={(e) => updateRunner(idx, { name: e.target.value })}
                          />
                        </div>
                      </div>
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">分类</div>
                          <select
                            className="select"
                            value={rn.category || "custom"}
                            onChange={(e) => updateRunner(idx, { category: e.target.value })}
                          >
                            <option value="upscale">upscale（高清超分）</option>
                            <option value="audio">audio（语音 / 音频）</option>
                            <option value="3d">3d（三维网格）</option>
                            <option value="video">video（视频处理）</option>
                            <option value="edit">edit（图像编辑）</option>
                            <option value="train">train（LoRA 训练）</option>
                            <option value="custom">custom（自定义）</option>
                          </select>
                        </div>
                        <div>
                          <div className="field-label">工作目录 (work_dir)</div>
                          <input
                            className="input code-text"
                            value={rn.work_dir || ""}
                            onChange={(e) => updateRunner(idx, { work_dir: e.target.value })}
                          />
                        </div>
                      </div>
                      <div>
                        <div className="field-label">描述</div>
                        <input
                          className="input"
                          value={rn.description || ""}
                          onChange={(e) => updateRunner(idx, { description: e.target.value })}
                        />
                      </div>
                      <div>
                        <div className="field-label">执行命令（每行一个参数，支持 {"{{field_key}}"} 与 {"{{output}}"} 占位符）</div>
                        <textarea
                          className="textarea code-text selectable"
                          style={{ minHeight: 96, fontSize: 12 }}
                          value={(rn.command || []).join("\n")}
                          onChange={(e) =>
                            updateRunner(idx, {
                              command: e.target.value
                                .split(/\r?\n/)
                                .map((s) => s.trim())
                                .filter(Boolean),
                            })
                          }
                        />
                      </div>
                      <div>
                        <div className="field-label">
                          <span>参数字段定义 (fields JSON)</span>
                          {fieldsErr && <span style={{ color: "var(--danger-text)", fontSize: 11.5 }}>{fieldsErr}</span>}
                        </div>
                        <textarea
                          className="textarea code-text selectable"
                          style={{ minHeight: 112, fontSize: 12 }}
                          value={runnerFieldsText[idx] ?? JSON.stringify(rn.fields || [], null, 2)}
                          onChange={(e) => handleRunnerFieldsChange(idx, e.target.value)}
                        />
                      </div>
                      <label style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13, cursor: "pointer" }}>
                        <input
                          type="checkbox"
                          checked={Boolean(rn.vram_heavy)}
                          onChange={(e) => updateRunner(idx, { vram_heavy: e.target.checked })}
                        />
                        重显存引擎（运行前自动卸载 ComfyUI 并抢占跨进程 GPU 锁）
                      </label>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Agent MCP Quick Connect */}
      <div className="panel panel-pad form-stack">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <div>
            <div className="section-title">接入 AI Agent（原生 MCP Server · 15 工具）</div>
            <div className="caption muted">
              将以下配置加入 Claude Code / Codex / DeepSeek Harness / Hermes / OpenCode，即可向 Hopper 推送草稿、注册配方或直接驱动队列。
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
