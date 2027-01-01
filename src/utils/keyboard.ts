// 快捷键守卫：输入框聚焦时，单键快捷键（←/→/C 等）不触发，
// 避免与打字、光标移动冲突。Ctrl+Enter 这类组合键由调用方单独放行。

interface EditableLike {
  tagName?: string;
  isContentEditable?: boolean;
}

export function isEditableTarget(target: unknown): boolean {
  if (!target || typeof target !== "object") return false;
  const el = target as EditableLike;
  if (el.isContentEditable) return true;
  const tag = (el.tagName || "").toUpperCase();
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}
