import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  Copy,
  FileCode2,
  FolderPlus,
  HardDriveDownload,
  Sparkles,
  Upload,
  X,
} from "lucide-react";
import {
  HopperService,
  type Config,
  type ImportRequest,
  type ImportResult,
  type InspectReport,
} from "../mygo";
import { formatFileSize, kindLabel, statusLabel } from "../utils/assetDrop";

interface AssetImportModalProps {
  open: boolean;
  reports: InspectReport[];
  loading: boolean;
  config: Config | null;
  onClose: () => void;
  onPickMore: () => Promise<void>;
  onOpenManualWorkflow: () => void;
  onImported: () => Promise<void>;
  onUseInStudio: (recipeID: string, params?: Record<string, unknown>) => void;
  onNotify: (msg: string) => void;
}

interface ItemEditState {
  included: boolean;
  targetRoot: string;
  subdir: string;
  conflict: boolean;
  conflictPolicy: "abort" | "skip" | "overwrite";
  loraStrength: string;
  loraTriggers: string;
  loraSummary: string;
  workflowID: string;
  workflowName: string;
  result?: ImportResult;
  importing?: boolean;
}

function buildInitialEdits(reports: InspectReport[], config: Config | null): Record<string, ItemEditState> {
  const defaultRoot = config?.import_root || config?.model_roots?.[0]?.path || "";
  const out: Record<string, ItemEditState> = {};
  for (const r of reports) {
    const canImport =
      (r.kind === "workflow" && Boolean(r.workflow?.can_direct_import)) ||
      (r.kind !== "workflow" && r.kind !== "unknown" && Boolean(r.suggested_subdir));
    const stem = r.filename.replace(/\.json$/i, "");
    out[r.path] = {
      included: canImport && !r.already_in_roots,
      targetRoot: r.target_root || defaultRoot,
      subdir: r.suggested_subdir || "",
      conflict: Boolean(r.conflict),
      conflictPolicy: "abort",
      loraStrength: r.suggested_strength ? String(r.suggested_strength) : "0.8",
      loraTriggers: (r.suggested_triggers || []).join(", "),
      loraSummary: "",
      workflowID: r.workflow?.inferred_schema?.id || stem.toLowerCase().replace(/[^a-z0-9-]+/g, "-"),
      workflowName: r.workflow?.inferred_schema?.name || stem,
    };
  }
  return out;
}

function joinPreviewPath(root: string, subdir: string, filename: string): string {
  const usePosix = root.includes("/") && !root.includes("\\");
  const sep = usePosix ? "/" : "\\";
  const r = root.replace(/[\\/]+$/, "");
  const s = subdir.replace(/^[\\/]+|[\\/]+$/g, "").replace(/[\\/]/g, sep);
  if (!r) return s ? `${s}${sep}${filename}` : filename;
  if (!s) return `${r}${sep}${filename}`;
  return `${r}${sep}${s}${sep}${filename}`;
}

export const AssetImportModal: React.FC<AssetImportModalProps> = ({
  open,
  reports,
  loading,
  config,
  onClose,
  onPickMore,
  onOpenManualWorkflow,
  onImported,
  onUseInStudio,
  onNotify,
}) => {
  const [edits, setEdits] = useState<Record<string, ItemEditState>>({});
  const [trashSource, setTrashSource] = useState(false);
  const [runningAll, setRunningAll] = useState(false);
  const conflictReqSeqRef = useRef<Record<string, number>>({});

  useEffect(() => {
    if (!open) {
      setEdits({});
      return;
    }
    setEdits((prev) => {
      const next = buildInitialEdits(reports, config);
      for (const p of Object.keys(next)) {
        if (prev[p]) {
          next[p] = prev[p];
        }
      }
      return next;
    });
  }, [open, reports, config]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !runningAll) {
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, runningAll, onClose]);

  const modelRoots = config?.model_roots || [];

  const actionableReports = useMemo(() => {
    return reports.filter((r) => {
      const ed = edits[r.path];
      if (!ed || !ed.included || ed.result?.ok) return false;
      if (r.kind === "workflow") return Boolean(r.workflow?.can_direct_import);
      return Boolean(ed.targetRoot && ed.subdir.trim());
    });
  }, [reports, edits]);

  const patchEdit = (path: string, patch: Partial<ItemEditState>) => {
    setEdits((prev) => {
      if (!prev[path]) return prev;
      return {
        ...prev,
        [path]: { ...prev[path], ...patch },
      };
    });
  };

  const updateDestAndCheckConflict = (rep: InspectReport, nextRoot: string, nextSubdir: string) => {
    const seq = (conflictReqSeqRef.current[rep.path] ?? 0) + 1;
    conflictReqSeqRef.current[rep.path] = seq;
    patchEdit(rep.path, { targetRoot: nextRoot, subdir: nextSubdir });
    HopperService.checkImportConflict(rep.path, nextRoot, nextSubdir, rep.filename)
      .then((hasConflict) => {
        if (conflictReqSeqRef.current[rep.path] !== seq) return;
        patchEdit(rep.path, { conflict: Boolean(hasConflict) });
      })
      .catch(() => {});
  };

  const handleCopyHandoff = (rep: InspectReport) => {
    const text = rep.ai_handoff_prompt || `${rep.path} (${rep.kind} / ${rep.arch})`;
    navigator.clipboard
      .writeText(text)
      .then(() => onNotify("已复制诊断摘要，可直接粘贴给 AI 助手处理"))
      .catch(() => onNotify("复制失败，请手动查看控制台"));
  };

  const importOne = async (rep: InspectReport): Promise<boolean> => {
    const ed = edits[rep.path];
    if (!ed) return false;
    patchEdit(rep.path, { importing: true });
    try {
      const req: ImportRequest = {
        source_path: rep.path,
        target_root: ed.targetRoot,
        subdir: ed.subdir.trim(),
        conflict_policy: ed.conflictPolicy,
        trash_source: trashSource,
        workflow_id: ed.workflowID.trim(),
        workflow_name: ed.workflowName.trim(),
      };
      if (rep.kind === "lora") {
        const parsedStrength = parseFloat(ed.loraStrength);
        const triggers = ed.loraTriggers
          .split(",")
          .map((t) => t.trim())
          .filter(Boolean);
        req.lora_meta = {
          filename: rep.filename,
          arch: rep.arch !== "Unknown" ? rep.arch : undefined,
          recommended_strength: Number.isFinite(parsedStrength) && parsedStrength > 0 ? parsedStrength : 0.8,
          triggers,
          summary: ed.loraSummary.trim(),
        };
      }
      const res = await HopperService.importAsset(req);
      patchEdit(rep.path, { importing: false, result: res, included: !res.ok });
      return Boolean(res.ok);
    } catch (err) {
      patchEdit(rep.path, {
        importing: false,
        result: {
          ok: false,
          action: "error",
          source_path: rep.path,
          source_trashed: false,
          lora_meta_saved: false,
          message: "",
          error: String(err),
        },
      });
      return false;
    }
  };

  const handleImportSelected = async () => {
    if (actionableReports.length === 0 || runningAll) return;
    setRunningAll(true);
    let okCount = 0;
    try {
      for (const rep of actionableReports) {
        if (await importOne(rep)) okCount++;
      }
      if (okCount > 0) {
        await onImported();
        onNotify(`已完成 ${okCount} 项资产导入并刷新目录`);
      } else {
        onNotify("未完成导入，请检查同名冲突或目标路径提示");
      }
    } finally {
      setRunningAll(false);
    }
  };

  if (!open) return null;

  return (
    <div className="modal-scrim" onClick={() => !runningAll && onClose()}>
      <div
        className="modal-card import-modal-card"
        role="dialog"
        aria-modal="true"
        aria-label="资产导入体检"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="modal-head">
          <div>
            <div className="section-title">导入体检单</div>
            <div className="caption muted">
              {loading
                ? "正在读取文件头与本地依赖..."
                : reports.length > 0
                ? `已体检 ${reports.length} 项本地文件 · 毫秒级头文件识别，写入前由你确认`
                : "拖入 .safetensors / .gguf / .pth / .json 到窗口任意位置，或点击选择文件"}
            </div>
          </div>
          <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
            <button
              type="button"
              className="btn sm"
              disabled={runningAll || loading}
              onClick={onPickMore}
            >
              <FolderPlus size={13} />
              选择文件
            </button>
            <button
              type="button"
              className="btn ghost icon-only"
              disabled={runningAll}
              onClick={onClose}
              title="关闭 (Esc)"
            >
              <X size={15} />
            </button>
          </div>
        </div>

        <div className="modal-body" style={{ gap: 16 }}>
          {loading ? (
            <div className="empty-state" style={{ padding: "40px 20px" }}>
              <HardDriveDownload size={26} />
              <div style={{ fontSize: 13.5, fontWeight: 500, color: "var(--text-primary)" }}>
                正在解析文件头与环境依赖...
              </div>
              <div className="caption muted">仅读取头部张量签名，不加载权重进显存</div>
            </div>
          ) : reports.length === 0 ? (
            <div className="import-drop-empty">
              <Upload size={26} color="var(--text-tertiary)" />
              <div style={{ fontSize: 14, fontWeight: 550, color: "var(--text-primary)" }}>
                把模型、LoRA 或 ComfyUI 工作流直接拖进窗口
              </div>
              <div className="caption muted" style={{ maxWidth: 420, textAlign: "center" }}>
                支持 `.safetensors`、`.gguf`、`.pth` 与 `.json`；自动识别底模、LoRA 架构、缺失依赖与可用配方，默认安全复制不删原件。
              </div>
              <div style={{ display: "flex", gap: 8, marginTop: 6 }}>
                <button type="button" className="btn primary sm" onClick={onPickMore}>
                  <FolderPlus size={13} />
                  选择本地文件
                </button>
                <button
                  type="button"
                  className="btn sm"
                  onClick={() => {
                    onClose();
                    onOpenManualWorkflow();
                  }}
                >
                  <FileCode2 size={13} />
                  粘贴 API 工作流 JSON
                </button>
              </div>
            </div>
          ) : (
            reports.map((rep) => {
              const ed = edits[rep.path];
              if (!ed) return null;
              const badge = statusLabel(rep.status);
              const isWorkflow = rep.kind === "workflow";
              const isDone = Boolean(ed.result?.ok);
              const canCheck =
                !isDone &&
                ((isWorkflow && Boolean(rep.workflow?.can_direct_import)) ||
                  (!isWorkflow && rep.kind !== "unknown"));

              return (
                <div key={rep.path} className={`import-item ${isDone ? "done" : ""}`}>
                  {/* Row 1: Identity & Single Status Channel */}
                  <div className="import-item-head">
                    <label className="import-item-check">
                      <input
                        type="checkbox"
                        checked={ed.included}
                        disabled={!canCheck || runningAll}
                        onChange={(e) => patchEdit(rep.path, { included: e.target.checked })}
                      />
                      <div style={{ minWidth: 0 }}>
                        <div className="import-item-name" title={rep.path}>
                          {rep.filename}
                        </div>
                        <div className="caption muted num" style={{ marginTop: 2 }}>
                          {kindLabel(rep.kind, rep.adapter_format)}
                          {rep.arch && rep.arch !== "Unknown" ? ` · ${rep.arch}` : ""}
                          {rep.dtype ? ` · ${rep.dtype}` : ""}
                          {rep.suggested_dim ? ` · dim ${rep.suggested_dim}` : ""}
                          {` · ${formatFileSize(rep.size_mb)}`}
                          {rep.elapsed_ms >= 0 ? ` · ${rep.elapsed_ms}ms` : ""}
                        </div>
                      </div>
                    </label>

                    <div style={{ display: "flex", alignItems: "center", gap: 6, flexShrink: 0 }}>
                      {isDone ? (
                        <span className="tag ok">
                          {ed.result?.action === "registered_recipe"
                            ? "已注册配方"
                            : ed.result?.action === "moved"
                            ? "已移动归位"
                            : ed.result?.action === "skipped"
                            ? "已跳过"
                            : "已安全复制"}
                        </span>
                      ) : ed.importing ? (
                        <span className="tag accent">写入中...</span>
                      ) : rep.already_in_roots && rep.kind !== "workflow" && rep.status === "ready" ? (
                        <span className="tag">已在模型库中</span>
                      ) : (
                        <span className={`tag ${badge.tone}`}>{badge.text}</span>
                      )}
                    </div>
                  </div>

                  {/* Row 2: Preflight Dependencies & Compatible Recipes */}
                  {(rep.dependencies?.length > 0 || rep.compatible_recipes?.length > 0) && (
                    <div className="import-preflight">
                      {rep.dependencies?.map((dep, i) => (
                        <div key={i} className="import-dep-row">
                          {dep.status === "ok" ? (
                            <CheckCircle2 size={13} color="var(--ok)" style={{ flexShrink: 0 }} />
                          ) : (
                            <AlertTriangle size={13} color="var(--warn)" style={{ flexShrink: 0 }} />
                          )}
                          <span className="import-dep-label">{dep.label}</span>
                          <span
                            className="import-dep-hint caption muted code-text"
                            title={dep.found_file || dep.hint}
                          >
                            {dep.found_file || dep.hint}
                          </span>
                        </div>
                      ))}

                      {rep.compatible_recipes?.length > 0 && (
                        <div className="import-recipe-row">
                          <span className="caption muted">可直接用于配方：</span>
                          {rep.compatible_recipes.map((rm) => (
                            <span key={rm.id} className="tag">
                              {rm.name}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                  )}

                  {/* Escalation Banner for needs_ai / needs_deps */}
                  {(rep.escalation_reason || (rep.workflow?.notes && rep.workflow.notes.length > 0)) && !isDone && (
                    <div className="import-escalation">
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div className="caption" style={{ color: "var(--text-primary)" }}>
                          {rep.escalation_reason || rep.workflow?.notes?.[0]}
                        </div>
                        {rep.workflow?.format === "ui" && (
                          <div className="caption muted" style={{ marginTop: 2 }}>
                            节点统计：共 {rep.workflow.node_count} 个（启用 {rep.workflow.active_node_count} / 旁路 {rep.workflow.bypassed_node_count}）
                          </div>
                        )}
                      </div>
                      <button
                        type="button"
                        className="btn sm"
                        onClick={() => handleCopyHandoff(rep)}
                      >
                        <Copy size={12} />
                        复制诊断摘要交给 AI
                      </button>
                    </div>
                  )}

                  {/* Row 3A: Destination Routing for Binary Models / LoRAs */}
                  {!isWorkflow && !isDone && rep.kind !== "unknown" && (
                    <div className="import-controls">
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">目标模型库</div>
                          <select
                            className="select"
                            value={ed.targetRoot}
                            disabled={runningAll}
                            onChange={(e) => updateDestAndCheckConflict(rep, e.target.value, ed.subdir)}
                          >
                            {modelRoots.length === 0 && <option value="">请先在设置中配置模型目录</option>}
                            {modelRoots.map((mr) => (
                              <option key={mr.path} value={mr.path}>
                                {mr.label} ({mr.path})
                              </option>
                            ))}
                          </select>
                        </div>
                        <div>
                          <div className="field-label">分类子目录</div>
                          <input
                            className="input code-text"
                            value={ed.subdir}
                            disabled={runningAll}
                            placeholder="checkpoints / loras/Krea-2"
                            onChange={(e) => updateDestAndCheckConflict(rep, ed.targetRoot, e.target.value)}
                          />
                        </div>
                      </div>

                      <div className="import-dest-line code-text caption muted">
                        落盘路径：{joinPreviewPath(ed.targetRoot, ed.subdir, rep.filename)}
                      </div>

                      {ed.conflict && (
                        <div className="import-conflict-row">
                          <span className="caption" style={{ color: "var(--warn-text)" }}>
                            目标目录已存在同名文件：
                          </span>
                          <select
                            className="select"
                            style={{ width: 180, height: 28, fontSize: 12 }}
                            value={ed.conflictPolicy}
                            disabled={runningAll}
                            onChange={(e) =>
                              patchEdit(rep.path, {
                                conflictPolicy: e.target.value as "abort" | "skip" | "overwrite",
                              })
                            }
                          >
                            <option value="abort">默认拦截（不覆盖）</option>
                            <option value="skip">跳过此文件</option>
                            <option value="overwrite">覆盖目标文件</option>
                          </select>
                        </div>
                      )}

                      {rep.kind === "lora" && (
                        <div className="import-lora-meta">
                          <div style={{ display: "grid", gridTemplateColumns: "92px 1fr 1fr", gap: 8 }}>
                            <div>
                              <div className="field-label">推荐权重</div>
                              <input
                                type="number"
                                step="0.05"
                                min="0.1"
                                max="2.0"
                                className="input num"
                                value={ed.loraStrength}
                                disabled={runningAll}
                                onChange={(e) => patchEdit(rep.path, { loraStrength: e.target.value })}
                              />
                            </div>
                            <div>
                              <div className="field-label">触发词（逗号分隔）</div>
                              <input
                                className="input selectable"
                                placeholder="选填，已从文件头自动提取"
                                value={ed.loraTriggers}
                                disabled={runningAll}
                                onChange={(e) => patchEdit(rep.path, { loraTriggers: e.target.value })}
                              />
                            </div>
                            <div>
                              <div className="field-label">风格备注</div>
                              <input
                                className="input selectable"
                                placeholder="选填，写入个人元数据"
                                value={ed.loraSummary}
                                disabled={runningAll}
                                onChange={(e) => patchEdit(rep.path, { loraSummary: e.target.value })}
                              />
                            </div>
                          </div>
                        </div>
                      )}
                    </div>
                  )}

                  {/* Row 3B: Direct API Workflow Registration Fields */}
                  {isWorkflow && rep.workflow?.can_direct_import && !isDone && (
                    <div className="import-controls">
                      <div className="form-grid-2">
                        <div>
                          <div className="field-label">配方 ID</div>
                          <input
                            className="input code-text"
                            value={ed.workflowID}
                            disabled={runningAll}
                            onChange={(e) => patchEdit(rep.path, { workflowID: e.target.value })}
                          />
                        </div>
                        <div>
                          <div className="field-label">显示名称</div>
                          <input
                            className="input"
                            value={ed.workflowName}
                            disabled={runningAll}
                            onChange={(e) => patchEdit(rep.path, { workflowName: e.target.value })}
                          />
                        </div>
                      </div>
                      <div className="caption muted">
                        已自动推断 {rep.workflow.inferred_schema?.fields?.length || 0} 个可调参数，确认后将注册到个人配方库。
                      </div>
                    </div>
                  )}

                  {/* Row 4: Result feedback & 1-click jump to Studio */}
                  {ed.result && (
                    <div className={`import-result ${ed.result.ok ? "ok" : "error"}`}>
                      <span className="caption" style={{ color: ed.result.ok ? "var(--ok-text)" : "var(--danger-text)" }}>
                        {ed.result.ok ? ed.result.message : ed.result.error}
                      </span>
                      {ed.result.ok && (
                        <div style={{ display: "flex", gap: 6, flexShrink: 0 }}>
                          {ed.result.recipe_id && (
                            <button
                              type="button"
                              className="btn sm primary"
                              onClick={() => {
                                onClose();
                                onUseInStudio(ed.result!.recipe_id!);
                              }}
                            >
                              <ArrowUpRight size={12} />
                              去创作台使用
                            </button>
                          )}
                          {!ed.result.recipe_id && rep.compatible_recipes?.length > 0 && (
                            <button
                              type="button"
                              className="btn sm primary"
                              onClick={() => {
                                const target = rep.compatible_recipes[0];
                                const params: Record<string, unknown> = {};
                                if (target.mode === "checkpoint") params.checkpoint = rep.filename;
                                else if (target.mode === "unet") params.unet_name = rep.filename;
                                else if (target.mode === "lora") {
                                  const sub = ed.subdir.replace(/^loras[\\/]?/i, "").replace(/\//g, "\\");
                                  const comfyName = sub ? `${sub}\\${rep.filename}` : rep.filename;
                                  params.loras = [
                                    { name: comfyName, strength: parseFloat(ed.loraStrength) || 0.8 },
                                  ];
                                }
                                onClose();
                                onUseInStudio(target.id, params);
                              }}
                            >
                              <Sparkles size={12} />
                              在「{rep.compatible_recipes[0].name}」中试用
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })
          )}
        </div>

        <div className="modal-foot" style={{ justifyContent: "space-between", flexWrap: "wrap" }}>
          <label
            style={{
              display: "inline-flex",
              alignItems: "center",
              gap: 8,
              fontSize: 12.5,
              color: "var(--text-secondary)",
              cursor: "pointer",
            }}
            title="同盘时将直接瞬移；跨盘时先流式复制校验大小一致，再把原文件安全移入系统回收站"
          >
            <input
              type="checkbox"
              checked={trashSource}
              disabled={runningAll}
              onChange={(e) => setTrashSource(e.target.checked)}
            />
            <span>导入校验通过后，将源文件移入回收站（默认保留原件）</span>
          </label>

          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            <button
              type="button"
              className="btn"
              disabled={runningAll}
              onClick={onClose}
            >
              关闭
            </button>
            <button
              type="button"
              className="btn primary"
              disabled={runningAll || loading || actionableReports.length === 0}
              onClick={handleImportSelected}
            >
              <HardDriveDownload size={14} />
              {runningAll
                ? "正在校验写入..."
                : actionableReports.length > 0
                ? `确认导入 (${actionableReports.length})`
                : "无可导入项"}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
