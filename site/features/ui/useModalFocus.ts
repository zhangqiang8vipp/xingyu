"use client";

import { useEffect, useRef, type RefObject } from "react";

const FOCUSABLE = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type='hidden'])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

/**
 * Remembers the last focused element that lived outside any modal. Captured
 * with a single delegated listener because `autoFocus` inside a freshly
 * mounted dialog moves focus before passive effects run — by then
 * `document.activeElement` is already the dialog's own button.
 */
let lastOutsideFocus: HTMLElement | null = null;
let tracking = false;

export function installFocusTracker() {
  if (tracking || typeof document === "undefined") return;
  tracking = true;
  document.addEventListener(
    "focusin",
    (event) => {
      const target = event.target;
      if (!(target instanceof HTMLElement)) return;
      if (target.closest('[aria-modal="true"]')) return;
      lastOutsideFocus = target;
    },
    true,
  );
}

/**
 * Keeps keyboard focus inside a modal surface and returns it to the trigger
 * on close. Complements `aria-modal` (which screen readers honour but the
 * browser does not enforce): without this, Tab walks out behind the overlay.
 *
 * Attach the ref to the element that carries role="dialog". The hook assumes
 * the surface is mounted only while open, which is how every dialog in this
 * app is written.
 */
installFocusTracker();

export function useModalFocus(ref: RefObject<HTMLElement | null>, active = true, onEscape?: () => void) {
  const onEscapeRef = useRef(onEscape);
  useEffect(() => {
    onEscapeRef.current = onEscape;
  }, [onEscape]);

  useEffect(() => {
    if (!active) return;
    const root = ref.current;
    if (!root) return;
    installFocusTracker();

    const previous =
      lastOutsideFocus && document.contains(lastOutsideFocus)
        ? lastOutsideFocus
        : document.activeElement instanceof HTMLElement && !root.contains(document.activeElement)
          ? document.activeElement
          : null;
    const visible = () =>
      Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
        (el) => el.getClientRects().length > 0 && !el.hasAttribute("aria-hidden") && el.tabIndex !== -1,
      );

    if (!root.contains(document.activeElement)) visible()[0]?.focus();

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && onEscapeRef.current) {
        event.preventDefault();
        onEscapeRef.current();
        return;
      }
      if (event.key !== "Tab" || event.defaultPrevented) return;
      // A nested modal owns the keyboard while it is open.
      const active = document.activeElement;
      const owner = active instanceof Element ? active.closest('[aria-modal="true"]') : null;
      if (owner && owner !== root) return;
      const items = visible();
      if (!items.length) {
        event.preventDefault();
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      const outside = !root.contains(active);

      if (event.shiftKey && (active === first || outside)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (active === last || outside)) {
        event.preventDefault();
        first.focus();
      }
    };

    const onFocusIn = (event: FocusEvent) => {
      const target = event.target;
      if (!(target instanceof Node) || root.contains(target)) return;
      // Ignore focus that belongs to a nested modal layered above this one.
      const owner = target instanceof Element ? target.closest('[aria-modal="true"]') : null;
      if (owner && owner !== root) return;
      visible()[0]?.focus();
    };

    document.addEventListener("keydown", onKeyDown, true);
    document.addEventListener("focusin", onFocusIn, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
      document.removeEventListener("focusin", onFocusIn, true);
      if (previous && document.contains(previous)) previous.focus({ preventScroll: true });
    };
  }, [active, ref]);
}
