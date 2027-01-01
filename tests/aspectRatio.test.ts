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
