// Reads the custom properties of tokens.css so tests can check the values each theme resolves to
// (the contrast pairs, the token names components rely on). The app never parses CSS at run time.

export type Scheme = 'light' | 'dark';

function stripComments(css: string): string {
  return css.replace(/\/\*[\s\S]*?\*\//g, '');
}

/** The index of the bracket closing the one opened just before `from`, or -1. */
function closing(text: string, from: number, open: string, close: string): number {
  let depth = 1;
  for (let i = from; i < text.length; i++) {
    if (text[i] === open) depth++;
    else if (text[i] === close && --depth === 0) return i;
  }
  return -1;
}

/**
 * The custom properties declared in the first `:root { … }` block (the token set; later blocks only
 * pin the colour scheme or adjust tokens under media queries), by name with their raw values.
 */
export function parseTokens(css: string): Map<string, string> {
  const text = stripComments(css);
  const start = text.search(/:root\s*\{/);
  if (start < 0) throw new Error('no :root block');
  const bodyStart = text.indexOf('{', start) + 1;
  const bodyEnd = closing(text, bodyStart, '{', '}');
  if (bodyEnd < 0) throw new Error('unclosed :root block');
  const tokens = new Map<string, string>();
  for (const declaration of text.slice(bodyStart, bodyEnd).split(';')) {
    const colon = declaration.indexOf(':');
    const name = declaration.slice(0, colon).trim();
    if (colon < 0 || !name.startsWith('--')) continue;
    if (tokens.has(name)) throw new Error(`${name} declared twice`);
    tokens.set(
      name,
      declaration
        .slice(colon + 1)
        .trim()
        .replace(/\s+/g, ' '),
    );
  }
  return tokens;
}

/**
 * Splits `light-dark(<light>, <dark>)` into its two values; any other value is the same in both
 * schemes. Commas inside nested functions (`var(--a, #fff)`) do not split.
 */
export function splitLightDark(value: string): [string, string] {
  const v = value.trim();
  const match = /^light-dark\(/.exec(v);
  if (!match) return [v, v];
  const open = match[0].length;
  const end = closing(v, open, '(', ')');
  if (end !== v.length - 1) throw new Error(`malformed light-dark(): ${v}`);
  let depth = 0;
  for (let i = open; i < end; i++) {
    const c = v[i];
    if (c === '(') depth++;
    else if (c === ')') depth--;
    else if (c === ',' && depth === 0) {
      return [v.slice(open, i).trim(), v.slice(i + 1, end).trim()];
    }
  }
  throw new Error(`light-dark() needs two values: ${v}`);
}

/** The value a token has in one scheme, following `var(--…)` references and `light-dark()`. */
export function resolveToken(tokens: Map<string, string>, name: string, scheme: Scheme): string {
  const seen = new Set<string>();
  let current = name;
  for (;;) {
    if (seen.has(current)) throw new Error(`${name}: var() cycle through ${current}`);
    seen.add(current);
    const raw = tokens.get(current);
    if (raw === undefined) throw new Error(`${current} is not declared`);
    const [light, dark] = splitLightDark(raw);
    const value = scheme === 'light' ? light : dark;
    const ref = /^var\((--[\w-]+)\)$/.exec(value);
    if (!ref?.[1]) return value;
    current = ref[1];
  }
}
