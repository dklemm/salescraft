// The token file (docs/proposals/design-system.md §3.1): tokens.css is the one source of visual
// values. No other stylesheet holds a colour literal; the scales and the names components use exist
// in both themes.
import fc from 'fast-check';

import { parseHex } from './contrast';
import { LINE_COLOURS, lineColourTokens } from './lineColours';
import { parseTokens, resolveToken, splitLightDark } from './tokenFile';
import tokensCss from './tokens.css?raw';

const COLOUR_LITERAL = /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/i;

/** The colour literals in a stylesheet, comments left out. */
function colourLiterals(css: string): string[] {
  const code = css.replace(/\/\*[\s\S]*?\*\//g, '');
  return code
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => COLOUR_LITERAL.test(line));
}

describe('colour literals', () => {
  const stylesheets = import.meta.glob<string>('/src/**/*.css', {
    query: '?raw',
    import: 'default',
    eager: true,
  });

  it('finds the stylesheets', () => {
    expect(Object.keys(stylesheets)).toEqual(
      expect.arrayContaining(['/src/index.css', '/src/ui/theme/tokens.css', '/src/ui/theme/base.css']),
    );
  });

  it('appear in tokens.css only', () => {
    const found = Object.entries(stylesheets)
      .filter(([path]) => path !== '/src/ui/theme/tokens.css')
      .flatMap(([path, css]) => colourLiterals(css).map((line) => `${path}: ${line}`));
    expect(found).toEqual([]);
  });

  it('are recognised in every notation, and tokens and comments are not', () => {
    for (const css of [
      'color: #fff;',
      'color: #1b1f27cc;',
      'background: rgb(0 0 0 / 12%);',
      'color: rgba(0,0,0,.5);',
      'color: hsl(220 10% 50%);',
      'color: oklch(0.6 0.2 270);',
      'color: color(display-p3 1 0 0);',
    ]) {
      expect(colourLiterals(css), css).toHaveLength(1);
    }
    for (const css of ['color: var(--fg);', '/* #fff */ color: var(--fg);', '#root { margin: 0; }']) {
      expect(colourLiterals(css), css).toEqual([]);
    }
  });
});

const DECLARED = new Set(Array.from(tokensCss.matchAll(/(--[\w-]+)\s*:/g), (m) => m[1]));

/**
 * The custom properties a stylesheet reads that tokens.css does not declare, comments left out. Radix
 * sets --radix-* on its elements itself, so those are allowed.
 */
function undeclaredTokens(css: string): string[] {
  const code = css.replace(/\/\*[\s\S]*?\*\//g, '');
  return Array.from(code.matchAll(/var\(\s*(--[\w-]+)/g), (m) => m[1] ?? '').filter(
    (name) => !DECLARED.has(name) && !name.startsWith('--radix-'),
  );
}

// Every stylesheet takes its values from the tokens: every custom property it reads is declared in
// tokens.css, so a typo or a removed token fails here rather than falling back silently in the
// browser. The components' and the screens' CSS Modules, index.css and base.css alike (docs/SPEC.md
// R-5.1.6).
describe('stylesheets', () => {
  const sheets = import.meta.glob<string>('/src/**/*.css', {
    query: '?raw',
    import: 'default',
    eager: true,
  });
  const readers = Object.entries(sheets).filter(([path]) => path !== '/src/ui/theme/tokens.css');

  it('are found in every component folder and in the screens', () => {
    expect(readers.map(([path]) => path)).toEqual(
      expect.arrayContaining([
        '/src/index.css',
        '/src/ui/theme/base.css',
        '/src/ui/base/Button.module.css',
        '/src/ui/overlay/Dialog.module.css',
        '/src/ui/data/Table.module.css',
        '/src/features/members/Members.module.css',
      ]),
    );
  });

  it.each(readers)('%s reads only declared tokens', (_, css) => {
    expect(undeclaredTokens(css)).toEqual([]);
  });

  // The clean-up of step 10 (docs/proposals/design-system.md §3.3): the screens' global classes left
  // index.css; what remains are the four classes the app's frame outside features/ still names.
  it('leave index.css only the classes the app frame names, and no element styles', () => {
    const code = (sheets['/src/index.css'] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
    const selectors = Array.from(code.matchAll(/([^{}]+)\{/g), (m) => (m[1] ?? '').trim());
    expect(selectors).toEqual(['.auth', '.loading', '.error', '.notice']);
  });

  it('would catch an unknown token, and allow what Radix sets', () => {
    expect(
      undeclaredTokens(
        'a { color: var(--fg); margin: var(--spcae-2); width: var( --radix-popper-anchor-width); } /* var(--x) */',
      ),
    ).toEqual(['--spcae-2']);
  });
});

describe('tokens.css', () => {
  const tokens = parseTokens(tokensCss);
  const steps = (scale: string, numbers: number[]) => numbers.map((n) => `--${scale}-${String(n)}`);
  const twelve = Array.from({ length: 12 }, (_, i) => i + 1);
  const colours = [
    ...steps('gray', twelve),
    ...steps('accent', twelve),
    ...['red', 'amber', 'green'].flatMap((s) => steps(s, [3, 9, 11])),
    '--red-10',
    ...[
      '--bg',
      '--bg-subtle',
      '--bg-raised',
      '--bg-hover',
      '--bg-active',
      '--fg',
      '--fg-muted',
      '--border',
      '--border-strong',
      '--accent',
      '--accent-hover',
      '--accent-subtle',
      '--accent-text',
      '--accent-fg',
      '--danger',
      '--danger-subtle',
      '--danger-solid',
      '--danger-solid-hover',
      '--danger-fg',
      '--warning',
      '--warning-subtle',
      '--warning-solid',
      '--warning-fg',
      '--success',
      '--success-subtle',
      '--success-solid',
      '--success-fg',
      '--focus-ring',
    ],
  ];

  it('declares every colour as a #rrggbb in both themes', () => {
    for (const name of colours) {
      for (const scheme of ['light', 'dark'] as const) {
        expect(() => parseHex(resolveToken(tokens, name, scheme)), `${name} (${scheme})`).not.toThrow();
      }
    }
  });

  // The line colours (docs/SPEC.md R-3.2.1, R-5.1.12): three tokens each, a light and a dark value.
  const lineTokens = LINE_COLOURS.flatMap((c) => Object.values(lineColourTokens(c)));

  it('declares the twelve line colours, each a solid, a subtle background and a text colour', () => {
    expect(LINE_COLOURS).toEqual([
      'indigo',
      'blue',
      'cyan',
      'teal',
      'green',
      'lime',
      'amber',
      'orange',
      'tomato',
      'pink',
      'violet',
      'brown',
    ]);
    expect(lineTokens).toHaveLength(36);
    for (const name of lineTokens) {
      const [light, dark] = splitLightDark(tokens.get(name) ?? '');
      expect(() => parseHex(light), `${name} (light)`).not.toThrow();
      expect(() => parseHex(dark), `${name} (dark)`).not.toThrow();
      expect(light, name).not.toBe(dark);
    }
    const declared = Array.from(tokens.keys()).filter((name) => name.startsWith('--line-'));
    expect(declared.sort()).toEqual([...lineTokens].sort());
  });

  it('keeps the line swatches apart from each other in both themes', () => {
    // No two swatches the same colour, and no two the same hue and lightness: at least one channel
    // differs by a visible amount. The names beside them carry the meaning (WCAG 1.4.1).
    for (const scheme of ['light', 'dark'] as const) {
      const solids = LINE_COLOURS.map((c) =>
        parseHex(resolveToken(tokens, lineColourTokens(c).solid, scheme)),
      );
      for (let i = 0; i < solids.length; i++) {
        for (let j = i + 1; j < solids.length; j++) {
          const [a, b] = [solids[i], solids[j]];
          if (!a || !b) throw new Error('missing swatch');
          const distance = Math.max(Math.abs(a.r - b.r), Math.abs(a.g - b.g), Math.abs(a.b - b.b));
          expect(
            distance,
            `${scheme}: ${String(LINE_COLOURS[i])} and ${String(LINE_COLOURS[j])}`,
          ).toBeGreaterThan(24);
        }
      }
    }
  });

  it('gives the scales a light and a dark value', () => {
    for (const name of [...steps('gray', twelve), ...steps('accent', twelve)]) {
      const [light, dark] = splitLightDark(tokens.get(name) ?? '');
      expect(light, name).not.toBe(dark);
    }
  });

  it('orders the grey scale from the background to the text in each theme', () => {
    const luminance = (name: string, scheme: 'light' | 'dark') => {
      const { r, g, b } = parseHex(resolveToken(tokens, name, scheme));
      return r + g + b;
    };
    const greys = steps('gray', twelve);
    for (let i = 1; i < greys.length; i++) {
      const [prev, next] = [greys[i - 1] ?? '', greys[i] ?? ''];
      expect(luminance(next, 'light'), `${next} light`).toBeLessThan(luminance(prev, 'light'));
      expect(luminance(next, 'dark'), `${next} dark`).toBeGreaterThan(luminance(prev, 'dark'));
    }
  });

  it('puts space on a 4 px grid', () => {
    for (const n of twelve) expect(tokens.get(`--space-${String(n)}`)).toBe(`${String(4 * n)}px`);
  });

  it('has the type scale, radii, shadows, motion, focus and density', () => {
    expect(['12px', '13px', '14px', '16px', '20px', '24px', '30px']).toEqual(
      ['xs', 'sm', 'md', 'lg', 'xl', '2xl', '3xl'].map((s) => tokens.get(`--text-${s}`)),
    );
    expect(['4px', '6px', '8px', '12px']).toEqual(
      [1, 2, 3, 4].map((n) => tokens.get(`--radius-${String(n)}`)),
    );
    for (const name of ['--shadow-1', '--shadow-2', '--shadow-3'])
      expect(tokens.get(name)).toContain('light-dark(');
    expect(['120ms', '180ms', '240ms']).toEqual([1, 2, 3].map((n) => tokens.get(`--duration-${String(n)}`)));
    expect(tokens.get('--focus-ring-width')).toBe('2px');
    expect(tokens.get('--control-height')).toBe('32px');
    expect(tokens.get('--row-height')).toBe('36px');
  });

  it('follows the system unless data-theme pins a scheme', () => {
    expect(tokensCss).toMatch(/:root\s*\{\s*color-scheme: light dark;/);
    expect(tokensCss).toMatch(/:root\[data-theme='light'\]\s*\{\s*color-scheme: light;\s*\}/);
    expect(tokensCss).toMatch(/:root\[data-theme='dark'\]\s*\{\s*color-scheme: dark;\s*\}/);
  });

  it('turns motion off under prefers-reduced-motion and enlarges targets under a coarse pointer', () => {
    expect(tokensCss).toMatch(
      /@media \(prefers-reduced-motion: reduce\)\s*\{\s*:root\s*\{[^}]*--duration-1: 0ms/,
    );
    expect(tokensCss).toMatch(/@media \(pointer: coarse\)\s*\{\s*:root\s*\{[^}]*--control-height: 40px/);
  });
});

describe('the token parser', () => {
  const value = fc.oneof(
    fc.constantFrom('#fff', '#1b1f27', 'var(--gray-1)', 'var(--a, #fff)', 'rgb(0 0 0 / 40%)'),
    fc.stringMatching(/^#[0-9a-f]{6}$/),
  );

  it('splits light-dark() at its top-level comma, nested functions included', () => {
    fc.assert(
      fc.property(value, value, (light, dark) => {
        const [l, d] = splitLightDark(`light-dark(${light},   ${dark})`);
        return l === light && d === dark;
      }),
    );
  });

  it('gives a plain value to both schemes', () => {
    fc.assert(fc.property(value, (v) => splitLightDark(v).every((part) => part === v)));
  });

  it('refuses malformed light-dark()', () => {
    for (const bad of ['light-dark(#fff)', 'light-dark(#fff, #000', 'light-dark(#fff, #000) x']) {
      expect(() => splitLightDark(bad), bad).toThrow(/light-dark/);
    }
  });

  it('follows var() and refuses cycles, unknown names and duplicates', () => {
    const tokens = parseTokens(
      ':root { --a: light-dark(#111111, var(--b)); --b: #222222; /* --c: #333; */ --c: var(--d); --d: var(--c); }',
    );
    expect(resolveToken(tokens, '--a', 'light')).toBe('#111111');
    expect(resolveToken(tokens, '--a', 'dark')).toBe('#222222');
    expect(() => resolveToken(tokens, '--c', 'light')).toThrow(/cycle/);
    expect(() => resolveToken(tokens, '--x', 'light')).toThrow(/not declared/);
    expect(() => parseTokens(':root { --a: 1px; --a: 2px; }')).toThrow(/declared twice/);
    expect(() => parseTokens('.x { --a: 1px; }')).toThrow(/no :root/);
    expect(() => parseTokens(':root { --a: 1px;')).toThrow(/unclosed/);
  });

  it('reads only the first :root block', () => {
    const tokens = parseTokens(':root { --a: 1px; } @media (pointer: coarse) { :root { --a: 2px; } }');
    expect(tokens.get('--a')).toBe('1px');
  });
});

// The layers (found by web/e2e: a Select's options and a Menu opened inside a Dialog or Drawer showed
// behind it). Floating content can be opened from inside a modal, so its layer is above the modal's;
// toasts and tooltips stay above both.
describe('layers', () => {
  const tokens = parseTokens(tokensCss);
  const layer = (name: string): number => {
    const value = tokens.get(name);
    if (value === undefined) throw new Error(`${name} is not declared`);
    return Number(value);
  };
  const sheets = import.meta.glob<string>('/src/**/*.css', {
    query: '?raw',
    import: 'default',
    eager: true,
  });
  /** The layer tokens a stylesheet's rule for the class reads in its z-index. */
  const zIndexOf = (path: string, className: string): string[] => {
    const code = (sheets[path] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
    const rule = new RegExp(`\\.${className}\\s*\\{([^}]*)\\}`).exec(code)?.[1] ?? '';
    return Array.from(rule.matchAll(/z-index:\s*var\((--z-[\w-]+)\)/g), (m) => m[1] ?? '');
  };

  it('stack the page, sticky parts, modals, floating content, toasts and tooltips in that order', () => {
    const order = ['--z-base', '--z-sticky', '--z-modal', '--z-popover', '--z-toast', '--z-tooltip'].map(
      layer,
    );
    expect(order.every((z) => Number.isInteger(z))).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(new Set(order).size).toBe(order.length);
  });

  it('put dialogs and drawers on the modal layer', () => {
    expect(zIndexOf('/src/ui/overlay/Dialog.module.css', 'scrim')).toEqual(['--z-modal']);
    expect(zIndexOf('/src/ui/overlay/Dialog.module.css', 'panel')).toEqual(['--z-modal']);
  });

  it('put select lists, menus and popovers above the modal layer, so they show over a dialog', () => {
    expect(zIndexOf('/src/ui/base/Select.module.css', 'content')).toEqual(['--z-popover']);
    expect(zIndexOf('/src/ui/overlay/Floating.module.css', 'surface')).toEqual(['--z-popover']);
  });

  it('put toasts on the toast layer', () => {
    const toast = sheets['/src/ui/overlay/Toast.module.css'] ?? '';
    expect(Array.from(toast.matchAll(/z-index:\s*var\((--z-[\w-]+)\)/g), (m) => m[1])).toEqual(['--z-toast']);
  });
});
