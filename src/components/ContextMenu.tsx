import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Check } from "lucide-react";
import { clampMenuPosition } from "../utils/contextMenu";

export type ContextMenuItem =
  | {
      kind?: "item";
      label: string;
      icon?: React.ReactNode;
      shortcut?: string;
      danger?: boolean;
      disabled?: boolean;
      active?: boolean;
      onSelect: () => void;
    }
  | {
      kind: "separator";
    }
  | {
      kind: "header";
      label: string;
    };

export interface ContextMenuState {
  x: number;
  y: number;
  items: ContextMenuItem[];
}

interface ContextMenuProps {
  menu: ContextMenuState | null;
  dark?: boolean;
  onClose: () => void;
}

export const ContextMenu: React.FC<ContextMenuProps> = ({ menu, dark, onClose }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number }>({ left: -9999, top: -9999 });
  const [focusIdx, setFocusIdx] = useState<number>(-1);

  useLayoutEffect(() => {
    if (!menu) return;
    const el = ref.current;
    const w = el ? el.offsetWidth : 210;
    const h = el ? el.offsetHeight : 220;
    setPos(clampMenuPosition(menu.x, menu.y, w, h, window.innerWidth, window.innerHeight));
    setFocusIdx(-1);
  }, [menu]);

  useEffect(() => {
    if (!menu) return;
    const onPointerDown = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        onClose();
      }
    };
    const onScroll = () => onClose();
    const onBlur = () => onClose();
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
        return;
      }
      const actionIndices = menu.items
        .map((it, i) => ((it.kind === undefined || it.kind === "item") && !it.disabled ? i : -1))
        .filter((i) => i >= 0);
      if (actionIndices.length === 0) return;

      if (e.key === "ArrowDown") {
        e.preventDefault();
        const curPos = actionIndices.indexOf(focusIdx);
        setFocusIdx(actionIndices[(curPos + 1) % actionIndices.length]);
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        const curPos = actionIndices.indexOf(focusIdx);
        setFocusIdx(actionIndices[(curPos - 1 + actionIndices.length) % actionIndices.length]);
      } else if (e.key === "Enter" && focusIdx >= 0) {
        const chosen = menu.items[focusIdx];
        if (chosen && (chosen.kind === undefined || chosen.kind === "item") && !chosen.disabled) {
          e.preventDefault();
          onClose();
          chosen.onSelect();
        }
      }
    };

    window.addEventListener("pointerdown", onPointerDown, true);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("blur", onBlur);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("pointerdown", onPointerDown, true);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("blur", onBlur);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [menu, focusIdx, onClose]);

  if (!menu || menu.items.length === 0) return null;

  return (
    <div
      ref={ref}
      className={`ctx-menu ${dark ? "ctx-menu-dark" : ""}`}
      role="menu"
      style={{ left: pos.left, top: pos.top }}
      onContextMenu={(e) => e.preventDefault()}
    >
      {menu.items.map((item, idx) => {
        if (item.kind === "separator") {
          return <div key={`sep-${idx}`} className="ctx-sep" role="separator" />;
        }
        if (item.kind === "header") {
          return (
            <div key={`hdr-${idx}`} className="ctx-header">
              {item.label}
            </div>
          );
        }
        return (
          <button
            key={`${item.label}-${idx}`}
            type="button"
            role="menuitem"
            disabled={item.disabled}
            className={`ctx-item ${item.danger ? "danger" : ""} ${focusIdx === idx ? "focused" : ""}`}
            onMouseEnter={() => setFocusIdx(idx)}
            onClick={() => {
              if (item.disabled) return;
              onClose();
              item.onSelect();
            }}
          >
            <span className="ctx-item-icon">
              {item.active ? <Check size={13} /> : item.icon || null}
            </span>
            <span className="ctx-item-label">{item.label}</span>
            {item.shortcut && <span className="ctx-item-kbd">{item.shortcut}</span>}
          </button>
        );
      })}
    </div>
  );
};
