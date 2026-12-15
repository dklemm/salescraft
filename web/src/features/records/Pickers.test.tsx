// docs/SPEC.md R-5.1.9: the owner picker offers members who may work in the record's line (agents are
// never owners in v0.1; docs/assumptions/crm-core.md#a7), and the money input with a fixed currency.
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { fakeServer, json, LINE_A, LINE_B, member } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import type { Money } from './money';
import { MoneyInput } from './MoneyInput';
import { mayOwn, OwnerPicker } from './OwnerPicker';

const olive = member('Olive', 'owner');
const mia = member('Mia', 'member', { allLines: false, businessLines: [LINE_A.id] });
const ben = member('Ben', 'member', { allLines: false, businessLines: [LINE_B.id] });

function server() {
  return fakeServer({
    'GET /v1/members': json(200, { members: [olive, mia, ben] }),
    'GET /v1/currencies': json(200, { currencies: [{ code: 'EUR', exponent: 2 }] }),
  });
}

function Owner({
  initial,
  line,
  required,
  seen,
}: {
  initial: string | null;
  line?: string;
  required?: boolean;
  seen: (string | null)[];
}) {
  const [value, setValue] = useState(initial);
  return (
    <OwnerPicker
      label="Owner"
      value={value}
      line={line}
      required={required ?? false}
      onChange={(next) => {
        seen.push(next);
        setValue(next);
      }}
    />
  );
}

describe('OwnerPicker', () => {
  it('offers nobody and the members who may work in the line', async () => {
    const seen: (string | null)[] = [];
    const user = userEvent.setup();
    renderWith(<Owner initial={null} line={LINE_A.id} seen={seen} />, server().api);
    const select = screen.getByRole('combobox', { name: 'Owner' });
    await waitFor(() => {
      expect(select).toBeEnabled();
    });
    expect(select).toHaveTextContent('Nobody');
    await user.click(select);
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Nobody',
      'Olive',
      'Mia',
    ]);
    await user.click(screen.getByRole('option', { name: 'Mia' }));
    expect(seen).toEqual([mia.userId]);
    await user.click(select);
    await user.click(await screen.findByRole('option', { name: 'Nobody' }));
    expect(seen).toEqual([mia.userId, null]);
  });

  it('keeps showing a current owner who may no longer work in the line; a required owner has no "Nobody"', async () => {
    const user = userEvent.setup();
    renderWith(<Owner initial={ben.userId} line={LINE_A.id} required seen={[]} />, server().api);
    const select = screen.getByRole('combobox', { name: 'Owner' });
    await waitFor(() => {
      expect(select).toHaveTextContent('Ben');
    });
    await user.click(select);
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual(['Olive', 'Mia', 'Ben']);
  });

  it('lets anyone own a record in no line', () => {
    expect(mayOwn(ben, undefined)).toBe(true);
    expect(mayOwn(ben, LINE_A.id)).toBe(false);
    expect(mayOwn(olive, LINE_B.id)).toBe(true);
  });
});

function Price({ seen }: { seen: { value: Money | null; valid: boolean }[] }) {
  const [value, setValue] = useState<Money | null>({ amountMinor: 500000, currency: 'EUR' });
  return (
    <MoneyInput
      label="Fixed fee"
      value={value}
      currency="EUR"
      onChange={(next, valid) => {
        seen.push({ value: next, valid });
        setValue(next);
      }}
    />
  );
}

describe('MoneyInput', () => {
  it('shows the amount in the locale beside its currency, refuses a negative fee, and rewrites on leaving', async () => {
    const seen: { value: Money | null; valid: boolean }[] = [];
    const user = userEvent.setup();
    renderWith(<Price seen={seen} />, server().api, { locale: 'de-DE' });
    const box = screen.getByRole('textbox', { name: 'Fixed fee' });
    await waitFor(() => {
      expect(box).toHaveValue('5.000,00');
    });
    expect(screen.getByText('EUR')).toHaveAttribute('title', 'Euro');
    await user.clear(box);
    await user.type(box, '-3');
    expect(seen.at(-1)?.valid).toBe(false);
    expect(screen.getByText('Der Betrag darf nicht negativ sein.')).toBeInTheDocument();
    await user.clear(box);
    await user.type(box, '7500,5');
    expect(seen.at(-1)).toEqual({ value: { amountMinor: 750050, currency: 'EUR' }, valid: true });
    await user.tab();
    expect(box).toHaveValue('7.500,50');
    await user.clear(box);
    expect(seen.at(-1)).toEqual({ value: null, valid: true });
  });
});
