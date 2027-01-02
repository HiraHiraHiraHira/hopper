import type { FieldSpec } from "../mygo";

export interface MergedFieldOptions {
  options: string[];
  hasDynamicOptions: boolean;
  isCustomValue: boolean;
}

/**
 * Merges live ComfyUI /object_info options (or offline catalog fallbacks) with static
 * schema options and the active value without silently discarding custom user entries.
 */
export function mergeDynamicOptions(
  field: Pick<FieldSpec, "options" | "default">,
  dynamicOptions: string[] | undefined,
  currentValue: unknown
): MergedFieldOptions {
  const seen = new Set<string>();
  const out: string[] = [];
  const add = (raw: string) => {
    const s = raw.trim();
    if (!s || seen.has(s)) return;
    seen.add(s);
    out.push(s);
  };

  const dyn = Array.isArray(dynamicOptions) ? dynamicOptions : [];
  for (const opt of dyn) add(opt);
  for (const opt of field.options || []) add(opt);

  const cur = String(currentValue ?? field.default ?? "").trim();
  let isCustomValue = false;
  if (cur && !seen.has(cur)) {
    isCustomValue = true;
    out.unshift(cur);
  }

  return {
    options: out,
    hasDynamicOptions: dyn.length > 0,
    isCustomValue,
  };
}
