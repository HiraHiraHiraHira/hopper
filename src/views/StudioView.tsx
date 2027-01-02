import React, { useEffect, useMemo, useState } from "react";
import {
  ArrowRight,
  BookmarkPlus,
  Box,
  Copy,
  ExternalLink,
  FolderOpen,
  Image as ImageIcon,
  Music,
  Pencil,
  Play,
  RotateCcw,
  Search,
  Square,
  Terminal,
  Trash2,
} from "lucide-react";
import {
  HopperService,
  type Config,
  type LoraEntry,
  type Project,
  type QueueSnapshot,
  type Recipe,
  type RunnerSpec,
  type Schema,
} from "../mygo";
import type { ContextMenuItem } from "../components/ContextMenu";
import { DynamicForm } from "../components/DynamicForm";
import { findRecipeByCapability, findRunnerByCategory } from "../utils/recipeMatch";

interface StudioViewProps {
  recipes: Recipe[];
  config: Config | null;
  projects: Project[];
  loras: LoraEntry[];
  queue: QueueSnapshot;
  selectedRecipeID: string;
  onSelectRecipe: (id: string) => void;
  values: Record<string, unknown>;
  onChangeValues: (next: Record<string, unknown>) => void;
  activeProjectSlug: string;
  onSelectProject: (slug: string) => void;
  sourceAssetID: string;
  onClearSourceAsset: () => void;
  fileURL: (p: string) => string;
  optionsRefreshKey?: number;
  onReloadRecipes: () => Promise<void>;
  onOpenLightbox: (path: string, title: string, kind: string) => void;
  lightboxOpen?: boolean;
  onOpenContextMenu: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onRequestRenameRecipe: (recipe: Recipe) => void;
  onNotify: (msg: string) => void;
}

const CAT_LABELS: Record<string, string> = {
  image: "文生图",
  edit: "编辑与迁移",
  upscale: "高清放大",
  video: "视频生成",
  audio: "音频与音乐",
};

function runnerToSchema(r: RunnerSpec): Schema {
  return {
    id: r.id,
    name: r.name,
    category: r.category,
    media_kind:
      r.category === "audio"
        ? "audio"
        : r.category === "video"
        ? "video"
        : "image",
    description: r.description,
    fields: (r.fields || []).map((f) => ({
      key: f.key,
      label: f.label,
      type: f.type,
      default: f.default,
      min: f.min,
      max: f.max,
      step: f.step,
      options: f.options,
      required: f.required,
      advanced: f.advanced,
      placeholder: f.placeholder,
      description: f.description,
    })),
  };
}

export const StudioView: React.FC<StudioViewProps> = ({
  recipes,
  config,
  projects,
  loras,
  queue,
  selectedRecipeID,
  onSelectRecipe,
  values,
  onChangeValues,
  activeProjectSlug,
  onSelectProject,
  sourceAssetID,
  onClearSourceAsset,
  fileURL,
  optionsRefreshKey,
  onReloadRecipes,
  onOpenLightbox,
  lightboxOpen,
  onOpenContextMenu,
  onRequestRenameRecipe,
  onNotify,
}) => {
  const [mode, setMode] = useState<"recipe" | "runner">("recipe");
  const [selectedRunnerID, setSelectedRunnerID] = useState("");
  const [runnerValues, setRunnerValues] = useState<Record<string, unknown>>({});
  const [saveVariantOpen, setSaveVariantOpen] = useState(false);
  const [variantName, setVariantName] = useState("");
  const [recipeFilter, setRecipeFilter] = useState("");
  const [dynamicOptions, setDynamicOptions] = useState<Record<string, string[]>>({});

  const runners = config?.runners || [];

  const activeRecipe = useMemo(() => {
    return recipes.find((r) => r.schema.id === selectedRecipeID) || recipes[0] || null;
  }, [recipes, selectedRecipeID]);

  useEffect(() => {
    if (!activeRecipe) {
      setDynamicOptions({});
      return;
    }
    let cancelled = false;
    HopperService.getRecipeFieldOptions(activeRecipe.schema.id, false)
      .then((opts) => {
        if (!cancelled) setDynamicOptions(opts || {});
      })
      .catch(() => {
        if (!cancelled) setDynamicOptions({});
      });
    return () => {
      cancelled = true;
    };
  }, [activeRecipe?.schema.id, optionsRefreshKey]);

  const handleRefreshFieldOptions = () => {
    if (!activeRecipe) return;
    HopperService.getRecipeFieldOptions(activeRecipe.schema.id, true)
      .then((opts) => {
        setDynamicOptions(opts || {});
        onNotify("已同步 ComfyUI 最新模型列表");
      })
      .catch(() => onNotify("ComfyUI 离线，当前使用本地缓存列表"));
  };

  const activeRunner = useMemo(() => {
    return runners.find((r) => r.id === selectedRunnerID) || runners[0] || null;
  }, [runners, selectedRunnerID]);

  useEffect(() => {
    if (activeRunner && !selectedRunnerID) {
      setSelectedRunnerID(activeRunner.id);
    }
  }, [activeRunner, selectedRunnerID]);

  const groupedRecipes = useMemo(() => {
    const q = recipeFilter.trim().toLowerCase();
    const groups: Record<string, Recipe[]> = {};
    for (const r of recipes) {
      if (q && !`${r.schema.name} ${r.schema.id} ${r.schema.arch || ""}`.toLowerCase().includes(q)) {
        continue;
      }
      const cat = r.schema.category || "image";
      if (!groups[cat]) groups[cat] = [];
      groups[cat].push(r);
    }
    return groups;
  }, [recipes, recipeFilter]);

  const openRecipeMenu = (e: React.MouseEvent, r: Recipe) => {
    const items: ContextMenuItem[] = [
      {
        label: "重命名 / 编辑说明",
        icon: <Pencil size={13} />,
        onSelect: () => onRequestRenameRecipe(r),
      },
      {
        label: "另存为变体",
        icon: <BookmarkPlus size={13} />,
        onSelect: () => {
          setMode("recipe");
          onSelectRecipe(r.schema.id);
          setSaveVariantOpen(true);
        },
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
            onNotify(`已恢复内置配方默认名称：${r.schema.id}`);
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
  };

  const handleRun = async () => {
    if (mode === "runner" && activeRunner) {
      for (const f of activeRunner.fields || []) {
        if (f.required) {
          const v = runnerValues[f.key] ?? f.default;
          if (!v || String(v).trim() === "") {
            onNotify(`请先填写必填项：${f.label}`);
            return;
          }
        }
      }
      await HopperService.enqueueRunner(
        activeRunner.id,
        runnerValues,
        activeProjectSlug,
        sourceAssetID,
        activeRunner.name
      );
      onNotify(`已入队外部引擎：${activeRunner.name}`);
      return;
    }
    if (!activeRecipe) return;
    // Validate required fields before submitting
    for (const f of activeRecipe.schema.fields || []) {
      if (f.required) {
        const v = values[f.key] ?? f.default;
        if (!v || String(v).trim() === "") {
          onNotify(`请先填写必填项：${f.label}`);
          return;
        }
      }
    }
    await HopperService.enqueueRecipe(
      activeRecipe.schema.id,
      values,
      activeProjectSlug,
      sourceAssetID,
      "",
      activeRecipe.schema.name
    );
    onNotify(`已提交至 ComfyUI 队列：${activeRecipe.schema.name}`);
  };

  // Ctrl+Enter 提交运行（组合键在输入框聚焦时也放行）。
  // 守卫：长按 repeat 不重复提交；灯箱打开时不背景入队；运行中不重复提交。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
        e.preventDefault();
        if (e.repeat || lightboxOpen || queue.running) return;
        void handleRun();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const handleSaveVariant = async () => {
    if (!activeRecipe || !variantName.trim()) {
      onNotify("请输入变体名称");
      return;
    }
    const slug = `${activeRecipe.schema.id}-${variantName
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "") || Date.now().toString(36)}`;
    try {
      const saved = await HopperService.saveRecipeVariant(
        activeRecipe.schema.id,
        slug,
        variantName.trim(),
        values
      );
      await onReloadRecipes();
      onSelectRecipe(saved.schema.id);
      setSaveVariantOpen(false);
      setVariantName("");
      onNotify(`已另存变体配方：${saved.schema.name}`);
    } catch (e) {
      onNotify(String(e));
    }
  };

  const running = queue.running;
  const latestDone = queue.history.find((h) => h.status === "done" && h.outputs && h.outputs.length > 0);
  const stagePath = latestDone?.outputs?.[0] || "";
  const stageIsVideo = /\.(mp4|webm|mov|mkv)$/i.test(stagePath);
  const stageIsAudio = /\.(mp3|wav|flac|ogg|m4a|opus)$/i.test(stagePath);
  const stageIs3D = /\.(glb|gltf|obj|stl|ply)$/i.test(stagePath);
  const stageIsImage = Boolean(stagePath) && !stageIsVideo && !stageIsAudio && !stageIs3D;

  const quickUpscaleRecipe = useMemo(
    () => findRecipeByCapability(recipes, "upscale", { requireImage: true }),
    [recipes]
  );
  const quickEditRecipe = useMemo(
    () => findRecipeByCapability(recipes, "edit", { requireImage: true }),
    [recipes]
  );
  const quickUpscaleRunner = useMemo(
    () => findRunnerByCategory(runners, "upscale", true),
    [runners]
  );

  return (
    <div className="studio-shell">
      {/* Column 1: Recipe & Runner Selector */}
      <div className="studio-col" style={{ background: "var(--bg-canvas)" }}>
        <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
          {recipes.length > 6 && (
            <div style={{ position: "relative" }}>
              <Search size={12} style={{ position: "absolute", left: 9, top: 9, color: "var(--text-tertiary)" }} />
              <input
                className="input"
                style={{ paddingLeft: 26, height: 30, fontSize: 12 }}
                placeholder="筛选配方..."
                value={recipeFilter}
                onChange={(e) => setRecipeFilter(e.target.value)}
              />
            </div>
          )}
          {Object.entries(groupedRecipes).map(([cat, list]) => (
            <div key={cat}>
              <div className="nav-section-label" style={{ paddingLeft: 4 }}>
                {CAT_LABELS[cat] || cat}
              </div>
              <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                {list.map((r) => (
                  <button
                    key={r.schema.id}
                    className={`list-row ${mode === "recipe" && activeRecipe?.schema.id === r.schema.id ? "active" : ""}`}
                    style={{ padding: "8px 10px" }}
                    onClick={() => {
                      setMode("recipe");
                      onSelectRecipe(r.schema.id);
                    }}
                    onContextMenu={(e) => openRecipeMenu(e, r)}
                  >
                    <div className="list-row-title" style={{ fontSize: 12.5 }}>
                      <span>{r.schema.name}</span>
                      {r.source === "user" && !r.overrides_builtin && <span className="tag">自定义</span>}
                    </div>
                    <div className="list-row-meta">
                      <span>{r.schema.arch || r.schema.category}</span>
                      {r.schema.estimated_sec ? <span className="num">~{r.schema.estimated_sec}s</span> : null}
                    </div>
                  </button>
                ))}
              </div>
            </div>
          ))}

          {runners.length > 0 && (
            <div>
              <div className="nav-section-label" style={{ paddingLeft: 4 }}>
                可插拔外部引擎
              </div>
              <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                {runners.map((rn) => (
                  <button
                    key={rn.id}
                    className={`list-row ${mode === "runner" && activeRunner?.id === rn.id ? "active" : ""}`}
                    style={{ padding: "8px 10px" }}
                    onClick={() => {
                      setMode("runner");
                      if (rn.id !== selectedRunnerID) {
                        setSelectedRunnerID(rn.id);
                        setRunnerValues({});
                      }
                    }}
                  >
                    <div className="list-row-title" style={{ fontSize: 12.5 }}>
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                        <Terminal size={12} />
                        {rn.name}
                      </span>
                    </div>
                    <div className="list-row-meta">{rn.category}</div>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Column 2: Dynamic Schema Form */}
      <div className="studio-col" style={{ padding: "20px 24px" }}>
        {mode === "recipe" && activeRecipe ? (
          <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
            <div>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                <h2 style={{ fontSize: 16, fontWeight: 600, letterSpacing: "-0.02em" }}>
                  {activeRecipe.schema.name}
                </h2>
                <button
                  className="btn ghost sm"
                  onClick={() => setSaveVariantOpen((v) => !v)}
                >
                  <BookmarkPlus size={13} />
                  另存变体
                </button>
              </div>
              {activeRecipe.schema.description && (
                <div className="caption" style={{ marginTop: 4 }}>
                  {activeRecipe.schema.description}
                </div>
              )}
            </div>

            {saveVariantOpen && (
              <div className="panel panel-pad" style={{ display: "flex", gap: 8, alignItems: "center", background: "var(--bg-subtle)" }}>
                <input
                  className="input"
                  placeholder="变体名称，如：暖调杂志封面"
                  value={variantName}
                  onChange={(e) => setVariantName(e.target.value)}
                />
                <button className="btn primary sm" onClick={handleSaveVariant}>
                  保存
                </button>
              </div>
            )}

            {/* Target Project & Lineage Pill */}
            <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <select
                className="select"
                value={activeProjectSlug}
                onChange={(e) => onSelectProject(e.target.value)}
              >
                <option value="">归档至默认输出目录（不绑定项目）</option>
                {projects.map((p) => (
                  <option key={p.slug} value={p.slug}>
                    项目：{p.name} ({p.slug})
                  </option>
                ))}
              </select>
              {sourceAssetID && (
                <button className="btn sm" onClick={onClearSourceAsset} title="清除血缘源头关联">
                  源头：{sourceAssetID.slice(-6)} ×
                </button>
              )}
            </div>

            <DynamicForm
              schema={activeRecipe.schema}
              values={values}
              onChange={onChangeValues}
              loras={loras}
              dynamicOptions={dynamicOptions}
              onRefreshOptions={handleRefreshFieldOptions}
              fileURL={fileURL}
              onNotify={onNotify}
            />

            <div style={{ paddingTop: 8, display: "flex", gap: 8 }}>
              <button className="btn primary" style={{ flex: 1, height: 38 }} onClick={handleRun} title="Ctrl+Enter">
                <Play size={14} />
                运行配方
              </button>
              {running && (
                <button
                  className="btn danger"
                  style={{ height: 38 }}
                  onClick={() => HopperService.cancelJob(running.id)}
                >
                  <Square size={13} />
                  中断
                </button>
              )}
            </div>
          </div>
        ) : mode === "runner" && activeRunner ? (
          <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
            <div>
              <h2 style={{ fontSize: 16, fontWeight: 600 }}>{activeRunner.name}</h2>
              {activeRunner.description && <div className="caption" style={{ marginTop: 4 }}>{activeRunner.description}</div>}
            </div>
            <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <select
                className="select"
                value={activeProjectSlug}
                onChange={(e) => onSelectProject(e.target.value)}
              >
                <option value="">归档至默认输出目录（不绑定项目）</option>
                {projects.map((p) => (
                  <option key={p.slug} value={p.slug}>
                    项目：{p.name} ({p.slug})
                  </option>
                ))}
              </select>
              {sourceAssetID && (
                <button className="btn sm" onClick={onClearSourceAsset} title="清除血缘源头关联">
                  源头：{sourceAssetID.slice(-6)} ×
                </button>
              )}
            </div>
            <DynamicForm
              schema={runnerToSchema(activeRunner)}
              values={runnerValues}
              onChange={setRunnerValues}
              loras={loras}
              fileURL={fileURL}
              onNotify={onNotify}
            />
            <div style={{ paddingTop: 8, display: "flex", gap: 8 }}>
              <button className="btn primary" style={{ flex: 1, height: 38 }} onClick={handleRun} title="Ctrl+Enter">
                <Play size={14} />
                运行外部引擎
              </button>
              {running && (
                <button
                  className="btn danger"
                  style={{ height: 38 }}
                  onClick={() => HopperService.cancelJob(running.id)}
                >
                  <Square size={13} />
                  中断
                </button>
              )}
            </div>
          </div>
        ) : (
          <div className="empty-state">未加载配方</div>
        )}
      </div>

      {/* Column 3: Live Stage & ComfyUI WS Stream */}
      <div className="studio-col studio-stage" style={{ padding: "20px 24px" }}>
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <span className="section-title">实时画布</span>
          {running ? (
            <span className="tag warn num">
              {running.max_steps
                ? `Step ${running.step || 0} / ${running.max_steps}`
                : `${running.percent}%`}
            </span>
          ) : latestDone ? (
            <span className="caption num">
              {latestDone.elapsed_sec ? `${latestDone.elapsed_sec.toFixed(1)}s` : ""}
              {latestDone.seed ? ` · Seed ${latestDone.seed}` : ""}
            </span>
          ) : null}
        </div>

        {running && (
          <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <span style={{ fontSize: 13, fontWeight: 550 }}>{running.title}</span>
              <button
                className="btn danger sm"
                onClick={() => HopperService.cancelJob(running.id)}
              >
                <Square size={11} />
                中断
              </button>
            </div>
            <div className="progress-track">
              <div className="progress-fill" style={{ width: `${Math.max(4, running.percent)}%` }} />
            </div>
            <div className="caption">{running.stage}</div>
          </div>
        )}

        <div
          className="stage-frame"
          onContextMenu={(e) => {
            if (!stagePath || running) return;
            const items: ContextMenuItem[] = [];
            if (stageIsImage) {
              items.push({
                label: "在灯箱中查看大图",
                icon: <ImageIcon size={13} />,
                onSelect: () => onOpenLightbox(stagePath, latestDone?.title || "生成结果", "image"),
              });
            }
            items.push(
              {
                label: "在资源管理器中显示",
                icon: <FolderOpen size={13} />,
                onSelect: () => HopperService.revealInExplorer(stagePath),
              },
              {
                label: "用系统默认应用打开",
                icon: <ExternalLink size={13} />,
                onSelect: () => HopperService.openPath(stagePath),
              },
              {
                label: "复制文件路径",
                icon: <Copy size={13} />,
                onSelect: () => {
                  navigator.clipboard.writeText(stagePath).catch(() => {});
                  onNotify("已复制文件路径");
                },
              }
            );
            onOpenContextMenu(e, items);
          }}
        >
          {running?.preview_uri ? (
            <img src={running.preview_uri} alt="Live preview" />
          ) : stagePath ? (
            stageIsVideo ? (
              <video src={fileURL(stagePath)} controls loop />
            ) : stageIsAudio ? (
              <div className="empty-state" style={{ gap: 14 }}>
                <Music size={34} color="var(--accent-text)" />
                <div style={{ fontSize: 13.5, fontWeight: 550, color: "var(--text-primary)" }}>
                  {stagePath.split(/[\\/]/).pop()}
                </div>
                <audio src={fileURL(stagePath)} controls style={{ width: "min(360px, 88%)" }} />
              </div>
            ) : stageIs3D ? (
              <div className="empty-state" style={{ gap: 12 }}>
                <Box size={34} color="var(--accent-text)" />
                <div style={{ fontSize: 13.5, fontWeight: 550, color: "var(--text-primary)" }}>
                  3D 网格已生成：{stagePath.split(/[\\/]/).pop()}
                </div>
                <div style={{ display: "flex", gap: 8 }}>
                  <button className="btn primary sm" onClick={() => HopperService.openPath(stagePath)}>
                    <ExternalLink size={12} />
                    用系统 3D 查看器打开
                  </button>
                  <button className="btn sm" onClick={() => HopperService.revealInExplorer(stagePath)}>
                    <FolderOpen size={12} />
                    定位文件
                  </button>
                </div>
              </div>
            ) : (
              <img
                src={fileURL(stagePath)}
                alt="Latest output"
                style={{ cursor: "zoom-in" }}
                onClick={() =>
                  onOpenLightbox(stagePath, latestDone?.title || "生成结果", "image")
                }
              />
            )
          ) : (
            <div className="empty-state">
              <ImageIcon size={28} />
              <div style={{ fontSize: 13.5, fontWeight: 500, color: "var(--text-primary)" }}>
                准备就绪
              </div>
              <div className="caption muted" style={{ maxWidth: 280 }}>
                运行任意 ComfyUI 配方或外部引擎后，此处将实时显示采样步数、预览帧或成片。
              </div>
            </div>
          )}
        </div>

        {stagePath && !running && (
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
            <span className="caption code-text muted" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
              {stagePath.split(/[\\/]/).pop()}
            </span>
            <div style={{ display: "flex", gap: 6 }}>
              {stageIsImage && (
                <>
                  {quickUpscaleRecipe && (
                    <button
                      className="btn sm"
                      onClick={() => {
                        onSelectRecipe(quickUpscaleRecipe.schema.id);
                        onChangeValues({ input_image: stagePath });
                      }}
                    >
                      <ArrowRight size={12} />
                      高清放大
                    </button>
                  )}
                  {quickEditRecipe && (
                    <button
                      className="btn sm"
                      onClick={() => {
                        onSelectRecipe(quickEditRecipe.schema.id);
                        onChangeValues({ input_image: stagePath });
                      }}
                    >
                      <ArrowRight size={12} />
                      改图
                    </button>
                  )}
                  {quickUpscaleRunner && (
                    <button
                      className="btn sm"
                      onClick={() => {
                        setMode("runner");
                        setSelectedRunnerID(quickUpscaleRunner.id);
                        setRunnerValues({ input_image: stagePath });
                      }}
                    >
                      <ArrowRight size={12} />
                      外部超分
                    </button>
                  )}
                </>
              )}
              <button
                className="btn sm"
                onClick={() => HopperService.revealInExplorer(stagePath)}
              >
                <FolderOpen size={12} />
                定位
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
