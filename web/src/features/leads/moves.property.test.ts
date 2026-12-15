// docs/SPEC.md R-5.1.18: a refusal puts the lead back. Undoing one move puts its own lead back where it was,
// as it was, and keeps the effect of another move made in the meantime (still waiting for the server).
import fc from 'fast-check';

import { leadQuery, patchList, placeOf, restoreList } from './api';
import { lead } from './fixtures';

const newOnly = leadQuery({ tab: 'new' });

/** Lists of new leads with unique ids, in one to three pages. */
const lists = fc.uniqueArray(fc.uuid(), { minLength: 1, maxLength: 20 }).chain((ids) =>
  fc.array(fc.nat({ max: ids.length }), { minLength: 0, maxLength: 2 }).map((cuts) => {
    const at = [0, ...[...cuts].sort((a, b) => a - b), ids.length];
    const pages = at.slice(1).map((end, i) => ({
      rows: ids.slice(at[i], end).map((id) => lead({ id, title: id })),
    }));
    return { ids, data: { pages, pageParams: pages.map(() => undefined) } };
  }),
);

const flat = (data: { pages: { rows: { id: string }[] }[] }) =>
  data.pages.flatMap((p) => p.rows.map((r) => r.id));

describe('undoing a move', () => {
  it('puts the lead back where it was', () => {
    fc.assert(
      fc.property(lists, fc.nat(), ({ ids, data }, pick) => {
        const id = ids[pick % ids.length] ?? '';
        const place = placeOf(data, id);
        expect(place?.lead.id).toBe(id);
        if (place === undefined) return;
        const moved = patchList(data, newOnly, id, { status: 'qualified' });
        expect(flat(moved)).not.toContain(id);
        expect(restoreList(moved, place)).toEqual(data);
      }),
    );
  });

  it('keeps the effect of another move made in the meantime', () => {
    fc.assert(
      fc.property(
        lists.filter(({ ids }) => ids.length > 1),
        fc.nat(),
        fc.nat(),
        ({ ids, data }, a, b) => {
          const first = ids[a % ids.length] ?? '';
          const others = ids.filter((id) => id !== first);
          const second = others[b % others.length] ?? '';
          const place = placeOf(data, first);
          if (place === undefined) throw new Error('listed');
          const both = patchList(patchList(data, newOnly, first, { status: 'qualified' }), newOnly, second, {
            status: 'qualified',
          });
          // The first is refused: it is back, in its old order, and the second is still gone.
          expect(flat(restoreList(both, place))).toEqual(ids.filter((id) => id !== second));
        },
      ),
    );
  });

  it('knows no place for a lead the list does not have', () => {
    expect(placeOf({ pages: [{ rows: [] }], pageParams: [undefined] }, 'x')).toBeUndefined();
  });
});
