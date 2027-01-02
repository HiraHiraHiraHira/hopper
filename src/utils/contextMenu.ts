export interface MenuPoint {
  left: number;
  top: number;
}

/**
 * Clamps a context menu's anchor coordinates within the viewport with an 8px safety margin,
 * flipping left or upward automatically when triggered near the right or bottom window edges.
 */
export function clampMenuPosition(
  x: number,
  y: number,
  menuW: number,
  menuH: number,
  viewW: number,
  viewH: number,
  margin = 8
): MenuPoint {
  let left = x;
  let top = y;
  if (left + menuW > viewW - margin) {
    left = Math.max(margin, x - menuW);
  }
  if (top + menuH > viewH - margin) {
    top = Math.max(margin, y - menuH);
  }
  left = Math.min(Math.max(margin, left), Math.max(margin, viewW - menuW - margin));
  top = Math.min(Math.max(margin, top), Math.max(margin, viewH - menuH - margin));
  return { left: Math.round(left), top: Math.round(top) };
}

export interface ContextTargetLike {
  tagName?: string;
  isContentEditable?: boolean;
  closest?: (selector: string) => unknown;
}

/**
 * Allows the OS/WebView native context menu ONLY inside editable text inputs or when
 * the user has actively selected selectable text (so copy/paste still works naturally),
 * suppressing browser chrome actions (Back / Save as / Print / More tools) everywhere else.
 */
export function shouldAllowNativeContextMenu(
  target: ContextTargetLike | null | undefined,
  selectedText: string
): boolean {
  if (!target) return false;
  const tag = (target.tagName || "").toUpperCase();
  if (tag === "INPUT" || tag === "TEXTAREA" || target.isContentEditable) {
    return true;
  }
  if (typeof target.closest === "function") {
    if (target.closest("input, textarea, [contenteditable='true']")) {
      return true;
    }
    if (
      selectedText.trim().length > 0 &&
      target.closest(".selectable, pre, code, .code-block")
    ) {
      return true;
    }
  }
  return false;
}
