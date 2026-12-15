// WCAG 2.2 contrast of the tokens (docs/proposals/design-system.md §3.1 and §5): every text pair at
// least 4.5:1 (1.4.3), every border, solid fill and focus-ring pair at least 3:1 (1.4.11), in both
// themes, read from tokens.css itself with light-dark() split.
import fc from 'fast-check';

import { contrastRatio, parseHex, relativeLuminance, type Rgb } from './contrast';
import { LINE_COLOURS, lineColourTokens } from './lineColours';
import { parseTokens, resolveToken, type Scheme } from './tokenFile';
import tokensCss from './tokens.css?raw';

const rgb = fc.record({
  r: fc.integer({ min: 0, max: 255 }),
  g: fc.integer({ min: 0, max: 255 }),
  b: fc.integer({ min: 0, max: 255 }),
});
const hex = ({ r, g, b }: Rgb) => `#${[r, g, b].map((c) => c.toString(16).padStart(2, '0')).join('')}`;

describe('contrastRatio', () => {
  it('is 21 for black on white and 1 for equal colours', () => {
    expect(contrastRatio(parseHex('#000'), parseHex('#ffffff'))).toBeCloseTo(21, 10);
    fc.assert(fc.property(rgb, (c) => contrastRatio(c, c) === 1));
  });

  it('is symmetric and between 1 and 21', () => {
    fc.assert(
      fc.property(rgb, rgb, (a, b) => {
        const ratio = contrastRatio(a, b);
        return ratio === contrastRatio(b, a) && ratio >= 1 && ratio <= 21 + 1e-9;
      }),
    );
  });

  it('grows as the lighter colour lightens', () => {
    fc.assert(
      fc.property(rgb, rgb, (a, b) => {
        const [dark, light] = relativeLuminance(a) <= relativeLuminance(b) ? [a, b] : [b, a];
        return contrastRatio(dark, parseHex('#ffffff')) >= contrastRatio(dark, light) - 1e-9;
      }),
    );
  });

  it('matches the published values of known pairs', () => {
    // #767676 on white is the classic 4.54:1, the lightest grey passing AA on white.
    expect(contrastRatio(parseHex('#767676'), parseHex('#fff'))).toBeCloseTo(4.54, 2);
    expect(contrastRatio(parseHex('#777777'), parseHex('#fff'))).toBeLessThan(4.5);
  });
});

describe('parseHex', () => {
  it('reads any #rrggbb and its #rgb short form', () => {
    fc.assert(fc.property(rgb, (c) => JSON.stringify(parseHex(hex(c))) === JSON.stringify(c)));
    expect(parseHex('#abc')).toEqual(parseHex('#aabbcc'));
    expect(parseHex('#ABCDEF')).toEqual(parseHex('#abcdef'));
  });

  it('refuses anything else', () => {
    for (const bad of ['', 'red', '#ab', '#abcd', '#abcdef12', 'abcdef', '#ggg', 'rgb(0 0 0)']) {
      expect(() => parseHex(bad), bad).toThrow(/not a #rgb or #rrggbb colour/);
    }
  });
});

// Foreground tokens and the backgrounds each is used on, including the pairs the component stylesheets
// in web/src/ui/base, web/src/ui/overlay, web/src/ui/data and web/src/ui/kanban make (hover fills, the
// switch thumb, hover borders, the tooltip's light text on its dark fill, a selected table row's text and
// its stacked card's column labels on --accent-subtle, the board's Won and Lost drop zones' labels on
// --success-subtle and --danger-subtle, the command palette's highlighted item's muted icon and "then" on
// --bg-active).
const TEXT: [string, string[]][] = [
  [
    '--fg',
    [
      '--bg',
      '--bg-subtle',
      '--bg-raised',
      '--bg-hover',
      '--bg-active',
      '--accent-subtle',
      '--success-subtle',
      '--danger-subtle',
    ],
  ],
  ['--fg-muted', ['--bg', '--bg-subtle', '--bg-raised', '--bg-hover', '--bg-active', '--accent-subtle']],
  ['--accent-text', ['--bg', '--bg-subtle', '--bg-raised', '--accent-subtle']],
  ['--accent-fg', ['--accent', '--accent-hover']],
  ['--danger', ['--bg', '--bg-subtle', '--bg-raised', '--danger-subtle']],
  ['--danger-fg', ['--danger-solid', '--danger-solid-hover']],
  ['--warning', ['--bg', '--bg-subtle', '--bg-raised', '--warning-subtle']],
  ['--warning-fg', ['--warning-solid']],
  ['--success', ['--bg', '--bg-subtle', '--bg-raised', '--success-subtle']],
  ['--success-fg', ['--success-solid']],
  // The tooltip (overlay/Floating.module.css): the reverse of the page's text on its background.
  ['--gray-1', ['--gray-12']],
];
const NON_TEXT: [string, string[]][] = [
  ['--border-strong', ['--bg', '--bg-subtle', '--bg-raised']],
  // Hover border of inputs, checkboxes and radios.
  ['--gray-9', ['--bg', '--bg-subtle', '--bg-raised']],
  // The switch thumb on its track, off and on.
  ['--bg-raised', ['--gray-8', '--accent']],
  ['--focus-ring', ['--bg', '--bg-subtle', '--bg-raised']],
  ['--accent', ['--bg', '--bg-subtle', '--bg-raised']],
  ['--danger-solid', ['--bg', '--bg-subtle', '--bg-raised']],
  ['--warning-solid', ['--bg', '--bg-subtle', '--bg-raised']],
  ['--success-solid', ['--bg', '--bg-subtle', '--bg-raised']],
];

// The line colours (docs/SPEC.md R-3.2.1, R-5.1.12): each line's text on its subtle background (a line
// badge) and on the page; its solid swatch (the dot of a badge, the line switcher, the colour picker)
// on the page, the hover and pressed fills, a menu's or a select's highlighted item (--accent-subtle)
// and its own subtle background.
const LINE_TEXT: [string, string[]][] = LINE_COLOURS.map((colour) => {
  const { subtle, text } = lineColourTokens(colour);
  return [text, [subtle, '--bg', '--bg-subtle', '--bg-raised']];
});
const LINE_SOLID: [string, string[]][] = LINE_COLOURS.map((colour) => {
  const { solid, subtle } = lineColourTokens(colour);
  return [
    solid,
    ['--bg', '--bg-subtle', '--bg-raised', '--bg-hover', '--bg-active', '--accent-subtle', subtle],
  ];
});

describe('the tokens', () => {
  const tokens = parseTokens(tokensCss);
  const ratio = (fg: string, bg: string, scheme: Scheme) =>
    contrastRatio(parseHex(resolveToken(tokens, fg, scheme)), parseHex(resolveToken(tokens, bg, scheme)));
  const failures = (pairs: [string, string[]][], min: number) =>
    (['light', 'dark'] as const).flatMap((scheme) =>
      pairs.flatMap(([fg, bgs]) =>
        bgs
          .map((bg) => ({ scheme, fg, bg, ratio: ratio(fg, bg, scheme) }))
          .filter((pair) => pair.ratio < min)
          .map((pair) => `${pair.scheme}: ${pair.fg} on ${pair.bg} is ${pair.ratio.toFixed(2)}:1`),
      ),
    );

  it('give text at least 4.5:1 in both themes (WCAG 1.4.3)', () => {
    expect(failures(TEXT, 4.5)).toEqual([]);
  });

  it('give borders, solid fills and the focus ring at least 3:1 in both themes (WCAG 1.4.11)', () => {
    expect(failures(NON_TEXT, 3)).toEqual([]);
  });

  it('give each line colour readable text and a visible swatch in both themes (WCAG 1.4.3, 1.4.11)', () => {
    expect(LINE_TEXT).toHaveLength(12);
    expect(failures(LINE_TEXT, 4.5)).toEqual([]);
    expect(failures(LINE_SOLID, 3)).toEqual([]);
  });

  it('differ between the themes', () => {
    expect(resolveToken(tokens, '--bg', 'light')).not.toBe(resolveToken(tokens, '--bg', 'dark'));
    expect(ratio('--fg', '--bg', 'light')).toBeGreaterThan(12);
    expect(ratio('--fg', '--bg', 'dark')).toBeGreaterThan(12);
  });
});
