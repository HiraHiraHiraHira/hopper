import test from "node:test";
import assert from "node:assert/strict";
import { clampMenuPosition, shouldAllowNativeContextMenu } from "../src/utils/contextMenu.ts";

test("clampMenuPosition flips menu inside viewport bounds near right/bottom edges", () => {
  const normal = clampMenuPosition(120, 200, 200, 180, 1360, 860);
  assert.deepEqual(normal, { left: 120, top: 200 });

  const edge = clampMenuPosition(1320, 820, 200, 180, 1360, 860);
  assert.equal(edge.left <= 1360 - 200 - 8, true);
  assert.equal(edge.top <= 860 - 180 - 8, true);
  assert.equal(edge.left >= 8 && edge.top >= 8, true);
});

test("shouldAllowNativeContextMenu allows editable inputs & selected text, blocks chrome surfaces", () => {
  assert.equal(shouldAllowNativeContextMenu({ tagName: "INPUT" }, ""), true);
  assert.equal(shouldAllowNativeContextMenu({ tagName: "TEXTAREA" }, ""), true);
  assert.equal(shouldAllowNativeContextMenu({ tagName: "BUTTON" }, ""), false);
  assert.equal(
    shouldAllowNativeContextMenu(
      { tagName: "PRE", closest: (s) => (s.includes("pre") ? {} : null) },
      "copied prompt"
    ),
    true
  );
  assert.equal(
    shouldAllowNativeContextMenu(
      { tagName: "DIV", closest: () => null },
      ""
    ),
    false
  );
});
