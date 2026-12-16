import { useLayoutEffect, useState } from 'react';

/**
 * Whether an element's content is taller than the element (it scrolls), kept up to date as the element
 * is resized (the window, the panel) and as its content changes. Give the setter as the element's `ref`.
 * A scrolling region must be reachable from the keyboard (WCAG 2.1.1; axe `scrollable-region-focusable`):
 * a Dialog's body with only text in it would otherwise be one keyboard users cannot scroll.
 * While the element itself holds the focus it counts as scrolling, so it stays a Tab stop and the focus
 * does not fall out of it (to the document's body) when its content comes to fit; it is measured again
 * when it loses the focus.
 */
export function useScrolls(): [(element: HTMLElement | null) => void, boolean] {
  const [element, setElement] = useState<HTMLElement | null>(null);
  const [scrolls, setScrolls] = useState(false);
  useLayoutEffect(() => {
    if (!element) return undefined;
    const overflows = () => element.scrollHeight > element.clientHeight;
    const measure = () => {
      setScrolls(overflows() || element.ownerDocument.activeElement === element);
    };
    const blurred = () => {
      setScrolls(overflows());
    };
    measure();
    element.addEventListener('blur', blurred);
    const resized = new ResizeObserver(measure);
    resized.observe(element);
    const changed = new MutationObserver(measure);
    changed.observe(element, { childList: true, subtree: true, characterData: true });
    return () => {
      element.removeEventListener('blur', blurred);
      resized.disconnect();
      changed.disconnect();
    };
  }, [element]);
  return [setElement, scrolls];
}
