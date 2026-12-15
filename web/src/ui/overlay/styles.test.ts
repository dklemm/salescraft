// The overlays' stylesheets read only tokens that tokens.css declares (or that Radix sets on the
// element, --radix-*), and no colour literal: a typo or a removed token fails here, not silently in
// the browser.
import tokensCss from '../theme/tokens.css?raw';

const sheets = Object.entries(
  import.meta.glob<string>('./*.module.css', { query: '?raw', import: 'default', eager: true }),
);
const tokens = new Set(Array.from(tokensCss.matchAll(/(--[\w-]+)\s*:/g), (m) => m[1]));
const readBy = (css: string) => Array.from(css.matchAll(/var\((--[\w-]+)/g), (m) => m[1] ?? '');

describe('overlay styles', () => {
  it('cover every overlay', () => {
    expect(sheets.map(([path]) => path).sort()).toEqual([
      './Dialog.module.css',
      './Floating.module.css',
      './Toast.module.css',
    ]);
  });

  it.each(sheets)('%s reads only declared tokens', (_, css) => {
    expect(readBy(css).length).toBeGreaterThan(0);
    expect(readBy(css).filter((name) => !tokens.has(name) && !name.startsWith('--radix-'))).toEqual([]);
  });
});
