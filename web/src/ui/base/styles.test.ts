// The base components' stylesheets take their values from the tokens: every custom property they read
// is declared in tokens.css (or set by Radix on the element: --radix-*), so a typo or a removed token
// fails here rather than falling back silently in the browser.
import tokensCss from '../theme/tokens.css?raw';

const stylesheets = import.meta.glob<string>('./*.module.css', {
  query: '?raw',
  import: 'default',
  eager: true,
});

const declared = new Set(Array.from(tokensCss.matchAll(/(--[\w-]+)\s*:/g), (m) => m[1]));

describe('base component styles', () => {
  it('are found', () => {
    expect(Object.keys(stylesheets)).toEqual(
      expect.arrayContaining(['./Button.module.css', './Input.module.css', './Select.module.css']),
    );
  });

  it('read only declared tokens', () => {
    const unknown = Object.entries(stylesheets).flatMap(([path, css]) =>
      Array.from(css.matchAll(/var\((--[\w-]+)/g), (m) => m[1] ?? '')
        .filter((name) => !declared.has(name) && !name.startsWith('--radix-'))
        .map((name) => `${path}: ${name}`),
    );
    expect(unknown).toEqual([]);
  });

  it('would catch an unknown token', () => {
    expect(declared.has('--accent')).toBe(true);
    expect(declared.has('--acent')).toBe(false);
  });
});
