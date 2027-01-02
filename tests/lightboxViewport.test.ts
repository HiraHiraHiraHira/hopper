import { test } from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULT_STAGE_PADDING,
  MAX_ZOOM,
  MIN_ZOOM,
  clampPan,
  clampSplitRatio,
  computeFitScale,
  formatZoomLabel,
  formatZoomPercent,
  isAtFitScale,
  toggleFitOrActual,
  zoomAtPoint,
} from "../src/utils/lightboxViewport.ts";

test("computeFitScale fits tall and wide images without upscaling small ones by default", () => {
  // 1600x2000 portrait inside 1000x800 stage with 28px padding -> avail 944x744 -> 744/2000 = 0.372
  const portrait = computeFitScale(1000, 800, 1600, 2000, 28);
  assert.ok(Math.abs(portrait - 744 / 2000) < 1e-6);

  // 2000x1000 landscape inside 1000x800 with 0 padding -> 0.5
  const landscape = computeFitScale(1000, 800, 2000, 1000, 0);
  assert.equal(landscape, 0.5);

  // Small 400x400 image inside 1000x800 -> stays at 1.0 unless allowUpscale=true
  assert.equal(computeFitScale(1000, 800, 400, 400, 28), 1);
  assert.ok(computeFitScale(1000, 800, 400, 400, 28, true) > 1.8);

  // Invalid dimensions fall back safely to 1
  assert.equal(computeFitScale(0, 800, 1000, 1000), 1);
  assert.equal(computeFitScale(1000, 800, 0, 1000), 1);
  assert.equal(computeFitScale(NaN, 800, 1000, 1000), 1);
});

test("clampPan centers axes smaller than viewport and clamps oversized axes cleanly", () => {
  // Scaled image 500x400 inside 1000x800 (margin 0) -> centered at (0, 0)
  assert.deepEqual(clampPan(240, -180, 0.5, 1000, 800, 1000, 800, 0), { tx: 0, ty: 0 });

  // Scaled image 2000x1600 inside 1000x800 (margin 0) -> maxX=500, maxY=400
  assert.deepEqual(clampPan(900, -700, 2.0, 1000, 800, 1000, 800, 0), { tx: 500, ty: -400 });
  assert.deepEqual(clampPan(-120, 85, 2.0, 1000, 800, 1000, 800, 0), { tx: -120, ty: 85 });

  // Oversized X, undersized Y -> clamps X while keeping Y centered
  assert.deepEqual(clampPan(999, 150, 1.0, 1000, 800, 1800, 600, 0), { tx: 400, ty: 0 });

  // Continuous at Fit threshold when margin == padding: no pan slack at Fit
  const fit = computeFitScale(1000, 800, 2000, 1600, DEFAULT_STAGE_PADDING);
  assert.deepEqual(
    clampPan(50, -50, fit, 1000, 800, 2000, 1600, DEFAULT_STAGE_PADDING),
    { tx: 0, ty: 0 }
  );
});

test("zoomAtPoint keeps the image pixel under cursor pinned during zoom", () => {
  const stageW = 1000;
  const stageH = 1000;
  const natW = 2000;
  const natH = 2000;
  const pointerX = 750;
  const pointerY = 300;

  const initial = { scale: 0.5, tx: 0, ty: 0 };
  const imgXBefore = (pointerX - stageW / 2 - initial.tx) / initial.scale;
  const imgYBefore = (pointerY - stageH / 2 - initial.ty) / initial.scale;

  const zoomed = zoomAtPoint(initial, 1.5, pointerX, pointerY, stageW, stageH, natW, natH, 0);
  assert.equal(zoomed.scale, 1.5);

  const screenXAfter = stageW / 2 + zoomed.tx + imgXBefore * zoomed.scale;
  const screenYAfter = stageH / 2 + zoomed.ty + imgYBefore * zoomed.scale;
  assert.ok(Math.abs(screenXAfter - pointerX) < 1e-6, `sx=${screenXAfter}`);
  assert.ok(Math.abs(screenYAfter - pointerY) < 1e-6, `sy=${screenYAfter}`);
});

test("zoomAtPoint respects MIN_ZOOM and MAX_ZOOM bounds", () => {
  const base = { scale: 1, tx: 0, ty: 0 };
  const tooSmall = zoomAtPoint(base, 0.01, 500, 400, 1000, 800, 1200, 1200, 28);
  assert.equal(tooSmall.scale, MIN_ZOOM);

  const tooLarge = zoomAtPoint(base, 50, 500, 400, 1000, 800, 1200, 1200, 28);
  assert.equal(tooLarge.scale, MAX_ZOOM);

  // Huge 8K image allows zooming back down to its fitScale (< MIN_ZOOM)
  const fit8k = computeFitScale(1000, 800, 8000, 6000, 28);
  assert.ok(fit8k < MIN_ZOOM);
  const backToFit8k = zoomAtPoint({ scale: 1, tx: 0, ty: 0 }, fit8k, 500, 400, 1000, 800, 8000, 6000, 28);
  assert.ok(Math.abs(backToFit8k.scale - fit8k) < 1e-6);
});

test("toggleFitOrActual toggles Fit <-> 100% anchored at click point (and Fit <-> 200% for small images)", () => {
  const stageW = 1000;
  const stageH = 800;
  const natW = 2000;
  const natH = 2000;
  const fit = computeFitScale(stageW, stageH, natW, natH, 0);
  assert.equal(fit, 0.4);

  // From Fit -> 100% anchored at (700, 400)
  const at100 = toggleFitOrActual({ scale: fit, tx: 0, ty: 0 }, 700, 400, stageW, stageH, natW, natH, 0);
  assert.equal(at100.scale, 1);
  assert.ok(at100.tx < 0, "zooming right of center shifts image left to keep point under cursor");

  // From 100% -> back to Fit centered
  const backFit = toggleFitOrActual(at100, 700, 400, stageW, stageH, natW, natH, 0);
  assert.deepEqual(backFit, { scale: fit, tx: 0, ty: 0 });

  // Small image (already 1:1 at Fit) toggles Fit (100%) <-> 200%
  const smallZoom = toggleFitOrActual({ scale: 1, tx: 0, ty: 0 }, 500, 400, 1000, 800, 400, 400, 0);
  assert.equal(smallZoom.scale, 2);
  const smallBack = toggleFitOrActual(smallZoom, 500, 400, 1000, 800, 400, 400, 0);
  assert.deepEqual(smallBack, { scale: 1, tx: 0, ty: 0 });
});

test("clampSplitRatio strictly restricts curtain handle to [0.02, 0.98]", () => {
  assert.equal(clampSplitRatio(-0.5), 0.02);
  assert.equal(clampSplitRatio(0), 0.02);
  assert.equal(clampSplitRatio(0.02), 0.02);
  assert.equal(clampSplitRatio(0.5), 0.5);
  assert.equal(clampSplitRatio(0.98), 0.98);
  assert.equal(clampSplitRatio(1), 0.98);
  assert.equal(clampSplitRatio(1.4), 0.98);
  assert.equal(clampSplitRatio(NaN), 0.5);
  assert.equal(clampSplitRatio(Infinity), 0.5);
});

test("isAtFitScale and formatZoomLabel match UI expectations", () => {
  assert.equal(isAtFitScale(0.42, 0.42), true);
  assert.equal(isAtFitScale(0.425, 0.42), true);
  assert.equal(isAtFitScale(1.0, 0.42), false);

  assert.equal(formatZoomLabel(0.42, 0.42), "适应");
  assert.equal(formatZoomLabel(1.0, 0.42), "100%");
  assert.equal(formatZoomLabel(1.423, 0.42), "142%");
  assert.equal(formatZoomLabel(1.0, 1.0), "100%");

  assert.equal(formatZoomPercent(0.542), "54%");
  assert.equal(formatZoomPercent(1.0), "100%");
  assert.equal(formatZoomPercent(2.5), "250%");
  assert.equal(formatZoomPercent(0), "100%");
});
