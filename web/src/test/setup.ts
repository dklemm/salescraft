import '@testing-library/jest-dom/vitest';

import { act, cleanup } from '@testing-library/react';

// What Radix's menus ask of the browser that jsdom lacks.
class ResizeObserverStub {
  observe() {
    return undefined;
  }
  unobserve() {
    return undefined;
  }
  disconnect() {
    return undefined;
  }
}
globalThis.ResizeObserver = ResizeObserverStub;
Element.prototype.scrollIntoView = function scrollIntoView() {
  return undefined;
};
Element.prototype.hasPointerCapture = () => false;
Element.prototype.releasePointerCapture = () => undefined;

// Animation frames run inside act. Radix's toast announcer sets state two frames after a toast opens;
// on a loaded machine those frames ran after a test's last act() and React warned, failing whichever
// test ended just after a toast (src/test/setup.test.tsx).
const requestFrame = window.requestAnimationFrame.bind(window);
window.requestAnimationFrame = (callback) =>
  requestFrame((time) => {
    act(() => {
      callback(time);
    });
  });

// A test fails on any console error or warning it did not expect (React's act() warnings, failed
// prop types, unhandled query errors): CLAUDE.md "Observable, with quiet logs".
let consoleCalls: unknown[][] = [];
beforeEach(() => {
  consoleCalls = [];
  for (const level of ['error', 'warn'] as const) {
    vi.spyOn(console, level).mockImplementation((...args: unknown[]) => {
      consoleCalls.push([level, ...args]);
    });
  }
  window.localStorage.clear();
  document.documentElement.removeAttribute('data-theme');
  window.history.replaceState(null, '', '/');
});

afterEach(() => {
  cleanup();
  expect(
    consoleCalls.map((c) => c.map(String).join(' ').slice(0, 400)),
    'console errors or warnings',
  ).toEqual([]);
});
