// What the overlay tests share: the <style> element a modal overlay's scroll lock injects into the
// page's head (react-remove-scroll-bar, through react-style-singleton), which must carry the page's CSP
// nonce or the browser blocks it (docs/SPEC.md R-4.2.3).
import { act, fireEvent } from '@testing-library/react';
import { setNonce } from 'get-nonce';

/** The scroll lock's style element, while a modal overlay is open. */
export function scrollLockStyle(): HTMLStyleElement | undefined {
  return Array.from(document.head.querySelectorAll('style')).find((style) =>
    style.textContent.includes('data-scroll-locked'),
  );
}

/** Sets the page's nonce for the duration of a test (as app/csp.ts does at start). */
export function withNonce(nonce: string) {
  setNonce(nonce);
  onTestFinished(() => {
    setNonce('');
  });
}

/**
 * A press on the page outside the open overlay (beside its panel). The page behind a modal overlay
 * takes no pointer, so user-event refuses it; this sends the events Radix listens for, after the tick
 * on which it starts listening, and lets it act on them.
 */
export async function pressOutside() {
  await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
  fireEvent.pointerDown(document.body, { button: 0 });
  fireEvent.click(document.body);
  await act(() => Promise.resolve());
}
