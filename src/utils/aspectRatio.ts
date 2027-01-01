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

/** 对齐网格上某维度可取的最小/最大步进值（已夹进 bounds）。 */
function gridRange(
  step: number,
  bounds: DimensionBounds,
  fallbackMax: number
): { lo: number; hi: number } {
  const lo = Math.max(step, Math.ceil((bounds.min ?? step) / step) * step);
  const hi = Math.max(
    lo,
    Math.floor((bounds.max ?? fallbackMax) / step) * step
  );
  return { lo, hi };
}

/**
 * 把当前宽高换算到目标比例。
 *
 * 不能先按总像素换算再对宽高独立 clamp/对齐：边界或粗步进一旦生效，
 * 比例就会漂移（真实配方上出现过点 9:16 得到 2:3、点 3:4 无变化）。
 * 改为在对齐网格上搜索：枚举每个可取宽度，取最接近理想高度的对齐高度，
 * 在满足 bounds 的候选里选比例误差 <=2%（matchAspectRatio 能认回、高亮闭环）
 * 且总像素最接近当前值的；bounds 内不存在该比例时（如宽高上限卡死），
 * 返回比例最接近的一组，界面用 currentRatioLabel 标注真实比例，不假装选中。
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
  // 无 max 时把搜索上限放在理想值 1.6 倍处，足够覆盖面积最接近的候选
  const wRange = gridRange(step, wBounds, Math.max(rawW, curW) * 1.6);
  const hRange = gridRange(step, hBounds, Math.max(rawH, curH) * 1.6);

  let best: { width: number; height: number } | null = null;
  let bestScore = Infinity;
  for (let w = wRange.lo; w <= wRange.hi; w += step) {
    const idealH = w / r;
    const base = Math.round(idealH / step) * step;
    for (const h of [base - step, base, base + step, hRange.lo, hRange.hi]) {
      if (h < hRange.lo || h > hRange.hi) continue;
      const ratioErr = Math.abs(w / h - r) / r;
      const areaErr = Math.abs(Math.log((w * h) / area));
      // 比例达标（<=2%）的候选优先按面积接近度选，比例误差作小惩罚；
      // 无一达标时退化为比例误差最小（无解场景，界面标注真实比例）
      const score =
        ratioErr <= 0.02 ? areaErr + ratioErr * 2 : 10 + ratioErr + areaErr * 0.1;
      if (score < bestScore) {
        bestScore = score;
        best = { width: w, height: h };
      }
    }
  }
  return best;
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
