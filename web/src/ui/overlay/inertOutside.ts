import { useCallback } from 'react';

/**
 * Elements a modal layer keeps reachable wherever they sit on the page, with their ancestors: live
 * regions and what Radix excludes from its own hiding (the toasts' region, so toasts are still
 * announced, focusable with F8 and paused on hover). The same selector as Radix's hideOthers
 * (@radix-ui/utils aria-hidden).
 */
const KEPT = '[aria-live], [data-radix-aria-hidden-exclude]';

/** Elements never marked: Radix's focus guards (they keep the focus inside the layer) and non-content. */
const SPARED = '[data-radix-focus-guard], script, style, template, link, meta';

/**
 * Makes everything on the page outside `layer` inert (the `inert` attribute): nothing behind can take
 * the focus, a click or a screen reader's attention. Walks down from the body as Radix's hideOthers
 * does: the layer and every KEPT element stay whole, their ancestors stay, and every other sibling
 * along the way is marked; those already inert are left as they are. Returns the undo, which takes
 * `inert` off only the elements this marked.
 *
 * Radix's modal Menu and Popover hide the page with aria-hidden alone, which leaves focusable
 * elements under aria-hidden (axe aria-hidden-focus); inert is what docs/assumptions/design-system.md
 * A26 promises.
 */
export function inertOutside(layer: Element): () => void {
  const body = layer.ownerDocument.body;
  if (layer === body || !body.contains(layer)) return () => undefined;
  const whole = new Set<Element>([layer, ...body.querySelectorAll(KEPT)]);
  const ancestors = new Set<Element>();
  for (const target of whole) {
    for (let n = target.parentElement; n !== null && n !== body; n = n.parentElement) ancestors.add(n);
  }
  const marked: Element[] = [];
  const walk = (parent: Element): void => {
    for (const child of parent.children) {
      if (whole.has(child)) continue;
      if (ancestors.has(child)) walk(child);
      else if (!child.hasAttribute('inert') && !child.matches(SPARED)) marked.push(child);
    }
  };
  walk(body);
  for (const el of marked) el.setAttribute('inert', '');
  return () => {
    for (const el of marked) el.removeAttribute('inert');
  };
}

/**
 * A callback ref for a modal layer's content: while it is mounted (open) and `modal` holds, the page
 * outside it is inert; when it unmounts (closes), the page is as it was.
 */
export function useInertOutside(modal: boolean): (node: HTMLElement | null) => (() => void) | undefined {
  return useCallback(
    (node: HTMLElement | null) => {
      if (!modal || node === null) return undefined;
      return inertOutside(node);
    },
    [modal],
  );
}
