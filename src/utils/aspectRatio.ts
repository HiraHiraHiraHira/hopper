// 画幅比例快捷换算：保持总像素量级不变，只改宽高比。
// 纯逻辑、无 DOM 依赖，可用 node:test 直接测（tests/aspectRatio.test.ts）。

export interface AspectRatio {
  label: string;
  w: number;
  h: number;
}

export const ASPECT_RATIOS: AspectRatio[] = [
  { label: "3:4", w: 3, h: 4 },
  { label: "1:1", w: 1, h: 1 },
  { label: "4:3", w: 4, h: 3 },
  { label: "9:16", w: 9, h: 16 },
  { label: "16:9", w: 16, h: 9 },
];

export interface DimensionBounds {
  min?: number;
  max?: number;
}

function alignRound(value: number, align: number): number {
  return Math.max(align, Math.round(value / align) * align);
}

function clampAligned(
  value: number,
  align: number,
  bounds: DimensionBounds
): number {
  let v = alignRound(value, align);
  if (bounds.min !== undefined && v < bounds.min) {
    // 向上对齐到不小于 min 的第一个步进
    v = Math.ceil(bounds.min / align) * align;
  }
  if (bounds.max !== undefined && v > bounds.max) {
    // 向下对齐到不大于 max 的最后一个步进
    v = Math.max(align, Math.floor(bounds.max / align) * align);
  }
  return v;
}

/**
 * 把当前宽高换算到目标比例：总像素（w*h）保持接近当前值，
 * 结果对齐到 align 的倍数（模型友好的步进，如 16/32/64），
 * 并夹在字段各自的 min/max 内。
 * 当前宽高无效（<=0 或非有限）时返回 null，调用方保持原值不动。
 */
export function fitAspectRatio(
  curW: number,
  curH: number,
  ratio: AspectRatio,
  align = 16,
  wBounds: DimensionBounds = {},
  hBounds: DimensionBounds = {}
): { width: number; height: number } | null {
  if (
    !Number.isFinite(curW) ||
    !Number.isFinite(curH) ||
    curW <= 0 ||
    curH <= 0 ||
    ratio.w <= 0 ||
    ratio.h <= 0
  ) {
    return null;
  }
  const step = Math.max(1, Math.floor(align) || 16);
  const area = curW * curH;
  const r = ratio.w / ratio.h;
  const rawW = Math.sqrt(area * r);
  const rawH = area / rawW;
  return {
    width: clampAligned(rawW, step, wBounds),
    height: clampAligned(rawH, step, hBounds),
  };
}

/**
 * 当前宽高是否已接近某个比例（用于按钮高亮）。
 * 对齐取整会带来小偏差，容忍 2% 的相对误差；
 * 多个比例都命中时取误差最小的那个。
 */
export function matchAspectRatio(
  curW: number,
  curH: number,
  ratios: AspectRatio[] = ASPECT_RATIOS
): string | null {
  if (!Number.isFinite(curW) || !Number.isFinite(curH) || curW <= 0 || curH <= 0) {
    return null;
  }
  const cur = curW / curH;
  let best: string | null = null;
  let bestErr = 0.02;
  for (const ratio of ratios) {
    const err = Math.abs(cur - ratio.w / ratio.h) / (ratio.w / ratio.h);
    if (err <= bestErr) {
      bestErr = err;
      best = ratio.label;
    }
  }
  return best;
}

/** 当前宽高的最简比例标签，如 1024×1280 -> "4:5"。无效时返回 null。 */
export function currentRatioLabel(curW: number, curH: number): string | null {
  if (!Number.isFinite(curW) || !Number.isFinite(curH) || curW <= 0 || curH <= 0) return null;
  const w = Math.round(curW);
  const h = Math.round(curH);
  let a = w;
  let b = h;
  while (b) {
    [a, b] = [b, a % b];
  }
  const g = a || 1;
  const rw = w / g;
  const rh = h / g;
  // 约分后仍很大时退回一位小数比，避免出现 63:80 这类无意义标签
  if (rw > 32 || rh > 32) return `${(curW / curH).toFixed(2)}:1`;
  return `${rw}:${rh}`;
}
