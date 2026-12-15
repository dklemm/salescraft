// The chart colours (docs/SPEC.md R-5.1.17): each of .chart1 … .chart4 in charts.module.css is built
// from the tokens and is at least 3:1 against the page's backgrounds and the outlined fill, in light and
// dark (WCAG 1.4.11), read from the stylesheets themselves.
import { contrastRatio, parseHex } from '../theme/contrast';
import { parseTokens, resolveToken, splitLightDark, type Scheme } from '../theme/tokenFile';
import tokensCss from '../theme/tokens.css?raw';
import floatingCss from '../overlay/Floating.module.css?raw';
import chartsCss from './charts.module.css?raw';
import { COLOURS } from './marks';

const tokens = parseTokens(tokensCss);

/** The `color` each .chartN class declares, by N. */
function chartColours(css: string): Map<number, string> {
  const code = css.replace(/\/\*[\s\S]*?\*\//g, '');
  return new Map(
    Array.from(code.matchAll(/\.chart(\d)\s*\{\s*color:\s*([^;]+);\s*\}/g), (m) => [
      Number(m[1]),
      (m[2] ?? '').trim(),
    ]),
  );
}

/** A value of the form var(--token) or light-dark(var(--a), var(--b)) in one scheme, as #rrggbb. */
function resolve(value: string, scheme: Scheme): string {
  const [light, dark] = splitLightDark(value);
  const ref = /^var\((--[\w-]+)\)$/.exec(scheme === 'light' ? light : dark);
  if (!ref?.[1]) throw new Error(`not a token reference: ${value}`);
  return resolveToken(tokens, ref[1], scheme);
}

// The backgrounds a chart sits on (a card on the page) and the outlined series' pale fill, which the
// hatched stripes and outlines are drawn over.
const SURFACES = ['--bg', '--bg-subtle', '--bg-raised', '--bg-hover'];

/** The background token a rule in a stylesheet declares, e.g. `.tooltipRaised` → `--bg-raised`. */
function backgroundOf(css: string, selector: string): string | undefined {
  const code = css.replace(/\/\*[\s\S]*?\*\//g, '');
  const rule = new RegExp(`\\.${selector}\\s*\\{([^}]*)\\}`).exec(code)?.[1] ?? '';
  return /(?:^|;)\s*background:\s*var\((--[\w-]+)\)\s*;/.exec(rule)?.[1];
}

describe('the chart colours', () => {
  const declared = chartColours(chartsCss);

  it('are declared for each of the four colours, from tokens', () => {
    expect([...declared.keys()].sort()).toEqual([...COLOURS]);
    for (const value of declared.values()) {
      expect(value).toMatch(/^(var\(--[\w-]+\)|light-dark\(var\(--[\w-]+\), var\(--[\w-]+\)\))$/);
    }
  });

  it('stand out at least 3:1 against every surface in both themes (WCAG 1.4.11)', () => {
    const failures = (['light', 'dark'] as const).flatMap((scheme) =>
      [...declared].flatMap(([n, value]) =>
        SURFACES.map((surface) => ({
          what: `${scheme}: chart ${String(n)} on ${surface}`,
          ratio: contrastRatio(
            parseHex(resolve(value, scheme)),
            parseHex(resolveToken(tokens, surface, scheme)),
          ),
        }))
          .filter((pair) => pair.ratio < 3)
          .map((pair) => `${pair.what} is ${pair.ratio.toFixed(2)}:1`),
      ),
    );
    expect(failures).toEqual([]);
  });

  // The chart tooltip draws each series' swatch on its own background (ChartTooltip in behaviour.tsx):
  // the raised tooltip, not the inverted one, whose near-black (light) or near-white (dark) hid the
  // deep indigo and amber swatches (1.06:1 and 1.36:1).
  it('stand out on the chart tooltip, which is one of those surfaces', () => {
    expect(SURFACES).toContain(backgroundOf(floatingCss, 'tooltipRaised'));
    expect(SURFACES).not.toContain(backgroundOf(floatingCss, 'tooltip'));
  });

  it('differ from each other in each theme', () => {
    for (const scheme of ['light', 'dark'] as const) {
      const values = [...declared.values()].map((v) => resolve(v, scheme));
      expect(new Set(values).size, scheme).toBe(values.length);
    }
  });

  it('would catch a colour that is not a token reference', () => {
    expect(() => resolve('red', 'light')).toThrow(/not a token reference/);
  });
});
