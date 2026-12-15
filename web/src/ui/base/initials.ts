// Avatar initials (docs/proposals/design-system.md §3.2): from a display name, by grapheme, so an
// accented letter, a letter with combining marks, or an emoji is never cut in half.

const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' });

function graphemes(text: string): string[] {
  return Array.from(segmenter.segment(text), (s) => s.segment);
}

/** A letter or a digit, in any script. */
const wordy = /[\p{L}\p{N}]/u;

/** The grapheme in capitals, unless capitals would make it more than one ("ß" stays "ß"). */
function upper(grapheme: string): string {
  const up = grapheme.toLocaleUpperCase();
  return graphemes(up).length === 1 ? up : grapheme;
}

/**
 * At most two graphemes: the first letter of the first word and of the last ("Ada Lovelace" → "AL",
 * "Jean-Luc Picard" → "JP", "Cher" → "C"). A word's letter is its first grapheme holding a letter or a
 * digit ("(Ann)" → "A"); a name with none gives its first grapheme ("🎉" → "🎉"); a blank one "".
 */
export function initials(name: string): string {
  const words = name.split(/[\s\p{Z}]+/u).filter((w) => w !== '');
  const letters = words
    .map((word) => graphemes(word).find((g) => wordy.test(g)))
    .filter((g): g is string => g !== undefined);
  if (letters.length === 0) return graphemes(name.trim())[0] ?? '';
  const first = letters[0] ?? '';
  const last = letters.length > 1 ? (letters[letters.length - 1] ?? '') : '';
  return upper(first) + (last === '' ? '' : upper(last));
}
