import type { Recipe, RunnerSpec } from "../mygo";

function hasFieldType(recipe: Recipe, fieldType: string): boolean {
  return (recipe.schema.fields || []).some((f) => f.type === fieldType);
}

export function defaultRecipeID(recipes: Recipe[]): string {
  return recipes[0]?.schema.id || "";
}

/**
 * Dynamically locates the best recipe matching a category and optional capabilities
 * (image input, preferred tag, excluded ID) without hardcoding any recipe IDs.
 */
export function findRecipeByCapability(
  recipes: Recipe[],
  category: string,
  opts?: {
    requireImage?: boolean;
    preferTag?: string;
    excludeID?: string;
  }
): Recipe | null {
  const cat = category.toLowerCase();
  const candidates = recipes.filter((r) => {
    if ((r.schema.category || "").toLowerCase() !== cat) return false;
    if (opts?.excludeID && r.schema.id === opts.excludeID) return false;
    if (opts?.requireImage && !hasFieldType(r, "image")) return false;
    return true;
  });
  if (candidates.length === 0) return null;

  if (opts?.preferTag) {
    const tag = opts.preferTag.toLowerCase();
    const tagged = candidates.find(
      (r) =>
        (r.schema.tags || []).some((t) => t.toLowerCase().includes(tag)) ||
        r.schema.id.toLowerCase().includes(tag)
    );
    if (tagged) return tagged;
  }
  return candidates[0];
}

/**
 * Dynamically matches a LoRA's architecture string to a compatible LoRA-capable recipe.
 */
export function findRecipeForLoraArch(recipes: Recipe[], loraArch: string): Recipe | null {
  const loraCapable = recipes.filter((r) => Boolean(r.schema.lora_anchor));
  if (loraCapable.length === 0) return recipes[0] || null;

  const tokens = loraArch
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter((t) => t.length >= 2);

  if (tokens.length > 0) {
    const matched = loraCapable.find((r) => {
      const target = `${r.schema.arch || ""} ${r.schema.id} ${r.schema.name}`.toLowerCase();
      return tokens.some((tok) => target.includes(tok));
    });
    if (matched) return matched;
  }
  return loraCapable[0];
}

/**
 * Dynamically finds an external CLI runner by category (e.g. "upscale", "audio", "3d").
 */
export function findRunnerByCategory(
  runners: RunnerSpec[],
  category: string,
  requireImage = false
): RunnerSpec | null {
  const cat = category.toLowerCase();
  return (
    runners.find((r) => {
      if ((r.category || "").toLowerCase() !== cat) return false;
      if (requireImage && !(r.fields || []).some((f) => f.type === "image")) return false;
      return true;
    }) || null
  );
}
