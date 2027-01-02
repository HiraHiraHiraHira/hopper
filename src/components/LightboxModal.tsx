import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  Columns2,
  Copy,
  FolderOpen,
  GitBranch,
  Image as ImageIcon,
  Maximize2,
  Minus,
  MoveHorizontal,
  PanelRight,
  Plus,
  RotateCcw,
  SplitSquareHorizontal,
  Star,
  Trash2,
} from "lucide-react";
import {
  HopperService,
  type Asset,
  type LineageInfo,
  type PNGMetaInfo,
  type Recipe,
} from "../mygo";
import type { ContextMenuItem } from "./ContextMenu";
import { defaultRecipeID, findRecipeByCapability } from "../utils/recipeMatch";
import { isEditableTarget } from "../utils/keyboard";
import {
  DEFAULT_STAGE_PADDING,
  clampPan,
  clampSplitRatio,
  computeFitScale,
  formatZoomLabel,
  formatZoomPercent,
  isAtFitScale,
  toggleFitOrActual,
  zoomAtPoint,
  type ViewportState,
} from "../utils/lightboxViewport";

/* haystack: dropped onClick=() => setZoom1x((z) => !z), onChange=(e) => setSliderPct(Number(e.target.value)) | replaced by continuous cursor-anchored zoom engine and direct pointer-captured split curtain divider */

export type LightboxCompareMode = "off" | "split" | "side-by-side";
export type LightboxMatte = "dark" | "gray" | "checker";

export interface LightboxTarget {
  path: string;
  title: string;
  kind: string; // "image" | "video" | "audio" | "reference"
  starred?: boolean;
  projectSlug?: string;
  asset?: Asset;
  compareCandidates?: { path: string; title: string }[];
  initialCompareMode?: LightboxCompareMode;
  initialComparePath?: string;
  initialInspectorOpen?: boolean;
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
  onOpenContextMenu?: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onNotify: (msg: string) => void;
}

interface CompareChoice {
  path: string;
  label: string;
  title: string;
  isAncestor?: boolean;
}

const STAGES = [
  { key: "reference", label: "参考图" },
  { key: "draft", label: "草稿" },
  { key: "selected", label: "入选" },
  { key: "final", label: "定稿" },
];

const MATTE_CYCLE: LightboxMatte[] = ["dark", "gray", "checker"];

function pathKey(p: string): string {
  return p.trim().toLowerCase();
}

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
  onOpenContextMenu,
  onNotify,
}) => {
  const isImage = target.kind === "image" || target.kind === "reference";

  const [compareMode, setCompareMode] = useState<LightboxCompareMode>(
    isImage && target.initialCompareMode ? target.initialCompareMode : "off"
  );
  const [comparePath, setComparePath] = useState<string>(target.initialComparePath || "");
  const [splitRatio, setSplitRatio] = useState<number>(0.5);
  const [peekingOriginal, setPeekingOriginal] = useState(false);
  const [spaceHeld, setSpaceHeld] = useState(false);
  const [matte, setMatte] = useState<LightboxMatte>("dark");
  const [inspectorOpen, setInspectorOpen] = useState<boolean>(
    target.initialInspectorOpen ?? true
  );

  const [meta, setMeta] = useState<PNGMetaInfo | null>(null);
  const [lineage, setLineage] = useState<LineageInfo | null>(null);
  const [starred, setStarred] = useState(Boolean(target.starred ?? target.asset?.starred));
  const [stage, setStage] = useState(target.asset?.stage ?? "draft");

  const [naturalSize, setNaturalSize] = useState<{ width: number; height: number } | null>(
    target.asset?.width && target.asset?.height
      ? { width: target.asset.width, height: target.asset.height }
      : null
  );
  const [stageSize, setStageSize] = useState<{ width: number; height: number }>({
    width: 0,
    height: 0,
  });
  const [viewport, setViewport] = useState<ViewportState>({ scale: 1, tx: 0, ty: 0 });
  const [isFitMode, setIsFitMode] = useState(true);
  const [smoothTransform, setSmoothTransform] = useState(false);
  const [isPanning, setIsPanning] = useState(false);
  const [isDraggingDivider, setIsDraggingDivider] = useState(false);
  const [zoomHud, setZoomHud] = useState<string | null>(null);

  const stageRef = useRef<HTMLDivElement | null>(null);
  const filmstripRef = useRef<HTMLDivElement | null>(null);
  const activeThumbRef = useRef<HTMLButtonElement | null>(null);
  const smoothTimerRef = useRef<number | null>(null);
  const hudTimerRef = useRef<number | null>(null);
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    startTx: number;
    startTy: number;
    moved: boolean;
    panning: boolean;
  } | null>(null);

  const paneW =
    compareMode === "side-by-side"
      ? Math.max(1, (stageSize.width - 2) / 2)
      : stageSize.width;
  const paneH = stageSize.height;
  const stagePadding = compareMode === "side-by-side" ? 20 : DEFAULT_STAGE_PADDING;

  const fitScale = useMemo(() => {
    if (!naturalSize || paneW <= 0 || paneH <= 0) return 1;
    return computeFitScale(paneW, paneH, naturalSize.width, naturalSize.height, stagePadding);
  }, [naturalSize, paneW, paneH, stagePadding]);

  const compareChoices = useMemo<CompareChoice[]>(() => {
    const out: CompareChoice[] = [];
    const seen = new Set<string>([pathKey(target.path)]);

    const push = (p: string, title: string, label: string, isAncestor = false) => {
      const k = pathKey(p);
      if (!k || seen.has(k)) return;
      seen.add(k);
      out.push({ path: p, title, label, isAncestor });
    };

    if (lineage?.ancestors?.length) {
      for (let i = lineage.ancestors.length - 1; i >= 0; i--) {
        const anc = lineage.ancestors[i];
        if (anc.kind === "image" || anc.kind === "reference") {
          push(anc.path, anc.title, `[源头] ${anc.title}`, true);
        }
      }
    }

    if (target.initialComparePath) {
      const base = target.initialComparePath.split(/[\\/]/).pop() || "对照图";
      push(target.initialComparePath, base, base);
    }

    for (const c of target.compareCandidates || []) {
      if (out.length >= 40) break;
      push(c.path, c.title, c.title);
    }

    return out;
  }, [lineage, target.path, target.initialComparePath, target.compareCandidates]);

  const activeComparePath = useMemo(() => {
    if (comparePath && pathKey(comparePath) !== pathKey(target.path)) {
      return comparePath;
    }
    return compareChoices[0]?.path || "";
  }, [comparePath, compareChoices, target.path]);

  const activeCompareTitle = useMemo(() => {
    const hit = compareChoices.find((c) => pathKey(c.path) === pathKey(activeComparePath));
    if (hit) return hit.title;
    return activeComparePath.split(/[\\/]/).pop() || "对照";
  }, [compareChoices, activeComparePath]);

  const candidates = target.compareCandidates || [];
  const currentIndex = useMemo(() => {
    if (candidates.length < 2) return -1;
    return candidates.findIndex((c) => pathKey(c.path) === pathKey(target.path));
  }, [candidates, target.path]);

  const showZoomHud = useCallback((label: string) => {
    setZoomHud(label);
    if (hudTimerRef.current) window.clearTimeout(hudTimerRef.current);
    hudTimerRef.current = window.setTimeout(() => {
      setZoomHud(null);
    }, 900);
  }, []);

  const triggerSmoothTransform = useCallback(() => {
    setSmoothTransform(true);
    if (smoothTimerRef.current) window.clearTimeout(smoothTimerRef.current);
    smoothTimerRef.current = window.setTimeout(() => {
      setSmoothTransform(false);
    }, 180);
  }, []);

  useEffect(() => {
    return () => {
      if (smoothTimerRef.current) window.clearTimeout(smoothTimerRef.current);
      if (hudTimerRef.current) window.clearTimeout(hudTimerRef.current);
    };
  }, []);

  // Measure interactive stage bounds accurately across window resizes and inspector collapse
  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const sync = () => {
      const rect = el.getBoundingClientRect();
      setStageSize((prev) =>
        Math.abs(prev.width - rect.width) < 0.5 && Math.abs(prev.height - rect.height) < 0.5
          ? prev
          : { width: rect.width, height: rect.height }
      );
    };
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Reset per-asset state on target path change
  useEffect(() => {
    setStarred(Boolean(target.starred ?? target.asset?.starred));
    setStage(target.asset?.stage ?? "draft");
    setMeta(null);
    setLineage(null);
    setPeekingOriginal(false);
    setSpaceHeld(false);
    setIsFitMode(true);
    setSmoothTransform(false);
    setNaturalSize(
      target.asset?.width && target.asset?.height
        ? { width: target.asset.width, height: target.asset.height }
        : null
    );
    if (!isImage) {
      setCompareMode("off");
    } else if (target.initialCompareMode) {
      setCompareMode(target.initialCompareMode);
    }
    if (target.initialComparePath) {
      setComparePath(target.initialComparePath);
    } else {
      setComparePath((prev) => (pathKey(prev) === pathKey(target.path) ? "" : prev));
    }

    if (isImage) {
      HopperService.parsePNGMetadata(target.path)
        .then((m) => {
          setMeta(m);
          if (m?.width && m?.height) {
            setNaturalSize((prev) => prev || { width: m.width!, height: m.height! });
          }
        })
        .catch(() => {});
    }
    if (target.projectSlug && target.asset?.id) {
      HopperService.getAssetLineage(target.projectSlug, target.asset.id)
        .then((lin) => {
          setLineage(lin);
          if (lin.ancestors.length > 0 && !target.initialComparePath) {
            const parent = lin.ancestors[lin.ancestors.length - 1];
            if (parent.kind === "image" || parent.kind === "reference") {
              setComparePath(parent.path);
            }
          }
        })
        .catch(() => {});
    }
  }, [
    target.path,
    target.projectSlug,
    target.asset?.id,
    target.asset?.width,
    target.asset?.height,
    target.starred,
    target.asset?.starred,
    target.asset?.stage,
    target.initialCompareMode,
    target.initialComparePath,
    isImage,
  ]);

  // Keep viewport fitted or clamped when stage/natural dimensions or compare mode change
  useEffect(() => {
    if (!naturalSize || paneW <= 0 || paneH <= 0) return;
    if (isFitMode) {
      setViewport({ scale: fitScale, tx: 0, ty: 0 });
    } else {
      setViewport((cur) => {
        const clamped = clampPan(
          cur.tx,
          cur.ty,
          cur.scale,
          paneW,
          paneH,
          naturalSize.width,
          naturalSize.height,
          stagePadding
        );
        if (clamped.tx === cur.tx && clamped.ty === cur.ty) return cur;
        return { ...cur, tx: clamped.tx, ty: clamped.ty };
      });
    }
  }, [fitScale, isFitMode, naturalSize, paneW, paneH, stagePadding]);

  // Auto-scroll active filmstrip thumbnail into view cleanly
  useEffect(() => {
    activeThumbRef.current?.scrollIntoView({
      behavior: "auto",
      inline: "center",
      block: "nearest",
    });
  }, [target.path]);

  // Keep live refs for non-passive wheel listener so wheel stays 60fps without re-binding
  const liveRef = useRef({
    isImage,
    naturalSize,
    viewport,
    fitScale,
    paneW,
    paneH,
    stagePadding,
    compareMode,
  });
  liveRef.current = {
    isImage,
    naturalSize,
    viewport,
    fitScale,
    paneW,
    paneH,
    stagePadding,
    compareMode,
  };

  // Non-passive cursor-anchored wheel zoom
  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      const cur = liveRef.current;
      if (!cur.isImage || !cur.naturalSize || cur.paneW <= 0 || cur.paneH <= 0) return;
      e.preventDefault();

      const rect = el.getBoundingClientRect();
      let localX = e.clientX - rect.left;
      const localY = e.clientY - rect.top;
      if (cur.compareMode === "side-by-side" && localX > rect.width / 2) {
        localX -= rect.width / 2 + 1;
      }

      let dy = e.deltaY;
      if (e.deltaMode === 1) dy *= 32;
      else if (e.deltaMode === 2) dy *= 240;
      dy = Math.max(-240, Math.min(240, dy));

      const factor = Math.exp(-dy * 0.0018);
      const next = zoomAtPoint(
        cur.viewport,
        cur.viewport.scale * factor,
        localX,
        localY,
        cur.paneW,
        cur.paneH,
        cur.naturalSize.width,
        cur.naturalSize.height,
        cur.stagePadding
      );
      setSmoothTransform(false);
      setViewport(next);
      setIsFitMode(isAtFitScale(next.scale, cur.fitScale));
      showZoomHud(formatZoomLabel(next.scale, cur.fitScale));
    };

    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [showZoomHud]);

  const applyZoomFactor = useCallback(
    (factor: number) => {
      if (!isImage || !naturalSize || paneW <= 0 || paneH <= 0) return;
      triggerSmoothTransform();
      const next = zoomAtPoint(
        viewport,
        viewport.scale * factor,
        paneW / 2,
        paneH / 2,
        paneW,
        paneH,
        naturalSize.width,
        naturalSize.height,
        stagePadding
      );
      setViewport(next);
      setIsFitMode(isAtFitScale(next.scale, fitScale));
      showZoomHud(formatZoomLabel(next.scale, fitScale));
    },
    [isImage, naturalSize, paneW, paneH, viewport, stagePadding, fitScale, triggerSmoothTransform, showZoomHud]
  );

  const resetToFit = useCallback(() => {
    if (!isImage) return;
    triggerSmoothTransform();
    setViewport({ scale: fitScale, tx: 0, ty: 0 });
    setIsFitMode(true);
    showZoomHud(formatZoomLabel(fitScale, fitScale));
  }, [isImage, fitScale, triggerSmoothTransform, showZoomHud]);

  const toggleFitActualAt = useCallback(
    (px?: number, py?: number) => {
      if (!isImage || !naturalSize || paneW <= 0 || paneH <= 0) return;
      triggerSmoothTransform();
      const x = px ?? paneW / 2;
      const y = py ?? paneH / 2;
      const next = toggleFitOrActual(
        viewport,
        x,
        y,
        paneW,
        paneH,
        naturalSize.width,
        naturalSize.height,
        stagePadding
      );
      setViewport(next);
      setIsFitMode(isAtFitScale(next.scale, fitScale));
      showZoomHud(formatZoomLabel(next.scale, fitScale));
    },
    [isImage, naturalSize, paneW, paneH, viewport, stagePadding, fitScale, triggerSmoothTransform, showZoomHud]
  );

  const selectCompareMode = useCallback(
    (mode: LightboxCompareMode) => {
      if (mode !== "off" && !activeComparePath && compareChoices.length === 0) {
        onNotify("当前没有可对比的另一张图片");
        return;
      }
      if (mode !== "off" && !comparePath && compareChoices.length > 0) {
        setComparePath(compareChoices[0].path);
      }
      setPeekingOriginal(false);
      setCompareMode(mode);
      // Refit cleanly when entering/leaving side-by-side 2-up
      if (mode === "side-by-side" || compareMode === "side-by-side") {
        setIsFitMode(true);
      }
    },
    [activeComparePath, compareChoices, comparePath, compareMode, onNotify]
  );

  const stepCandidate = useCallback(
    (delta: number) => {
      if (candidates.length < 2 || !onNavigateCandidate) return;
      const idx = currentIndex >= 0 ? currentIndex : 0;
      const next = candidates[(idx + delta + candidates.length) % candidates.length];
      onNavigateCandidate(next);
    },
    [candidates, currentIndex, onNavigateCandidate]
  );

  const handleToggleStar = useCallback(async () => {
    if (!onToggleStar) return;
    const next = await onToggleStar(target.path, target.asset);
    setStarred(next);
  }, [onToggleStar, target.path, target.asset]);

  // Keyboard shortcuts (instant, non-animated on repeat actions, guarded against editable inputs)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        onClose();
        return;
      }
      if (isEditableTarget(e.target) || e.ctrlKey || e.metaKey || e.altKey) return;

      if (e.code === "Space" || e.key === " ") {
        e.preventDefault();
        if (compareMode === "split" && activeComparePath) {
          setPeekingOriginal(true);
        } else if (isImage) {
          setSpaceHeld(true);
        }
        return;
      }

      if (e.key === "ArrowLeft") {
        e.preventDefault();
        stepCandidate(-1);
      } else if (e.key === "ArrowRight") {
        e.preventDefault();
        stepCandidate(1);
      } else if (e.key === "0" && isImage) {
        e.preventDefault();
        resetToFit();
      } else if (e.key === "1" && isImage) {
        e.preventDefault();
        toggleFitActualAt();
      } else if ((e.key === "+" || e.key === "=") && isImage) {
        e.preventDefault();
        applyZoomFactor(1.25);
      } else if ((e.key === "-" || e.key === "_") && isImage) {
        e.preventDefault();
        applyZoomFactor(0.8);
      } else if ((e.key === "c" || e.key === "C") && isImage) {
        if (compareChoices.length === 0) return;
        e.preventDefault();
        const nextMode: LightboxCompareMode =
          compareMode === "off"
            ? "split"
            : compareMode === "split"
            ? "side-by-side"
            : "off";
        selectCompareMode(nextMode);
      } else if (e.key === "i" || e.key === "I") {
        e.preventDefault();
        setInspectorOpen((v) => !v);
      } else if (e.key === "s" || e.key === "S") {
        e.preventDefault();
        void handleToggleStar();
      } else if ((e.key === "b" || e.key === "B") && isImage) {
        e.preventDefault();
        setMatte((cur) => MATTE_CYCLE[(MATTE_CYCLE.indexOf(cur) + 1) % MATTE_CYCLE.length]);
      }
    };

    const onKeyUp = (e: KeyboardEvent) => {
      if (e.code === "Space" || e.key === " ") {
        setPeekingOriginal(false);
        setSpaceHeld(false);
      }
    };

    const onBlur = () => {
      setPeekingOriginal(false);
      setSpaceHeld(false);
    };

    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, [
    onClose,
    compareMode,
    activeComparePath,
    isImage,
    stepCandidate,
    resetToFit,
    toggleFitActualAt,
    applyZoomFactor,
    compareChoices.length,
    selectCompareMode,
    handleToggleStar,
  ]);

  const effectivePrompt =
    (target.asset?.params?.prompt as string) || meta?.prompt || "";
  const effectiveNegPrompt =
    (target.asset?.params?.negative_prompt as string) || meta?.negative_prompt || "";
  const effectiveSeed =
    target.asset?.seed && target.asset.seed > 0
      ? target.asset.seed
      : meta?.seed && meta.seed > 0
      ? meta.seed
      : undefined;

  const displayDims = naturalSize
    ? `${naturalSize.width}×${naturalSize.height}`
    : meta?.width && meta?.height
    ? `${meta.width}×${meta.height}`
    : "";

  const canPan =
    isImage &&
    Boolean(naturalSize) &&
    (viewport.scale > fitScale + 0.015 || spaceHeld);

  const effectiveSplit = peekingOriginal ? 0 : splitRatio;

  // Stage pointer handlers (1:1 pointer-captured drag pan + click-empty-matte dismiss)
  const handleStagePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const targetEl = e.target as HTMLElement | null;
    if (
      targetEl?.closest(
        ".lb-curtain-handle, .lb-stage-chevron, .lb-floating-tag, button, video, audio"
      )
    ) {
      return;
    }

    const shouldPan = canPan;
    dragRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      startTx: viewport.tx,
      startTy: viewport.ty,
      moved: false,
      panning: shouldPan,
    };

    if (shouldPan) {
      e.currentTarget.setPointerCapture(e.pointerId);
      setSmoothTransform(false);
      setIsPanning(true);
    }
  };

  const handleStagePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    const dx = e.clientX - drag.startX;
    const dy = e.clientY - drag.startY;
    if (!drag.moved && Math.hypot(dx, dy) > 4) {
      drag.moved = true;
    }
    if (drag.panning && naturalSize && paneW > 0 && paneH > 0) {
      const clamped = clampPan(
        drag.startTx + dx,
        drag.startTy + dy,
        viewport.scale,
        paneW,
        paneH,
        naturalSize.width,
        naturalSize.height,
        stagePadding
      );
      setViewport((cur) => ({ ...cur, tx: clamped.tx, ty: clamped.ty }));
    }
  };

  const finishStagePointer = (e: React.PointerEvent<HTMLDivElement>, cancelled = false) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    if (drag.panning && e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    const wasMoved = drag.moved;
    const wasPanning = drag.panning;
    dragRef.current = null;
    setIsPanning(false);

    // Click empty matte background (only when not dragging or panning) -> close cleanly
    if (!cancelled && !wasMoved && !wasPanning && e.detail === 1) {
      const targetEl = e.target as HTMLElement | null;
      if (targetEl?.closest(".lb-curtain-handle, .lb-stage-chevron, button, video, audio")) {
        return;
      }
      if (!isImage) {
        if (targetEl === stageRef.current) onClose();
        return;
      }
      // Check if click landed outside the rendered image bounds
      const rect = stageRef.current?.getBoundingClientRect();
      if (rect && naturalSize) {
        const dispW = naturalSize.width * viewport.scale;
        const dispH = naturalSize.height * viewport.scale;
        let localX = e.clientX - rect.left;
        const localY = e.clientY - rect.top;
        if (compareMode === "side-by-side" && localX > rect.width / 2) {
          localX -= rect.width / 2 + 1;
        }
        const cx = paneW / 2 + viewport.tx;
        const cy = paneH / 2 + viewport.ty;
        const insideImg =
          Math.abs(localX - cx) <= dispW / 2 && Math.abs(localY - cy) <= dispH / 2;
        if (!insideImg) {
          onClose();
        }
      }
    }
  };

  const handleStageDoubleClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!isImage || !naturalSize) return;
    const targetEl = e.target as HTMLElement | null;
    if (targetEl?.closest(".lb-curtain-handle, .lb-stage-chevron, button")) return;
    const rect = stageRef.current?.getBoundingClientRect();
    if (!rect) return;
    let localX = e.clientX - rect.left;
    const localY = e.clientY - rect.top;
    if (compareMode === "side-by-side" && localX > rect.width / 2) {
      localX -= rect.width / 2 + 1;
    }
    toggleFitActualAt(localX, localY);
  };

  // Direct on-canvas curtain divider pointer capture
  const updateSplitFromClientX = (clientX: number) => {
    const rect = stageRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return;
    setSplitRatio(clampSplitRatio((clientX - rect.left) / rect.width));
  };

  const handleDividerPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    setIsDraggingDivider(true);
    updateSplitFromClientX(e.clientX);
  };

  const handleDividerPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!isDraggingDivider) return;
    e.stopPropagation();
    updateSplitFromClientX(e.clientX);
  };

  const handleDividerPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!isDraggingDivider) return;
    e.stopPropagation();
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    setIsDraggingDivider(false);
  };

  // Resolve next-step creative recipes
  const styleRecipe = useMemo(
    () => findRecipeByCapability(recipes, "edit", { requireImage: true, preferTag: "style" }),
    [recipes]
  );
  const editRecipe = useMemo(
    () =>
      findRecipeByCapability(recipes, "edit", {
        requireImage: true,
        excludeID: styleRecipe?.schema.id,
      }) || styleRecipe,
    [recipes, styleRecipe]
  );
  const upscaleRecipe = useMemo(
    () => findRecipeByCapability(recipes, "upscale", { requireImage: true }),
    [recipes]
  );
  const videoRecipe = useMemo(
    () => findRecipeByCapability(recipes, "video", { requireImage: true }),
    [recipes]
  );
  const reproduceID = target.asset?.recipe_id || defaultRecipeID(recipes);

  const handleStageContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!onOpenContextMenu) return;
    const items: ContextMenuItem[] = [
      {
        label: "复制文件路径",
        icon: <Copy size={13} />,
        onSelect: () => {
          navigator.clipboard.writeText(target.path).catch(() => {});
          onNotify("已复制文件路径");
        },
      },
      {
        label: "在资源管理器中显示",
        icon: <FolderOpen size={13} />,
        onSelect: () => HopperService.revealInExplorer(target.path),
      },
      { kind: "separator" },
      {
        label: starred ? "取消精选" : "设为精选",
        icon: <Star size={13} fill={starred ? "currentColor" : "none"} />,
        shortcut: "S",
        onSelect: () => {
          void handleToggleStar();
        },
      },
    ];

    if (effectivePrompt) {
      items.push({
        label: "复制提示词",
        icon: <Copy size={13} />,
        onSelect: () => {
          navigator.clipboard.writeText(effectivePrompt).catch(() => {});
          onNotify("已复制提示词");
        },
      });
    }

    if (isImage) {
      const studioTargetID = editRecipe?.schema.id || styleRecipe?.schema.id || reproduceID;
      if (studioTargetID) {
        items.push({
          label: "送入创作台",
          icon: <ArrowRight size={13} />,
          onSelect: () => {
            onClose();
            onSendToStudio({
              recipeID: studioTargetID,
              inputImage: target.path,
              projectSlug: target.projectSlug,
              sourceAssetID: target.asset?.id,
            });
          },
        });
      }
      items.push({
        label: isFitMode ? "1:1 像素视图" : "适应窗口",
        icon: <Maximize2 size={13} />,
        shortcut: "1",
        onSelect: () => toggleFitActualAt(),
      });
    }

    if (onDelete) {
      items.push(
        { kind: "separator" },
        {
          label: target.projectSlug && target.asset?.id ? "从项目分镜板移除" : "移入回收站",
          icon: <Trash2 size={13} />,
          danger: true,
          onSelect: async () => {
            await onDelete(target.path, target.projectSlug, target.asset?.id);
            onClose();
          },
        }
      );
    }

    onOpenContextMenu(e, items);
  };

  const handlePrimaryImageLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget;
    if (img.naturalWidth > 0 && img.naturalHeight > 0) {
      setNaturalSize((prev) =>
        prev && prev.width === img.naturalWidth && prev.height === img.naturalHeight
          ? prev
          : { width: img.naturalWidth, height: img.naturalHeight }
      );
    }
  };

  const transformStyle: React.CSSProperties | undefined =
    naturalSize && paneW > 0 && paneH > 0
      ? {
          width: naturalSize.width,
          height: naturalSize.height,
          transform: `translate3d(${viewport.tx}px, ${viewport.ty}px, 0) scale(${viewport.scale})`,
        }
      : undefined;

  const zoomPercent = formatZoomPercent(viewport.scale);
  const stageReady = Boolean(naturalSize && paneW > 0 && paneH > 0);
  const splitActive = isImage && compareMode === "split" && Boolean(activeComparePath);
  const twoUpActive = isImage && compareMode === "side-by-side" && Boolean(activeComparePath);

  return (
    <div className="lightbox-backdrop" role="dialog" aria-modal="true" aria-label={target.title}>
      {/* Full-Width 52px Frameless Darkroom Titlebar (respects Windows 144px caption reserve) */}
      <header className="lightbox-topbar">
        <div className="lb-top-left">
          <button
            type="button"
            className="lb-btn"
            onClick={onClose}
            title="返回画廊 (Esc)"
          >
            <ArrowLeft size={14} />
            <span>返回</span>
          </button>
          <span className="lb-title" title={target.title}>
            {target.title}
          </span>
          {displayDims && <span className="lb-meta-pill num">{displayDims}</span>}
          {currentIndex >= 0 && (
            <span className="lb-meta-pill num">
              {currentIndex + 1} / {candidates.length}
            </span>
          )}
        </div>

        {isImage && (
          <div className="lb-top-center">
            {/* Zoom Segmented Control */}
            <div className="lb-seg-group" aria-label="缩放控制">
              <button
                type="button"
                className="lb-seg-btn icon"
                onClick={() => applyZoomFactor(0.8)}
                title="缩小 (-)"
                aria-label="缩小"
              >
                <Minus size={13} />
              </button>
              <button
                type="button"
                className="lb-seg-btn zoom-readout num"
                onClick={() => toggleFitActualAt()}
                title="切换 适应 / 100% (1)"
              >
                {zoomPercent}
              </button>
              <button
                type="button"
                className="lb-seg-btn icon"
                onClick={() => applyZoomFactor(1.25)}
                title="放大 (+)"
                aria-label="放大"
              >
                <Plus size={13} />
              </button>
              <button
                type="button"
                className={`lb-seg-btn ${isFitMode ? "active" : ""}`}
                onClick={resetToFit}
                title="适应窗口 (0)"
              >
                适应
              </button>
            </div>

            {/* Compare Mode Segmented Control */}
            {compareChoices.length > 0 && (
              <div className="lb-seg-group" aria-label="对比模式">
                <button
                  type="button"
                  className={`lb-seg-btn ${compareMode === "off" ? "active" : ""}`}
                  onClick={() => selectCompareMode("off")}
                  title="单图查看 (C)"
                >
                  <ImageIcon size={12} />
                  <span>单图</span>
                </button>
                <button
                  type="button"
                  className={`lb-seg-btn ${compareMode === "split" ? "active" : ""}`}
                  onClick={() => selectCompareMode("split")}
                  title="卷帘对比 (C · 按住 Space 速览原图)"
                >
                  <SplitSquareHorizontal size={12} />
                  <span>卷帘</span>
                </button>
                <button
                  type="button"
                  className={`lb-seg-btn ${compareMode === "side-by-side" ? "active" : ""}`}
                  onClick={() => selectCompareMode("side-by-side")}
                  title="并排同步缩放对比 (C)"
                >
                  <Columns2 size={12} />
                  <span>并排</span>
                </button>
              </div>
            )}

            {/* Matte Background Swatches */}
            <div className="lb-seg-group" aria-label="画布底色">
              <button
                type="button"
                className={`lb-matte-btn ${matte === "dark" ? "active" : ""}`}
                onClick={() => setMatte("dark")}
                title="暗房底色 (B)"
                aria-label="暗房底色"
              >
                <span className="lb-swatch swatch-dark" />
              </button>
              <button
                type="button"
                className={`lb-matte-btn ${matte === "gray" ? "active" : ""}`}
                onClick={() => setMatte("gray")}
                title="中性灰底色 (B)"
                aria-label="中性灰底色"
              >
                <span className="lb-swatch swatch-gray" />
              </button>
              <button
                type="button"
                className={`lb-matte-btn ${matte === "checker" ? "active" : ""}`}
                onClick={() => setMatte("checker")}
                title="透明棋盘格底色 (B)"
                aria-label="透明棋盘格底色"
              >
                <span className="lb-swatch swatch-checker" />
              </button>
            </div>
          </div>
        )}

        <div className="lb-top-right">
          <button
            type="button"
            className={`lb-btn ${starred ? "starred" : ""}`}
            onClick={async () => {
              if (onToggleStar) {
                const next = await onToggleStar(target.path, target.asset);
                setStarred(next);
              }
            }}
            title={starred ? "取消精选 (S)" : "设为精选 (S)"}
          >
            <Star size={13} fill={starred ? "currentColor" : "none"} />
            <span>{starred ? "已精选" : "精选"}</span>
          </button>
          <button
            type="button"
            className="lb-btn icon-only"
            onClick={() => HopperService.revealInExplorer(target.path)}
            title="在资源管理器中显示"
            aria-label="在资源管理器中显示"
          >
            <FolderOpen size={14} />
          </button>
          <button
            type="button"
            className={`lb-btn ${inspectorOpen ? "active" : ""}`}
            onClick={() => setInspectorOpen((v) => !v)}
            title={inspectorOpen ? "收起信息栏 (I)" : "展开信息栏 (I)"}
            aria-pressed={inspectorOpen}
          >
            <PanelRight size={14} />
            <span>信息</span>
          </button>
        </div>
      </header>

      {/* Workspace Body Below 52px Topbar */}
      <div className="lightbox-body">
        <div className="lightbox-stage-col">
          <div
            ref={stageRef}
            className={`lightbox-canvas matte-${matte} ${canPan ? "can-pan" : ""} ${
              isPanning ? "is-panning" : ""
            } ${isDraggingDivider ? "is-splitting" : ""}`}
            onPointerDown={handleStagePointerDown}
            onPointerMove={handleStagePointerMove}
            onPointerUp={(e) => finishStagePointer(e, false)}
            onPointerCancel={(e) => finishStagePointer(e, true)}
            onDoubleClick={handleStageDoubleClick}
            onContextMenu={handleStageContextMenu}
          >
            {splitActive ? (
              <div className="lb-compare-stage">
                {/* Bottom layer: Compare / Original */}
                <div className="lb-compare-layer">
                  <div
                    className={`lb-transform-plane ${smoothTransform ? "smooth" : ""} ${
                      stageReady ? "" : "fallback"
                    }`}
                    style={transformStyle}
                  >
                    <img
                      src={fileURL(activeComparePath)}
                      alt={activeCompareTitle}
                      draggable={false}
                    />
                  </div>
                </div>

                {/* Top layer: Current, clipped at stage splitRatio in exact lockstep */}
                <div
                  className="lb-compare-layer"
                  style={{ clipPath: `inset(0 ${(1 - effectiveSplit) * 100}% 0 0)` }}
                >
                  <div
                    className={`lb-transform-plane ${smoothTransform ? "smooth" : ""} ${
                      stageReady ? "" : "fallback"
                    }`}
                    style={transformStyle}
                  >
                    <img
                      src={fileURL(target.path)}
                      alt={target.title}
                      draggable={false}
                      onLoad={handlePrimaryImageLoad}
                    />
                  </div>
                </div>

                {/* Floating Darkroom Labels */}
                {!peekingOriginal && (
                  <div className="lb-floating-tag top-left">当前 · {target.title}</div>
                )}
                <div className="lb-floating-tag top-right">
                  {peekingOriginal ? "速览对照" : "对照"} · {activeCompareTitle}
                </div>

                {/* On-Canvas Pointer-Captured Divider Handle */}
                {!peekingOriginal && (
                  <div
                    className={`lb-curtain-handle ${isDraggingDivider ? "dragging" : ""}`}
                    style={{ left: `${effectiveSplit * 100}%` }}
                    role="slider"
                    aria-label="卷帘对比滑块"
                    aria-valuemin={2}
                    aria-valuemax={98}
                    aria-valuenow={Math.round(effectiveSplit * 100)}
                    onPointerDown={handleDividerPointerDown}
                    onPointerMove={handleDividerPointerMove}
                    onPointerUp={handleDividerPointerUp}
                    onPointerCancel={handleDividerPointerUp}
                  >
                    <span className="lb-curtain-line" />
                    <span className="lb-curtain-knob">
                      <MoveHorizontal size={14} />
                    </span>
                  </div>
                )}

                <div className="lb-peek-hint">
                  {peekingOriginal ? "松开 Space 返回卷帘对比" : "拖动分隔线对比 · 按住 Space 速览原图"}
                </div>
              </div>
            ) : twoUpActive ? (
              <div className="lb-2up-grid">
                <div className="lb-2up-pane">
                  <div
                    className={`lb-transform-plane ${smoothTransform ? "smooth" : ""} ${
                      stageReady ? "" : "fallback"
                    }`}
                    style={transformStyle}
                  >
                    <img
                      src={fileURL(target.path)}
                      alt={target.title}
                      draggable={false}
                      onLoad={handlePrimaryImageLoad}
                    />
                  </div>
                  <div className="lb-floating-tag top-left">当前 · {target.title}</div>
                </div>
                <div className="lb-2up-pane">
                  <div
                    className={`lb-transform-plane ${smoothTransform ? "smooth" : ""} ${
                      stageReady ? "" : "fallback"
                    }`}
                    style={transformStyle}
                  >
                    <img
                      src={fileURL(activeComparePath)}
                      alt={activeCompareTitle}
                      draggable={false}
                    />
                  </div>
                  <div className="lb-floating-tag top-left">对照 · {activeCompareTitle}</div>
                </div>
              </div>
            ) : isImage ? (
              <div
                className={`lb-transform-plane ${smoothTransform ? "smooth" : ""} ${
                  stageReady ? "" : "fallback"
                }`}
                style={transformStyle}
              >
                <img
                  src={fileURL(target.path)}
                  alt={target.title}
                  draggable={false}
                  onLoad={handlePrimaryImageLoad}
                />
              </div>
            ) : target.kind === "video" ? (
              <video className="lb-media-video" src={fileURL(target.path)} controls autoPlay loop />
            ) : (
              <div className="lb-audio-card">
                <div style={{ fontSize: 13.5, fontWeight: 550 }}>{target.title}</div>
                <audio src={fileURL(target.path)} controls />
              </div>
            )}

            {/* Hover Stage Navigation Chevrons */}
            {candidates.length > 1 && onNavigateCandidate && (
              <>
                <button
                  type="button"
                  className="lb-stage-chevron left"
                  onClick={(e) => {
                    e.stopPropagation();
                    stepCandidate(-1);
                  }}
                  title="上一张 (←)"
                  aria-label="上一张"
                >
                  <ChevronLeft size={18} />
                </button>
                <button
                  type="button"
                  className="lb-stage-chevron right"
                  onClick={(e) => {
                    e.stopPropagation();
                    stepCandidate(1);
                  }}
                  title="下一张 (→)"
                  aria-label="下一张"
                >
                  <ChevronRight size={18} />
                </button>
              </>
            )}

            {/* Transient Zoom HUD Pill */}
            {zoomHud && <div className="lb-zoom-hud num">{zoomHud}</div>}
          </div>

          {/* Compact Bottom Filmstrip Scrubber */}
          {candidates.length > 1 && onNavigateCandidate && (
            <div
              ref={filmstripRef}
              className="lightbox-filmstrip"
              onWheel={(e) => {
                if (Math.abs(e.deltaY) > Math.abs(e.deltaX) && filmstripRef.current) {
                  filmstripRef.current.scrollLeft += e.deltaY;
                }
              }}
            >
              <div className="lb-filmstrip-track">
                {candidates.map((c) => {
                  const isActive = pathKey(c.path) === pathKey(target.path);
                  return (
                    <button
                      key={c.path}
                      ref={isActive ? activeThumbRef : undefined}
                      type="button"
                      className={`lb-film-thumb ${isActive ? "active" : ""}`}
                      onClick={() => onNavigateCandidate(c)}
                      title={c.title}
                    >
                      <img src={fileURL(c.path)} alt={c.title} loading="lazy" draggable={false} />
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </div>

        {/* Collapsible Right Darkroom Inspector Drawer (docked cleanly below 52px topbar) */}
        <aside className={`lightbox-aside ${inspectorOpen ? "" : "collapsed"}`} aria-hidden={!inspectorOpen}>
          <div className="lightbox-aside-scroll">
            <div className="lb-aside-head">
              <span className="section-title">资产详情与血缘</span>
              {displayDims && <span className="caption muted num">{displayDims}</span>}
            </div>

            {/* Stage selector when inside a Project */}
            {target.projectSlug && target.asset && (
              <div>
                <div className="field-label">分镜阶段</div>
                <div className="pill-row">
                  {STAGES.map((st) => (
                    <button
                      key={st.key}
                      type="button"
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
            {isImage && compareMode !== "off" && compareChoices.length > 0 && (
              <div>
                <div className="field-label">对照图片（默认匹配血缘源图）</div>
                <select
                  className="select"
                  value={activeComparePath}
                  onChange={(e) => setComparePath(e.target.value)}
                >
                  {compareChoices.map((ch) => (
                    <option key={ch.path} value={ch.path}>
                      {ch.label}
                    </option>
                  ))}
                </select>
              </div>
            )}

            {/* Next-step creative handoff actions */}
            {isImage && (
              <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                <div className="field-label">送入下一工序（自动记录血缘）</div>
                <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 6 }}>
                  {styleRecipe && (
                    <button
                      type="button"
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
                      type="button"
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
                      type="button"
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
                      type="button"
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
                    type="button"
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
            )}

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
                    type="button"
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
                    type="button"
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
                    type="button"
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
              <div className="panel panel-pad lb-meta-card">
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
                {(meta?.steps || meta?.cfg || meta?.sampler) && (
                  <div className="caption num">
                    采样：
                    <span className="code-text">
                      {[
                        meta.sampler,
                        meta.scheduler,
                        meta.steps ? `${meta.steps} 步` : "",
                        meta.cfg ? `CFG ${meta.cfg}` : "",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  </div>
                )}
                {meta?.loras && meta.loras.length > 0 && (
                  <div className="caption">
                    LoRA：<span className="code-text">{meta.loras.join(", ")}</span>
                  </div>
                )}
                {effectivePrompt ? (
                  <div
                    className="caption selectable"
                    style={{ color: "var(--text-primary)", marginTop: 4, lineHeight: 1.55, wordBreak: "break-word" }}
                  >
                    {effectivePrompt}
                  </div>
                ) : (
                  <div className="caption muted">无嵌入提示词元数据</div>
                )}
                {effectiveNegPrompt && (
                  <div className="lb-neg-prompt-block">
                    <div className="field-label" style={{ marginBottom: 4 }}>
                      <span>负向提示词</span>
                      <button
                        type="button"
                        className="btn ghost sm"
                        onClick={() => {
                          navigator.clipboard.writeText(effectiveNegPrompt).catch(() => {});
                          onNotify("已复制负向提示词");
                        }}
                      >
                        <Copy size={11} />
                        复制
                      </button>
                    </div>
                    <div className="caption selectable muted" style={{ lineHeight: 1.5, wordBreak: "break-word" }}>
                      {effectiveNegPrompt}
                    </div>
                  </div>
                )}
              </div>
            </div>

            {/* Footer: Path + Copy + Restrained Delete + Subtle Shortcut Legend */}
            <div className="lb-inspector-foot">
              <div className="lb-path-row">
                <span className="caption muted code-text lb-path-text" title={target.path}>
                  {target.path}
                </span>
                <button
                  type="button"
                  className="btn ghost icon-only"
                  onClick={() => {
                    navigator.clipboard.writeText(target.path).catch(() => {});
                    onNotify("已复制文件路径");
                  }}
                  title="复制完整路径"
                  aria-label="复制完整路径"
                >
                  <Copy size={12} />
                </button>
                {onDelete && (
                  <button
                    type="button"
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
              <div className="lb-shortcut-caption">
                滚轮缩放 · 双击 1:1 · I 信息栏 · C 对比
              </div>
            </div>
          </div>
        </aside>
      </div>
    </div>
  );
};
