export const MIN_ZOOM = 0.25;
export const MAX_ZOOM = 8;
export const DEFAULT_STAGE_PADDING = 28;
export const FIT_EPSILON = 0.015;

export interface ViewportState {
  scale: number;
  tx: number;
  ty: number;
}

function cleanZero(v: number): number {
  return v === 0 ? 0 : v;
}

function clamp(v: number, min: number, max: number): number {
  if (!Number.isFinite(v)) return min;
  return Math.min(max, Math.max(min, v));
}

/**
 * Computes the scale factor that fits an image cleanly inside a stage viewport.
 * By default (`allowUpscale = false`), small images stay at natural 1:1 size
 * instead of blurring upward; large images scale down smoothly (even past MIN_ZOOM
 * for 8K+ assets so the entire frame remains visible at Fit).
 */
export function computeFitScale(
  stageW: number,
  stageH: number,
  naturalW: number,
  naturalH: number,
  padding = DEFAULT_STAGE_PADDING,
  allowUpscale = false
): number {
  if (
    !Number.isFinite(stageW) ||
    !Number.isFinite(stageH) ||
    !Number.isFinite(naturalW) ||
    !Number.isFinite(naturalH) ||
    stageW <= 0 ||
    stageH <= 0 ||
    naturalW <= 0 ||
    naturalH <= 0
  ) {
    return 1;
  }
  const safePad = Math.max(0, Number.isFinite(padding) ? padding : 0);
  const availW = Math.max(1, stageW - safePad * 2);
  const availH = Math.max(1, stageH - safePad * 2);
  const raw = Math.min(availW / naturalW, availH / naturalH);
  const bounded = allowUpscale ? raw : Math.min(1, raw);
  return clamp(bounded, 0.05, MAX_ZOOM);
}

/**
 * Clamps pan offsets `(tx, ty)` smoothly against the stage boundaries:
 * - Any axis where the scaled image fits within the padded viewport snaps to `0` (dead center).
 * - Any axis larger than the padded viewport clamps cleanly with a gentle `margin` breathing inset
 *   and zero discontinuity as zoom crosses the Fit threshold.
 */
export function clampPan(
  tx: number,
  ty: number,
  scale: number,
  stageW: number,
  stageH: number,
  naturalW: number,
  naturalH: number,
  margin = DEFAULT_STAGE_PADDING
): { tx: number; ty: number } {
  if (
    !Number.isFinite(scale) ||
    scale <= 0 ||
    stageW <= 0 ||
    stageH <= 0 ||
    naturalW <= 0 ||
    naturalH <= 0
  ) {
    return { tx: 0, ty: 0 };
  }
  const safeMargin = Math.max(0, Number.isFinite(margin) ? margin : 0);
  const innerW = Math.max(1, stageW - safeMargin * 2);
  const innerH = Math.max(1, stageH - safeMargin * 2);
  const dispW = naturalW * scale;
  const dispH = naturalH * scale;

  const maxX = dispW <= innerW ? 0 : (dispW - innerW) / 2;
  const maxY = dispH <= innerH ? 0 : (dispH - innerH) / 2;

  return {
    tx: cleanZero(maxX === 0 ? 0 : clamp(tx, -maxX, maxX)),
    ty: cleanZero(maxY === 0 ? 0 : clamp(ty, -maxY, maxY)),
  };
}

/**
 * Zooms to `nextScale` while pinning the exact image pixel currently under
 * `(pointerX, pointerY)` (in stage-local CSS coordinates) directly beneath the cursor.
 */
export function zoomAtPoint(
  state: ViewportState,
  nextScale: number,
  pointerX: number,
  pointerY: number,
  stageW: number,
  stageH: number,
  naturalW: number,
  naturalH: number,
  padding = DEFAULT_STAGE_PADDING
): ViewportState {
  const fitScale = computeFitScale(stageW, stageH, naturalW, naturalH, padding);
  const minBound = Math.min(MIN_ZOOM, fitScale);
  const clampedScale = clamp(nextScale, minBound, MAX_ZOOM);

  if (stageW <= 0 || stageH <= 0 || naturalW <= 0 || naturalH <= 0) {
    return { scale: clampedScale, tx: 0, ty: 0 };
  }

  const curScale = Number.isFinite(state.scale) && state.scale > 0 ? state.scale : fitScale;
  const dx = pointerX - stageW / 2;
  const dy = pointerY - stageH / 2;
  const ratio = clampedScale / curScale;

  const rawTx = dx - (dx - state.tx) * ratio;
  const rawTy = dy - (dy - state.ty) * ratio;

  const clamped = clampPan(
    rawTx,
    rawTy,
    clampedScale,
    stageW,
    stageH,
    naturalW,
    naturalH,
    padding
  );

  return {
    scale: clampedScale,
    tx: clamped.tx,
    ty: clamped.ty,
  };
}

export function isAtFitScale(scale: number, fitScale: number): boolean {
  if (!Number.isFinite(scale) || !Number.isFinite(fitScale) || fitScale <= 0) return true;
  return Math.abs(scale - fitScale) <= FIT_EPSILON;
}

/**
 * Double-click / `1` key toggle:
 * - If currently at Fit: zooms to `100%` (1:1 natural pixels) anchored at the pointer
 *   (or `200%` when the image already fits natively at 1:1).
 * - Otherwise: resets cleanly to Fit (`scale = fitScale, tx = 0, ty = 0`).
 */
export function toggleFitOrActual(
  state: ViewportState,
  pointerX: number,
  pointerY: number,
  stageW: number,
  stageH: number,
  naturalW: number,
  naturalH: number,
  padding = DEFAULT_STAGE_PADDING
): ViewportState {
  const fitScale = computeFitScale(stageW, stageH, naturalW, naturalH, padding);
  if (isAtFitScale(state.scale, fitScale)) {
    const targetScale = fitScale >= 0.985 ? 2 : 1;
    return zoomAtPoint(
      state,
      targetScale,
      pointerX,
      pointerY,
      stageW,
      stageH,
      naturalW,
      naturalH,
      padding
    );
  }
  return { scale: fitScale, tx: 0, ty: 0 };
}

/**
 * Clamps split-curtain compare ratio strictly to `[0.02, 0.98]` so the drag handle
 * never gets lost flush against the left/right viewport edge.
 */
export function clampSplitRatio(ratio: number): number {
  if (!Number.isFinite(ratio)) return 0.5;
  return Math.min(0.98, Math.max(0.02, ratio));
}

export function formatZoomPercent(scale: number): string {
  if (!Number.isFinite(scale) || scale <= 0) return "100%";
  return `${Math.round(scale * 100)}%`;
}

export function formatZoomLabel(scale: number, fitScale: number): string {
  if (!Number.isFinite(scale) || scale <= 0) return "适应";
  if (isAtFitScale(scale, fitScale) && fitScale < 0.995) {
    return "适应";
  }
  return formatZoomPercent(scale);
}
