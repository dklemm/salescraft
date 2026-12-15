import { render, screen } from '@testing-library/react';
import fc from 'fast-check';

import { Avatar } from './Avatar';
import { initials } from './initials';

const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' });
const graphemes = (text: string) => Array.from(segmenter.segment(text), (s) => s.segment);

describe('initials', () => {
  it.each([
    ['Ada Lovelace', 'AL'],
    ['ada lovelace', 'AL'],
    ['  Grace   Brewster Hopper ', 'GH'],
    ['Cher', 'C'],
    ['Jean-Luc Picard', 'JP'],
    ['Åsa Öberg', 'ÅÖ'],
    ['Željko Ivanović', 'ŽI'],
    // A letter with a combining accent is one grapheme: never cut from its accent.
    ['Émile Zola', 'ÉZ'],
    // Capitals that would be two letters stay as they are.
    ['ßophie Weiß', 'ßW'],
    ['(Ann) Smith', 'AS'],
    ['3M Support', '3S'],
    ['🎉', '🎉'],
    ['👩‍👩‍👧 Family', 'F'],
    ['', ''],
    ['   ', ''],
    ['Ünal Kaya', 'ÜK'],
  ])('%j → %j', (name, want) => {
    expect(initials(name)).toBe(want);
  });

  const names = fc.oneof(
    fc.string({ unit: 'grapheme' }),
    fc.string({ unit: 'grapheme-composite' }),
    fc.array(fc.string({ unit: 'grapheme', minLength: 1 }), { maxLength: 5 }).map((w) => w.join(' ')),
  );

  it('is never more than two graphemes', () => {
    fc.assert(
      fc.property(names, (name) => {
        expect(graphemes(initials(name)).length).toBeLessThanOrEqual(2);
      }),
    );
  });

  it('never splits a grapheme: each one is a grapheme of the name, or its capital', () => {
    fc.assert(
      fc.property(names, (name) => {
        const ofName = new Set(graphemes(name));
        for (const g of graphemes(initials(name))) {
          const fromName = ofName.has(g) || [...ofName].some((n) => n.toLocaleUpperCase() === g);
          expect(fromName, `${JSON.stringify(g)} from ${JSON.stringify(name)}`).toBe(true);
        }
      }),
    );
  });

  it('is stable: the same for the same name, whatever the surrounding space', () => {
    fc.assert(
      fc.property(names, fc.constantFrom('', ' ', '  ', '\t', ' '), (name, pad) => {
        expect(initials(pad + name + pad)).toBe(initials(name));
        expect(initials(name)).toBe(initials(name));
      }),
    );
  });

  it('is empty only for a blank name', () => {
    fc.assert(
      fc.property(names, (name) => {
        expect(initials(name) === '').toBe(name.trim() === '');
      }),
    );
  });
});

describe('Avatar', () => {
  it('shows the initials and is an image named by the name', () => {
    render(<Avatar name="Ada Lovelace" />);
    const avatar = screen.getByRole('img', { name: 'Ada Lovelace' });
    expect(avatar).toHaveTextContent('AL');
  });

  it('hides from screen readers when decorative', () => {
    render(
      <p>
        <Avatar name="Ada Lovelace" decorative size="sm" /> Ada Lovelace
      </p>,
    );
    expect(screen.queryByRole('img')).not.toBeInTheDocument();
    expect(screen.getByText('AL').closest('[aria-hidden="true"]')).not.toBeNull();
  });

  it.each(['sm', 'md', 'lg'] as const)('shows a person icon for a blank name (%s)', (size) => {
    const { container } = render(<Avatar name=" " size={size} />);
    expect(screen.queryByRole('img')).not.toBeInTheDocument();
    expect(container.querySelector('svg')).not.toBeNull();
    expect(container.firstElementChild).toHaveAttribute('aria-hidden', 'true');
  });
});
