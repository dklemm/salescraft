// The twelve business-line colours of the design system (docs/SPEC.md R-3.2.1, R-5.1.9), in the
// server's order. Each has three tokens in tokens.css: --line-<colour> (the solid swatch),
// --line-<colour>-subtle (a badge's background) and --line-<colour>-text (text on either background).

export const LINE_COLOURS = [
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
] as const;

export type LineColour = (typeof LINE_COLOURS)[number];

/** The names of a line colour's tokens: the solid swatch, the subtle background and the text. */
export function lineColourTokens(colour: LineColour): { solid: string; subtle: string; text: string } {
  const solid = `--line-${colour}`;
  return { solid, subtle: `${solid}-subtle`, text: `${solid}-text` };
}
