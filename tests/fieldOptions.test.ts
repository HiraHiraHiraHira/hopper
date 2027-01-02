import test from "node:test";
import assert from "node:assert/strict";
import { mergeDynamicOptions } from "../src/utils/fieldOptions.ts";
import { partitionDroppedPaths, formatFileSize } from "../src/utils/assetDrop.ts";

test("mergeDynamicOptions deduplicates live options and preserves custom values", () => {
  const res = mergeDynamicOptions(
    { default: "NoobAI-XL-v1.1.safetensors", options: ["NoobAI-XL-v1.1.safetensors"] },
    ["NoobAI-XL-v1.1.safetensors", "nai4lite.safetensors"],
    "nai4lite.safetensors"
  );
  assert.deepEqual(res.options, ["NoobAI-XL-v1.1.safetensors", "nai4lite.safetensors"]);
  assert.equal(res.hasDynamicOptions, true);
  assert.equal(res.isCustomValue, false);

  const custom = mergeDynamicOptions(
    { default: "NoobAI-XL-v1.1.safetensors" },
    ["NoobAI-XL-v1.1.safetensors"],
    "custom_unlisted.safetensors"
  );
  assert.equal(custom.isCustomValue, true);
  assert.equal(custom.options[0], "custom_unlisted.safetensors");
});

test("partitionDroppedPaths routes models/workflows separately from media", () => {
  const res = partitionDroppedPaths([
    "C:\\Downloads\\nai4lite.safetensors",
    "C:\\Downloads\\krea2.gguf",
    "C:\\Downloads\\flow.json",
    "C:\\Downloads\\my_lora_pack",
    "C:\\Downloads\\ref.png",
    "C:\\Downloads\\clip.mp4",
    "C:\\Downloads\\voice.wav",
  ]);
  assert.equal(res.assets.length, 3);
  assert.equal(res.folders.length, 1);
  assert.equal(res.images.length, 1);
  assert.equal(res.videos.length, 1);
  assert.equal(res.audios.length, 1);
  assert.equal(formatFileSize(6616.6), "6.46 GB");
  assert.equal(formatFileSize(218.0), "218.0 MB");
});
