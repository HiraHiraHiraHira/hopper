import React, { useEffect, useState } from "react";
import {
  ArrowRight,
  Columns2,
  Copy,
  FolderOpen,
  GitBranch,
  RotateCcw,
  Star,
  Trash2,
  X,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import {
  HopperService,
  type Asset,
  type LineageInfo,
  type PNGMetaInfo,
  type Recipe,
} from "../mygo";
import { defaultRecipeID, findRecipeByCapability } from "../utils/recipeMatch";
import { isEditableTarget } from "../utils/keyboard";

export interface LightboxTarget {
  path: string;
  title: string;
  kind: string; // "image" | "video" | "audio" | "reference"
  starred?: boolean;
  projectSlug?: string;
  asset?: Asset;
  compareCandidates?: { path: string; title: string }[];
}

interface LightboxModalProps {
  target: LightboxTarget;
  recipes: Recipe[];
  fileURL: (p: string) => string;
  onClose: () => void;
  onNavigateAsset?: (asset: Asset) => void;
  onNavigateCandidate?: (c: { path: string; title: string }) => void;
  onToggleStar?: (path: string, asset?: Asset) => Promise<boolean>;
  onUpdateStage?: (slug: string, asset: Asset, stage: string) => Promise<void>;
  onDelete?: (path: string, projectSlug?: string, assetID?: string) => Promise<void>;
  onSendToStudio: (opts: {
    recipeID?: string;
    params?: Record<string, unknown>;
    inputImage?: string;
    projectSlug?: string;
    sourceAssetID?: string;
  }) => void;
  onNotify: (msg: string) => void;
}

const STAGES = [
  { key: "reference", label: "参考图" },
  { key: "draft", label: "草稿" },
  { key: "selected", label: "入选" },
  { key: "final", label: "定稿" },
];

export const LightboxModal: React.FC<LightboxModalProps> = ({
  target,
  recipes,
  fileURL,
  onClose,
  onNavigateAsset,
  onNavigateCandidate,
  onToggleStar,
  onUpdateStage,
  onDelete,
  onSendToStudio,
  onNotify,
}) => {
  const [zoom1x, setZoom1x] = useState(false);
  const [compareOpen, setCompareOpen] = useState(false);
  const [comparePath, setComparePath] = useState("");
  const [sliderPct, setSliderPct] = useState(50);
  const [meta, setMeta] = useState<PNGMetaInfo | null>(null);
  const [lineage, setLineage] = useState<LineageInfo | null>(null);
  const [starred, setStarred] = useState(Boolean(target.starred ?? target.asset?.starred));
  const [stage, setStage] = useState(target.asset?.stage ?? "draft");

  const isImage = target.kind === "image" || target.kind === "reference";

  useEffect(() => {
    setZoom1x(false);
    setCompareOpen(false);
    setComparePath("");
    setStarred(Boolean(target.starred ?? target.asset?.starred));
    setStage(target.asset?.stage ?? "draft");
    setMeta(null);
    setLineage(null);

    if (isImage) {
      HopperService.parsePNGMetadata(target.path).then(setMeta).catch(() => {});
    }
    if (target.projectSlug && target.asset?.id) {
      HopperService.getAssetLineage(target.projectSlug, target.asset.id)
        .then((lin) => {
          setLineage(lin);
          if (lin.ancestors.length > 0) {
            const parent = lin.ancestors[lin.ancestors.length - 1];
            if (parent.kind === "image" || parent.kind === "reference") {
              setComparePath(parent.path);
            }
          }
        })
        .catch(() => {});
    }
  }, [target.path, target.projectSlug, target.asset?.id]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        onClose();
        return;
      }
      // 单键快捷键：输入框聚焦时不触发，避免与打字/光标移动冲突
      if (isEditableTarget(e.target) || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
        const list = target.compareCandidates || [];
        if (list.length < 2 || !onNavigateCandidate) return;
        const idx = list.findIndex((c) => c.path === target.path);
        if (idx < 0) return;
        const next = list[(idx + (e.key === "ArrowRight" ? 1 : -1) + list.length) % list.length];
        onNavigateCandidate(next);
      } else if ((e.key === "c" || e.key === "C") && isImage) {
        if (!compareOpen && !comparePath && target.compareCandidates?.length) {
          const alt = target.compareCandidates.find((c) => c.path !== target.path);
          if (alt) setComparePath(alt.path);
        }
        setCompareOpen((c) => !c);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose, target.path, target.compareCandidates, onNavigateCandidate, isImage, compareOpen, comparePath]);

  const effectivePrompt =
    (target.asset?.params?.prompt as string) || meta?.prompt || "";
  const effectiveSeed =
    target.asset?.seed && target.asset.seed > 0
      ? target.asset.seed
      : meta?.seed && meta.seed > 0
      ? meta.seed
      : undefined;

  return (
    <div className="lightbox-backdrop" role="dialog" aria-modal="true">
      <div className="lightbox-stage">
        <div className="lightbox-toolbar">
          <div style={{ display: "flex", alignItems: "center", gap: 10, minWidth: 0 }}>
            <span style={{ fontWeight: 550, fontSize: 13.5, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
              {target.title}
            </span>
            {meta?.width && meta?.height ? (
              <span className="media-pill num">
                {meta.width}×{meta.height}
              </span>
            ) : null}
          </div>
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            {isImage && (
              <>
                <button
                  className="btn sm"
                  onClick={() => setZoom1x((z) => !z)}
                >
                  {zoom1x ? <ZoomOut size={13} /> : <ZoomIn size={13} />}
                  {zoom1x ? "适应窗口" : "1:1 像素"}
                </button>
                <button
                  className={`btn sm ${compareOpen ? "primary" : ""}`}
                  onClick={() => {
                    if (!compareOpen && !comparePath && target.compareCandidates?.length) {
                      const alt = target.compareCandidates.find((c) => c.path !== target.path);
                      if (alt) setComparePath(alt.path);
                    }
                    setCompareOpen((c) => !c);
                  }}
                >
                  <Columns2 size={13} />
                  对比滑块
                </button>
              </>
            )}
            <button className="btn sm" onClick={onClose}>
              <X size={14} />
              关闭
            </button>
          </div>
        </div>

        <div className={`lightbox-canvas ${zoom1x && !compareOpen ? "zoom-1x" : ""}`}>
          {isImage && compareOpen && comparePath ? (
            <div style={{ display: "flex", flexDirection: "column", alignItems: "center", gap: 12 }}>
              <div className="compare-box">
                <img src={fileURL(comparePath)} alt="before" />
                <div
                  className="compare-after-layer"
                  style={{ clipPath: `inset(0 ${100 - sliderPct}% 0 0)` }}
                >
                  <img src={fileURL(target.path)} alt="after" />
                </div>
                <div
                  className="compare-divider"
                  style={{ left: `${sliderPct}%` }}
                />
              </div>
              <div style={{ width: 320, display: "flex", alignItems: "center", gap: 10 }}>
                <span className="media-pill">当前</span>
                <input
                  type="range"
                  className="range-input"
                  min={0}
                  max={100}
                  value={sliderPct}
                  onChange={(e) => setSliderPct(Number(e.target.value))}
                />
                <span className="media-pill">对照</span>
              </div>
            </div>
          ) : isImage ? (
            <img src={fileURL(target.path)} alt={target.title} />
          ) : target.kind === "video" ? (
            <video src={fileURL(target.path)} controls autoPlay loop />
          ) : (
            <audio src={fileURL(target.path)} controls />
          )}
        </div>
      </div>

      <aside className="lightbox-aside">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <span className="section-title">资产详情与血缘</span>
          <div style={{ display: "flex", gap: 6 }}>
            <button
              className="btn sm"
              onClick={async () => {
                if (onToggleStar) {
                  const next = await onToggleStar(target.path, target.asset);
                  setStarred(next);
                }
              }}
            >
              <Star size={13} fill={starred ? "currentColor" : "none"} />
              {starred ? "已精选" : "精选"}
            </button>
            <button
              className="btn sm"
              onClick={() => HopperService.revealInExplorer(target.path)}
              title="在资源管理器中显示"
            >
              <FolderOpen size={13} />
            </button>
          </div>
        </div>

        {/* Stage selector when inside a Project */}
        {target.projectSlug && target.asset && (
          <div>
            <div className="field-label">分镜阶段</div>
            <div className="pill-row">
              {STAGES.map((st) => (
                <button
                  key={st.key}
                  className={`filter-pill ${stage === st.key ? "active" : ""}`}
                  onClick={async () => {
                    setStage(st.key);
                    await onUpdateStage?.(target.projectSlug!, target.asset!, st.key);
                  }}
                >
                  {st.label}
                </button>
              ))}
            </div>
          </div>
        )}

        {/* Compare source selector */}
        {isImage && compareOpen && (
          <div>
            <div className="field-label">对照图片（默认匹配血缘源图）</div>
            <select
              className="select"
              value={comparePath}
              onChange={(e) => setComparePath(e.target.value)}
            >
              <option value="">选择对比图片...</option>
              {lineage?.ancestors.map((a) => (
                <option key={a.id} value={a.path}>
                  [源头] {a.title}
                </option>
              ))}
              {(target.compareCandidates || [])
                .filter((c) => c.path !== target.path)
                .slice(0, 30)
                .map((c) => (
                  <option key={c.path} value={c.path}>
                    {c.title}
                  </option>
                ))}
            </select>
          </div>
        )}

        {/* Next-step creative handoff actions (resolved dynamically by recipe capability) */}
        {isImage && (() => {
          const styleRecipe = findRecipeByCapability(recipes, "edit", {
            requireImage: true,
            preferTag: "style",
          });
          const editRecipe =
            findRecipeByCapability(recipes, "edit", {
              requireImage: true,
              excludeID: styleRecipe?.schema.id,
            }) || styleRecipe;
          const upscaleRecipe = findRecipeByCapability(recipes, "upscale", {
            requireImage: true,
          });
          const videoRecipe = findRecipeByCapability(recipes, "video", {
            requireImage: true,
          });
          const reproduceID = target.asset?.recipe_id || defaultRecipeID(recipes);

          return (
            <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              <div className="field-label">送入下一工序（自动记录血缘）</div>
              <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 6 }}>
                {styleRecipe && (
                  <button
                    className="btn sm"
                    onClick={() => {
                      onClose();
                      onSendToStudio({
                        recipeID: styleRecipe.schema.id,
                        inputImage: target.path,
                        projectSlug: target.projectSlug,
                        sourceAssetID: target.asset?.id,
                      });
                    }}
                  >
                    <ArrowRight size={12} />
                    风格迁移
                  </button>
                )}
                {editRecipe && (
                  <button
                    className="btn sm"
                    onClick={() => {
                      onClose();
                      onSendToStudio({
                        recipeID: editRecipe.schema.id,
                        inputImage: target.path,
                        projectSlug: target.projectSlug,
                        sourceAssetID: target.asset?.id,
                      });
                    }}
                  >
                    <ArrowRight size={12} />
                    指令改图
                  </button>
                )}
                {upscaleRecipe && (
                  <button
                    className="btn sm"
                    onClick={() => {
                      onClose();
                      onSendToStudio({
                        recipeID: upscaleRecipe.schema.id,
                        inputImage: target.path,
                        projectSlug: target.projectSlug,
                        sourceAssetID: target.asset?.id,
                      });
                    }}
                  >
                    <ArrowRight size={12} />
                    高清放大
                  </button>
                )}
                {videoRecipe && (
                  <button
                    className="btn sm"
                    onClick={() => {
                      onClose();
                      onSendToStudio({
                        recipeID: videoRecipe.schema.id,
                        inputImage: target.path,
                        projectSlug: target.projectSlug,
                        sourceAssetID: target.asset?.id,
                      });
                    }}
                  >
                    <ArrowRight size={12} />
                    生成视频
                  </button>
                )}
              </div>
              {(target.asset?.recipe_id || effectivePrompt) && reproduceID && (
                <button
                  className="btn primary sm"
                  onClick={() => {
                    onClose();
                    onSendToStudio({
                      recipeID: reproduceID,
                      params: target.asset?.params || {
                        prompt: effectivePrompt,
                        seed: effectiveSeed ?? -1,
                      },
                      projectSlug: target.projectSlug,
                    });
                  }}
                >
                  <RotateCcw size={12} />
                  复现参数到创作台
                </button>
              )}
            </div>
          );
        })()}

        {/* Asset Lineage Trail */}
        {lineage && (lineage.ancestors.length > 0 || lineage.children.length > 0) && (
          <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
            <div className="field-label">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                <GitBranch size={13} />
                生成血缘链
              </span>
            </div>
            {lineage.ancestors.map((anc) => (
              <button
                key={anc.id}
                className="lineage-node"
                onClick={() => onNavigateAsset?.(anc)}
              >
                <img className="lineage-thumb" src={fileURL(anc.path)} alt={anc.title} />
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: 12, fontWeight: 500, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {anc.title}
                  </div>
                  <div className="caption muted">源头 · {anc.recipe_id || anc.stage}</div>
                </div>
              </button>
            ))}
            <div className="lineage-node current">
              <img className="lineage-thumb" src={fileURL(lineage.asset.path)} alt={lineage.asset.title} />
              <div style={{ minWidth: 0, flex: 1 }}>
                <div style={{ fontSize: 12, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                  {lineage.asset.title}
                </div>
                <div className="caption">当前 · {lineage.asset.recipe_id || lineage.asset.stage}</div>
              </div>
            </div>
            {lineage.children.map((ch) => (
              <button
                key={ch.id}
                className="lineage-node"
                onClick={() => onNavigateAsset?.(ch)}
              >
                <img className="lineage-thumb" src={fileURL(ch.path)} alt={ch.title} />
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: 12, fontWeight: 500, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {ch.title}
                  </div>
                  <div className="caption muted">衍生 · {ch.recipe_id || ch.stage}</div>
                </div>
              </button>
            ))}
          </div>
        )}

        {/* Recipe & PNG Metadata */}
        <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
          <div className="field-label">
            <span>参数元数据</span>
            {effectivePrompt && (
              <button
                className="btn ghost sm"
                onClick={() => {
                  navigator.clipboard.writeText(effectivePrompt).catch(() => {});
                  onNotify("已复制提示词");
                }}
              >
                <Copy size={12} />
                复制提示词
              </button>
            )}
          </div>
          <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 6 }}>
            {target.asset?.recipe_id && (
              <div className="caption">
                配方：<span className="code-text">{target.asset.recipe_id}</span>
              </div>
            )}
            {target.asset?.created_by && (
              <div className="caption">
                来源：<span className="code-text">{target.asset.created_by}</span>
              </div>
            )}
            {effectiveSeed && (
              <div className="caption">
                Seed：<span className="code-text">{effectiveSeed}</span>
              </div>
            )}
            {meta?.model && (
              <div className="caption">
                模型：<span className="code-text">{meta.model}</span>
              </div>
            )}
            {meta?.loras && meta.loras.length > 0 && (
              <div className="caption">
                LoRA：<span className="code-text">{meta.loras.join(", ")}</span>
              </div>
            )}
            {effectivePrompt ? (
              <div className="caption selectable" style={{ color: "var(--text-primary)", marginTop: 4, lineHeight: 1.55 }}>
                {effectivePrompt}
              </div>
            ) : (
              <div className="caption muted">无嵌入提示词元数据</div>
            )}
          </div>
        </div>

        <div style={{ marginTop: "auto", paddingTop: 12, borderTop: "1px solid var(--border-subtle)", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
          <span className="caption muted code-text" style={{ maxWidth: 210, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
            {target.path}
          </span>
          {onDelete && (
            <button
              className="btn danger sm"
              onClick={async () => {
                await onDelete(target.path, target.projectSlug, target.asset?.id);
                onClose();
              }}
            >
              <Trash2 size={12} />
              删除
            </button>
          )}
        </div>
      </aside>
    </div>
  );
};
