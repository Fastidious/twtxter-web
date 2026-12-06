import { useEffect, useRef } from "react";
import { tinykeys } from "tinykeys";

/** True while a dialog, menu or the palette has the keyboard. */
export function overlayOpen(): boolean {
  return !!document.querySelector('[role="dialog"][data-state="open"], [role="menu"][data-state="open"], [cmdk-root]');
}

const activates = new Set(["Enter", "Space"]);

/** Enter and space belong to a focused button or link. */
function onControl(e: KeyboardEvent): boolean {
  const el = e.target as HTMLElement | null;
  return !!el?.closest?.(
    'button, a[href], [role="button"], [role="link"], [role="menuitem"], [role="option"], [role="radio"], [role="switch"], summary, select',
  );
}

/**
 * A binding returns false when it doesn't apply, and the key goes on to
 * the browser untouched.
 */
export type KeyMap = Record<string, (e: KeyboardEvent) => unknown>;

/**
 * Binds keys while the component is mounted. Typing in fields and open
 * overlays win: their keys never reach these bindings.
 */
export function useKeys(map: KeyMap, enabled = true) {
  const ref = useRef(map);
  ref.current = map;
  const names = Object.keys(map).join("|");
  useEffect(() => {
    if (!enabled) return;
    const wrapped: Record<string, (e: KeyboardEvent) => void> = {};
    for (const key of names.split("|")) {
      wrapped[key] = (e) => {
        // Something nearer the key already used it: a dialog closing on
        // Escape is gone from the page before the key gets here.
        if (e.defaultPrevented || overlayOpen()) return;
        if (activates.has(key) && onControl(e)) return;
        const fn = ref.current[key];
        if (!fn) return;
        if (fn(e) !== false) e.preventDefault();
      };
    }
    return tinykeys(window, wrapped);
  }, [enabled, names]);
}
