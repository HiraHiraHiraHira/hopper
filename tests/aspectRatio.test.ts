import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ASPECT_RATIOS,
  fitAspectRatio,
  matchAspectRatio,
} from "../src/utils/aspectRatio.ts";
import { isEditableTarget } from "../src/utils/keyboard.ts";

const ratio = (label: string) => ASPECT_RATIOS.find((r) => r.label === label)!;

test("保持总像素量级：1024x1280 切 1:1 仍约 1.31MP", () => {
  const out = fitAspectRatio(1024, 1280, ratio("1:1"), 16)!;
  assert.equal(out.width, out.height);
  const area = out.width * out.height;
  assert.ok(Math.abs(area - 1024 * 1280) / (1024 * 1280) < 0.03, `area=${area}`);
});

test("对齐到 align 倍数：align=64 时宽高都是 64 的倍数", () => {
  const out = fitAspectRatio(832, 1216, ratio("16:9"), 64)!;
  assert.equal(out.width % 64, 0);
  assert.equal(out.height % 64, 0);
  assert.ok(out.width > out.height);
});

test("3:4 / 9:16 为竖版，16:9 为横版", () => {
  const a = fitAspectRatio(1024, 1024, ratio("3:4"), 16)!;
  assert.ok(a.width < a.height);
  const b = fitAspectRatio(1024, 1024, ratio("9:16"), 16)!;
  assert.ok(b.width < b.height);
  assert.ok(b.width / b.height < a.width / a.height);
  const c = fitAspectRatio(1024, 1024, ratio("16:9"), 16)!;
  assert.ok(c.width > c.height);
});

test("夹在字段 min/max 内且仍对齐", () => {
  const out = fitAspectRatio(1536, 1536, ratio("16:9"), 16, { min: 512, max: 1536 }, { min: 512, max: 1536 })!;
  assert.ok(out.width <= 1536 && out.height >= 512);
  assert.equal(out.width % 16, 0);
  assert.equal(out.height % 16, 0);
});

test("当前宽高无效时返回 null", () => {
  assert.equal(fitAspectRatio(0, 1024, ratio("1:1")), null);
  assert.equal(fitAspectRatio(NaN, 1024, ratio("1:1")), null);
  assert.equal(fitAspectRatio(1024, -1, ratio("1:1")), null);
});

test("matchAspectRatio 高亮当前比例，容忍对齐偏差", () => {
  assert.equal(matchAspectRatio(1024, 1024), "1:1");
  assert.equal(matchAspectRatio(992, 1328), "3:4"); // 1024x1280 点 3:4 的结果
  assert.equal(matchAspectRatio(1024, 1280), null); // 4:5 不在快捷列表
  assert.equal(matchAspectRatio(0, 0), null);
});

test("换算后能被 matchAspectRatio 认回（高亮闭环）", () => {
  for (const r of ASPECT_RATIOS) {
    const out = fitAspectRatio(1024, 1280, r, 16, { min: 512, max: 1536 }, { min: 512, max: 1536 })!;
    assert.equal(matchAspectRatio(out.width, out.height), r.label, r.label);
  }
});

test("isEditableTarget 识别输入类元素", () => {
  assert.equal(isEditableTarget({ tagName: "INPUT" }), true);
  assert.equal(isEditableTarget({ tagName: "textarea" }), true);
  assert.equal(isEditableTarget({ tagName: "SELECT" }), true);
  assert.equal(isEditableTarget({ tagName: "DIV", isContentEditable: true }), true);
  assert.equal(isEditableTarget({ tagName: "DIV" }), false);
  assert.equal(isEditableTarget({ tagName: "BUTTON" }), false);
  assert.equal(isEditableTarget(null), false);
  assert.equal(isEditableTarget(undefined), false);
});

import { currentRatioLabel } from "../src/utils/aspectRatio.ts";

test("当前比例标签：1024x1280 为 4:5，不假装选中 3:4", () => {
  assert.equal(currentRatioLabel(1024, 1280), "4:5");
  assert.equal(matchAspectRatio(1024, 1280), null);
  assert.equal(currentRatioLabel(0, 1280), null);
});

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

// 真实配方回归：仓库内全部带 width/height 的配方 × 5 档画幅。
// 曾经的缺陷：独立 clamp/对齐使 45 组合中 6 个比例漂移、高亮不闭环。
interface DimField {
  key: string;
  default: number;
  min?: number;
  max?: number;
  align_to?: number;
}

function loadRecipeDims(): { id: string; w: DimField; h: DimField }[] {
  const recipesDir = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    "..",
    "recipes"
  );
  const out: { id: string; w: DimField; h: DimField }[] = [];
  for (const entry of fs.readdirSync(recipesDir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const schemaPath = path.join(recipesDir, entry.name, "schema.json");
    if (!fs.existsSync(schemaPath)) continue;
    const fields: DimField[] = [];
    const walk = (o: unknown): void => {
      if (Array.isArray(o)) o.forEach(walk);
      else if (o && typeof o === "object") {
        const rec = o as Record<string, unknown>;
        if (rec.key === "width" || rec.key === "height")
          fields.push(rec as unknown as DimField);
        Object.values(rec).forEach(walk);
      }
    };
    walk(JSON.parse(fs.readFileSync(schemaPath, "utf8")));
    const w = fields.find((f) => f.key === "width");
    const h = fields.find((f) => f.key === "height");
    if (w && h) out.push({ id: entry.name, w, h });
  }
  return out;
}

/** bounds+对齐网格内是否存在比例误差 <=2% 的点（无解判据）。 */
function hasFeasiblePoint(
  r: { w: number; h: number },
  align: number,
  wf: DimField,
  hf: DimField
): boolean {
  const target = r.w / r.h;
  for (let w = Math.ceil((wf.min ?? align) / align) * align; w <= (wf.max ?? 4096); w += align)
    for (let h = Math.ceil((hf.min ?? align) / align) * align; h <= (hf.max ?? 4096); h += align)
      if (Math.abs(w / h - target) / target <= 0.02) return true;
  return false;
}

test("全部真实配方 × 5 档：比例达标、高亮闭环、点击有变化（无解须可证）", () => {
  const recipes = loadRecipeDims();
  assert.ok(recipes.length >= 9, `带宽高配方数=${recipes.length}`);
  let combos = 0;
  for (const { id, w: wf, h: hf } of recipes) {
    const align = wf.align_to || hf.align_to || 16;
    for (const r of ASPECT_RATIOS) {
      combos++;
      const out = fitAspectRatio(wf.default, hf.default, r, align, wf, hf)!;
      const tag = `${id} ${wf.default}x${hf.default} 点${r.label} -> ${out.width}x${out.height}`;
      assert.equal(out.width % align, 0, tag);
      assert.equal(out.height % align, 0, tag);
      if (wf.min !== undefined) assert.ok(out.width >= wf.min, tag);
      if (wf.max !== undefined) assert.ok(out.width <= wf.max, tag);
      if (hf.min !== undefined) assert.ok(out.height >= hf.min, tag);
      if (hf.max !== undefined) assert.ok(out.height <= hf.max, tag);
      const target = r.w / r.h;
      const err = Math.abs(out.width / out.height - target) / target;
      if (hasFeasiblePoint(r, align, wf, hf)) {
        assert.ok(err <= 0.02, `${tag} 比例误差=${(err * 100).toFixed(1)}%`);
        assert.equal(matchAspectRatio(out.width, out.height), r.label, tag);
      } else {
        // bounds 内不存在该比例：不假装选中，界面标注真实比例
        assert.notEqual(matchAspectRatio(out.width, out.height), r.label, tag);
      }
      const unchanged = out.width === wf.default && out.height === hf.default;
      if (unchanged) {
        // 无变化只允许出现在本就已是该比例时
        assert.equal(matchAspectRatio(wf.default, hf.default), r.label, tag);
      }
    }
  }
  assert.equal(combos, recipes.length * ASPECT_RATIOS.length);
});
