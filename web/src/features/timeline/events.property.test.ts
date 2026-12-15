// The change lines' message (docs/SPEC.md R-3.7.9, CLAUDE.md "Translations are written for the
// market"): the catalogue's words and signs stay around the elements put in its placeholders, so French
// writes "Titre : Ventes → Direction" with its spaced colon, and the shared query keys a contact or an
// activity command reads again are the timeline's and the deals' own.
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';

import { catalogueKeys } from '../../api/catalogue';
import fr from '../../i18n/locales/fr/common.json';
import { contactChanges } from '../contacts/api';
import { activityChanges, timelineKeys } from './api';
import { marks, withElements } from './events';

describe('withElements', () => {
  it('puts each element in its placeholder and keeps the text between', () => {
    const text = fc.string().filter((s) => !s.includes('⁣'));
    fc.assert(
      fc.property(text, text, text, (a, b, c) => {
        const m = marks(['x', 'y']);
        const out = withElements(`${a}${m['x'] ?? ''}${b}${m['y'] ?? ''}${c}`, { x: 'X', y: 'Y' });
        const flat = out.map((part) =>
          typeof part === 'string' ? part : (part as { props: { children: string } }).props.children,
        );
        expect(flat).toEqual([a, 'X', b, 'Y', c]);
      }),
    );
  });

  it('keeps French spacing before the colon', () => {
    const m = marks(['field', 'from', 'to']);
    const text = fr.timeline.change.entry
      .replace('{field}', m['field'] ?? '')
      .replace('{from}', m['from'] ?? '')
      .replace('{to}', m['to'] ?? '');
    const out = withElements(text, { field: 'F', from: 'A', to: 'B' });
    expect(out.filter((p) => typeof p === 'string').join('|')).toBe('| : | → |');
  });
});

describe('query keys', () => {
  it('a contact command reads the timelines and deals again by their own root keys', () => {
    expect(contactChanges).toContain(timelineKeys.root);
    expect(contactChanges).toContain(catalogueKeys.deals);
    expect(activityChanges).toContain(catalogueKeys.deals);
  });
});
