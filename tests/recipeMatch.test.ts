import test from "node:test";
import assert from "node:assert/strict";
import type { Recipe, RunnerSpec } from "../src/mygo.ts";
import {
  defaultRecipeID,
  findRecipeByCapability,
  findRecipeForLoraArch,
  findRunnerByCategory,
} from "../src/utils/recipeMatch.ts";

function makeRecipe(
  id: string,
  category: string,
  opts?: {
    name?: string;
    arch?: string;
    tags?: string[];
    hasImage?: boolean;
    hasLoraAnchor?: boolean;
  }
): Recipe {
  return {
    source: "builtin",
    dir: "",
    schema: {
      id,
      name: opts?.name ?? id,
      category,
      arch: opts?.arch,
      tags: opts?.tags,
      lora_anchor: opts?.hasLoraAnchor ? { node_id: "1" } : undefined,
      fields: opts?.hasImage ? [{ key: "input_image", label: "参考图", type: "image" }] : [{ key: "prompt", label: "提示词", type: "text" }],
    },
    workflow: {},
  } as unknown as Recipe;
}

function makeRunner(id: string, category: string, hasImage = false): RunnerSpec {
  return {
    id,
    name: id,
    category,
    command: ["tool"],
    vram_heavy: false,
    fields: hasImage ? [{ key: "input_image", label: "输入图", type: "image" }] : [],
  };
}

test("defaultRecipeID returns first recipe id or empty string", () => {
  assert.equal(defaultRecipeID([]), "");
  assert.equal(
    defaultRecipeID([makeRecipe("krea2-turbo-int8", "image"), makeRecipe("zimage-turbo-int8", "image")]),
    "krea2-turbo-int8"
  );
});

test("findRecipeByCapability filters category, image field, preferTag, and excludeID", () => {
  const recipes = [
    makeRecipe("krea2-turbo-int8", "image", { tags: ["photo"] }),
    makeRecipe("krea2-style-ref", "edit", { tags: ["style-transfer"], hasImage: true }),
    makeRecipe("flux3-klein-edit", "edit", { tags: ["instruction"], hasImage: true }),
    makeRecipe("text-only-edit", "edit", { tags: ["style-transfer"], hasImage: false }),
  ];

  assert.equal(findRecipeByCapability(recipes, "IMAGE")?.schema.id, "krea2-turbo-int8");
  assert.equal(
    findRecipeByCapability(recipes, "edit", { requireImage: true, preferTag: "style" })?.schema.id,
    "krea2-style-ref"
  );
  assert.equal(
    findRecipeByCapability(recipes, "edit", { requireImage: true, excludeID: "krea2-style-ref" })?.schema.id,
    "flux3-klein-edit"
  );
  assert.equal(findRecipeByCapability(recipes, "video"), null);
});

test("findRunnerByCategory matches case-insensitively and honors requireImage", () => {
  const runners = [
    makeRunner("voxcpm2-tts", "audio", false),
    makeRunner("seedvr2-7b", "upscale", true),
    makeRunner("batch-upscale", "upscale", false),
  ];

  assert.equal(findRunnerByCategory(runners, "AUDIO")?.id, "voxcpm2-tts");
  assert.equal(findRunnerByCategory(runners, "upscale", true)?.id, "seedvr2-7b");
  assert.equal(findRunnerByCategory(runners, "audio", true), null);
  assert.equal(findRunnerByCategory(runners, "3d"), null);
});

test("findRecipeForLoraArch matches architecture tokens and falls back safely", () => {
  const withLora = [
    makeRecipe("sdxl-film-portrait", "image", { arch: "SDXL", hasLoraAnchor: true }),
    makeRecipe("krea2-turbo-int8", "image", { arch: "Krea2", hasLoraAnchor: true }),
    makeRecipe("no-lora-video", "video", { arch: "MiniMax H3", hasLoraAnchor: false }),
  ];

  assert.equal(findRecipeForLoraArch(withLora, "Krea2")?.schema.id, "krea2-turbo-int8");
  assert.equal(findRecipeForLoraArch(withLora, "NoobAI / SDXL")?.schema.id, "sdxl-film-portrait");
  assert.equal(findRecipeForLoraArch(withLora, "UnknownArch")?.schema.id, "sdxl-film-portrait");

  const withoutLora = [makeRecipe("first-only", "image", { hasLoraAnchor: false })];
  assert.equal(findRecipeForLoraArch(withoutLora, "Krea2")?.schema.id, "first-only");
  assert.equal(findRecipeForLoraArch([], "Krea2"), null);
});
