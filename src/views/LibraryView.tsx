import React, { useMemo, useState } from "react";
import {
  ArrowUpRight,
  Copy,
  FileCode2,
  FolderOpen,
  HardDriveDownload,
  Layers,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import {
  HopperService,
  type CatalogSnapshot,
  type LoraEntry,
  type Recipe,
} from "../mygo";
import type { ContextMenuItem } from "../components/ContextMenu";

interface LibraryViewProps {
  recipes: Recipe[];
  catalog: CatalogSnapshot;
  fileURL: (p: string) => string;
  onReloadRecipes: () => Promise<void>;
  onRefreshCatalog: () => Promise<void>;
  onOpenRecipeInStudio: (recipeID: string) => void;
  onAttachLoraInStudio: (lora: LoraEntry) => void;
  onOpenAssetImport: () => void;
  manualWorkflowTrigger?: number;
  onOpenContextMenu: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onRequestRenameRecipe: (recipe: Recipe) => void;
  onRequestEditLora: (lora: LoraEntry) => void;
  onNotify: (msg: string) => void;
}

export const LibraryView: React.FC<LibraryViewProps> = ({
  recipes,
  catalog,
  fileURL,
  onReloadRecipes,
  onRefreshCatalog,
  onOpenRecipeInStudio,
  onAttachLoraInStudio,
  onOpenAssetImport,
  manualWorkflowTrigger,
  onOpenContextMenu,
  onRequestRenameRecipe,
  onRequestEditLora,
  onNotify,
}) => {
  const [sub, setSub] = useState<"recipes" | "loras">("recipes");
  const [search, setSearch] = useState("");
  const [archFilter, setArchFilter] = useState("all");
  const [inspectRecipe, setInspectRecipe] = useState<Recipe | null>(null);

  // Import ComfyUI workflow modal
  const [importOpen, setImportOpen] = useState(false);
  const [impID, setImpID] = useState("");
  const [impName, setImpName] = useState("");
  const [impWorkflow, setImpWorkflow] = useState("");
  const [impSchema, setImpSchema] = useState("");

  React.useEffect(() => {
    if (manualWorkflowTrigger && manualWorkflowTrigger > 0) {
      setImportOpen(true);
    }
  }, [manualWorkflowTrigger]);

  const arches = useMemo(() => {
    const s = new Set<string>();
    for (const lr of catalog.loras || []) s.add(lr.arch || "Other");
    return Array.from(s).sort();
  }, [catalog.loras]);

  const filteredRecipes = useMemo(() => {
    const q = search.trim().toLowerCase();
    return recipes.filter(
      (r) =>
        !q ||
        `${r.schema.name} ${r.schema.id} ${r.schema.arch || ""} ${r.schema.description || ""}`
          .toLowerCase()
          .includes(q)
    );
  }, [recipes, search]);

  const filteredLoras = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (catalog.loras || []).filter((lr) => {
      if (archFilter !== "all" && lr.arch !== archFilter) return false;
      if (q && !`${lr.name} ${lr.arch} ${lr.summary || ""}`.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [catalog.loras, archFilter, search]);

  const handlePickWorkflowFile = async () => {
    try {
      const p = await HopperService.pickMediaFile("json");
      if (!p) return;
      const content = await HopperService.readTextFile(p);
      setImpWorkflow(content);
      const stem = (p.split(/[\\/]/).pop() || "custom").replace(/\.json$/i, "");
      if (!impID) setImpID(stem.toLowerCase().replace(/[^a-z0-9-]+/g, "-"));
      if (!impName) setImpName(stem);
      const inferred = await HopperService.inferRecipeSchema(
        impID || stem,
        impName || stem,
        content
      );
      setImpSchema(JSON.stringify(inferred, null, 2));
      onNotify(`已自动识别 ${inferred.fields?.length || 0} 个可调参数`);
    } catch (e) {
      onNotify(String(e));
    }
  };

  const handleInfer = async () => {
    if (!impWorkflow.trim()) {
      onNotify("请先粘贴或导入 ComfyUI workflow_api.json");
      return;
    }
    try {
      const inferred = await HopperService.inferRecipeSchema(
        impID || "custom-flow",
        impName || "自定义工作流",
        impWorkflow
      );
      setImpID(inferred.id);
      setImpName(inferred.name);
      setImpSchema(JSON.stringify(inferred, null, 2));
      onNotify(`自动识别出 ${inferred.fields?.length || 0} 个参数字段`);
    } catch (e) {
      onNotify(String(e));
    }
  };

  const handleSaveImport = async () => {
    if (!impWorkflow.trim()) {
      onNotify("请提供 workflow_api.json 内容");
      return;
    }
    try {
      const rec = await HopperService.importComfyWorkflow(
        impID.trim(),
        impName.trim(),
        impWorkflow,
        impSchema
      );
      await onReloadRecipes();
      setImportOpen(false);
      setImpID("");
      setImpName("");
      setImpWorkflow("");
      setImpSchema("");
      onNotify(`已注册配方：${rec.schema.name}`);
    } catch (e) {
      onNotify(String(e));
    }
  };

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 20 }}>
      {/* Top Toolbar */}
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
        <div className="segmented">
          <button
            className={`seg-btn ${sub === "recipes" ? "active" : ""}`}
            onClick={() => setSub("recipes")}
          >
            <FileCode2 size={13} />
            工作流配方 ({recipes.length})
          </button>
          <button
            className={`seg-btn ${sub === "loras" ? "active" : ""}`}
            onClick={() => {
              setSub("loras");
              onRefreshCatalog();
            }}
          >
            <Layers size={13} />
            LoRA 视觉墙 ({catalog.loras?.length || 0})
          </button>
        </div>

        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <div style={{ position: "relative", width: 240 }}>
            <Search size={13} style={{ position: "absolute", left: 10, top: 10, color: "var(--text-tertiary)" }} />
            <input
              className="input"
              style={{ paddingLeft: 30, height: 32 }}
              placeholder={sub === "recipes" ? "搜索配方名称或架构..." : "搜索 LoRA 名称或描述..."}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <button className="btn primary sm" onClick={onOpenAssetImport}>
            <HardDriveDownload size={13} />
            导入模型 / 工作流
          </button>
          {sub === "recipes" && (
            <button className="btn sm" onClick={() => setImportOpen(true)}>
              <Plus size={13} />
              粘贴 API JSON
            </button>
          )}
        </div>
      </div>

      {sub === "recipes" ? (
        <div className="engine-grid" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(300px, 1fr))" }}>
          {filteredRecipes.map((r) => (
            <div
              key={r.schema.id}
              className="engine-card"
              onContextMenu={(e) => {
                const items: ContextMenuItem[] = [
                  {
                    label: "去创作台使用",
                    icon: <ArrowUpRight size={13} />,
                    onSelect: () => onOpenRecipeInStudio(r.schema.id),
                  },
                  {
                    label: "重命名 / 编辑说明",
                    icon: <Pencil size={13} />,
                    onSelect: () => onRequestRenameRecipe(r),
                  },
                  {
                    label: "查看 Schema",
                    icon: <FileCode2 size={13} />,
                    onSelect: () => setInspectRecipe(r),
                  },
                  {
                    label: "复制配方 ID",
                    icon: <Copy size={13} />,
                    onSelect: () => {
                      navigator.clipboard.writeText(r.schema.id).catch(() => {});
                      onNotify(`已复制配方 ID：${r.schema.id}`);
                    },
                  },
                ];
                if (r.source === "user" && r.dir && !r.dir.startsWith("builtin:")) {
                  items.push({
                    label: "在资源管理器中打开目录",
                    icon: <FolderOpen size={13} />,
                    onSelect: () => HopperService.revealInExplorer(r.dir),
                  });
                }
                if (r.overrides_builtin) {
                  items.push(
                    { kind: "separator" },
                    {
                      label: "恢复内置默认",
                      icon: <RotateCcw size={13} />,
                      onSelect: async () => {
                        await HopperService.deleteUserRecipe(r.schema.id);
                        await onReloadRecipes();
                        onNotify(`已恢复内置默认：${r.schema.id}`);
                      },
                    }
                  );
                } else if (r.source === "user") {
                  items.push(
                    { kind: "separator" },
                    {
                      label: "删除自定义配方",
                      icon: <Trash2 size={13} />,
                      danger: true,
                      onSelect: async () => {
                        await HopperService.deleteUserRecipe(r.schema.id);
                        await onReloadRecipes();
                        onNotify(`已删除自定义配方：${r.schema.name}`);
                      },
                    }
                  );
                }
                onOpenContextMenu(e, items);
              }}
            >
              <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", gap: 8 }}>
                <div>
                  <div style={{ fontSize: 14, fontWeight: 600 }}>{r.schema.name}</div>
                  <div className="caption code-text muted">{r.schema.id}</div>
                </div>
                <div style={{ display: "flex", gap: 4 }}>
                  <span className="tag">{r.schema.arch || r.schema.category}</span>
                  {r.source === "user" && !r.overrides_builtin && <span className="tag accent">用户</span>}
                  {r.overrides_builtin && <span className="tag">已改名</span>}
                </div>
              </div>
              <div className="caption" style={{ minHeight: 34 }}>
                {r.schema.description || "声明式 ComfyUI 工作流配方"}
              </div>
              <div className="caption muted num" style={{ paddingTop: 2 }}>
                {(r.schema.fields || []).length} 个可调参数
                {r.schema.estimated_sec ? ` · 约 ${r.schema.estimated_sec}s` : ""}
                {r.schema.lora_anchor ? " · 支持 LoRA 叠挂" : ""}
              </div>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginTop: "auto", paddingTop: 6 }}>
                <button
                  className="btn ghost sm"
                  onClick={() => setInspectRecipe(r)}
                >
                  查看 Schema
                </button>
                <div style={{ display: "flex", gap: 6 }}>
                  {r.source === "user" && (
                    <button
                      className="btn ghost icon-only"
                      title={r.overrides_builtin ? "恢复内置默认" : "删除自定义配方"}
                      onClick={async () => {
                        await HopperService.deleteUserRecipe(r.schema.id);
                        await onReloadRecipes();
                        onNotify(
                          r.overrides_builtin
                            ? `已恢复内置默认：${r.schema.id}`
                            : `已删除自定义配方：${r.schema.name}`
                        );
                      }}
                    >
                      {r.overrides_builtin ? <RotateCcw size={13} /> : <Trash2 size={13} />}
                    </button>
                  )}
                  <button
                    className="btn sm primary"
                    onClick={() => onOpenRecipeInStudio(r.schema.id)}
                  >
                    <ArrowUpRight size={12} />
                    去使用
                  </button>
                </div>
              </div>
            </div>
          ))}
        </div>
      ) : (
        <>
          <div className="pill-row">
            <button
              className={`filter-pill ${archFilter === "all" ? "active" : ""}`}
              onClick={() => setArchFilter("all")}
            >
              全部架构 ({catalog.loras?.length || 0})
            </button>
            {arches.map((a) => (
              <button
                key={a}
                className={`filter-pill ${archFilter === a ? "active" : ""}`}
                onClick={() => setArchFilter(a)}
              >
                {a}
              </button>
            ))}
          </div>

          <div className="media-grid">
            {filteredLoras.map((lr) => (
              <div
                key={lr.path}
                className="media-card"
                onClick={() => onAttachLoraInStudio(lr)}
                onContextMenu={(e) => {
                  const items: ContextMenuItem[] = [
                    {
                      label: "挂载到创作台",
                      icon: <ArrowUpRight size={13} />,
                      onSelect: () => onAttachLoraInStudio(lr),
                    },
                    {
                      label: "编辑权重 / 触发词 / 备注",
                      icon: <Pencil size={13} />,
                      onSelect: () => onRequestEditLora(lr),
                    },
                  ];
                  if (lr.triggers && lr.triggers.length > 0) {
                    const trig = lr.triggers.join(", ");
                    items.push({
                      label: `复制触发词 (${trig.slice(0, 18)}${trig.length > 18 ? "…" : ""})`,
                      icon: <Copy size={13} />,
                      onSelect: () => {
                        navigator.clipboard.writeText(trig).catch(() => {});
                        onNotify(`已复制触发词：${trig}`);
                      },
                    });
                  }
                  items.push(
                    {
                      label: "复制模型名",
                      icon: <Copy size={13} />,
                      onSelect: () => {
                        navigator.clipboard.writeText(lr.comfy_name).catch(() => {});
                        onNotify(`已复制模型名：${lr.comfy_name}`);
                      },
                    },
                    {
                      label: "在资源管理器中显示",
                      icon: <FolderOpen size={13} />,
                      onSelect: () => HopperService.revealInExplorer(lr.path),
                    }
                  );
                  onOpenContextMenu(e, items);
                }}
              >
                <div className="media-thumb-wrap square">
                  {lr.preview_path ? (
                    <img src={fileURL(lr.preview_path)} alt={lr.name} loading="lazy" />
                  ) : (
                    <div style={{ display: "flex", flexDirection: "column", alignItems: "center", gap: 6, color: "var(--text-tertiary)" }}>
                      <Layers size={22} />
                      <span className="caption code-text">{lr.arch}</span>
                    </div>
                  )}
                  <div className="media-overlay-top">
                    <span className="media-pill">{lr.arch}</span>
                    <span className="media-pill num">{lr.size_mb.toFixed(0)} MB</span>
                  </div>
                </div>
                <div className="media-card-body">
                  <div
                    className="media-card-title"
                    title={
                      lr.triggers?.length
                        ? `${lr.name}\n触发词: ${lr.triggers.join(", ")}${lr.summary ? `\n${lr.summary}` : ""}`
                        : lr.summary || lr.name
                    }
                  >
                    {lr.name}
                  </div>
                  <div className="media-card-meta">
                    <span className="num">推荐权重 {lr.strength.toFixed(2)}</span>
                    <span style={{ color: "var(--accent-text)", fontWeight: 500 }}>挂载 →</span>
                  </div>
                </div>
              </div>
            ))}
          </div>
          {filteredLoras.length === 0 && (
            <div className="panel empty-state">
              <Layers size={26} />
              <div className="caption muted">未扫描到 LoRA，请在「设置」中配置本地模型目录。</div>
            </div>
          )}
        </>
      )}

      {/* Inspect Schema Modal */}
      {inspectRecipe && (
        <div className="modal-scrim" onClick={() => setInspectRecipe(null)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="modal-head">
              <span className="section-title">
                {inspectRecipe.schema.name} · schema.json
              </span>
              <button className="btn ghost sm" onClick={() => setInspectRecipe(null)}>
                关闭
              </button>
            </div>
            <div className="modal-body">
              <pre className="code-block" style={{ maxHeight: 420 }}>
                {JSON.stringify(inspectRecipe.schema, null, 2)}
              </pre>
            </div>
          </div>
        </div>
      )}

      {/* Import ComfyUI Workflow Modal */}
      {importOpen && (
        <div className="modal-scrim" onClick={() => setImportOpen(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="modal-head">
              <span className="section-title">导入 ComfyUI 工作流（API 格式）</span>
              <button className="btn ghost sm" onClick={() => setImportOpen(false)}>
                关闭
              </button>
            </div>
            <div className="modal-body">
              <div className="caption">
                在 ComfyUI 中选择 <strong>Export (API)</strong> 导出 JSON，Hopper 将自动识别提示词、宽高、步数、种子与参考图节点，立即生成可视化表单与 CLI/MCP 能力。
              </div>
              <div className="form-grid-2">
                <div>
                  <div className="field-label">配方 ID（英文短标识）</div>
                  <input
                    className="input code-text"
                    placeholder="my-portrait-flow"
                    value={impID}
                    onChange={(e) => setImpID(e.target.value)}
                  />
                </div>
                <div>
                  <div className="field-label">显示名称</div>
                  <input
                    className="input"
                    placeholder="我的定制人像流"
                    value={impName}
                    onChange={(e) => setImpName(e.target.value)}
                  />
                </div>
              </div>
              <div>
                <div className="field-label">
                  <span>workflow_api.json *</span>
                  <div style={{ display: "flex", gap: 6 }}>
                    <button className="btn sm" onClick={handlePickWorkflowFile}>
                      <Upload size={12} />
                      选择文件
                    </button>
                    <button className="btn sm" onClick={handleInfer}>
                      <Sparkles size={12} />
                      自动识别 Schema
                    </button>
                  </div>
                </div>
                <textarea
                  className="textarea code-text selectable"
                  style={{ minHeight: 140, fontSize: 12 }}
                  placeholder='{"1": {"class_type": "UNETLoader", ...}}'
                  value={impWorkflow}
                  onChange={(e) => setImpWorkflow(e.target.value)}
                />
              </div>
              <div>
                <div className="field-label">schema.json（留空则保存时自动推断）</div>
                <textarea
                  className="textarea code-text selectable"
                  style={{ minHeight: 120, fontSize: 12 }}
                  placeholder="可点击上方「自动识别 Schema」预览并微调..."
                  value={impSchema}
                  onChange={(e) => setImpSchema(e.target.value)}
                />
              </div>
            </div>
            <div className="modal-foot">
              <button className="btn" onClick={() => setImportOpen(false)}>
                取消
              </button>
              <button className="btn primary" onClick={handleSaveImport}>
                注册到配方库
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
