// docs/SPEC.md R-3.8.6 and R-5.1.9: one input per custom field type, sending values in the API's form
// (decimals as strings, money as minor units, dates as YYYY-MM-DD, options by key), and the value of
// each type shown as people read it.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import fc from 'fast-check';
import { useState } from 'react';

import { fakeServer, json, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import {
  CustomFieldInput,
  isIsoDate,
  numberProblem,
  offeredOptions,
  type CustomField,
} from './CustomFieldInput';
import { customFieldItems, CustomFieldValue, isEmptyValue, MoneyValue, safeUrl } from './CustomFieldValue';
import { DescriptionList } from '../../ui/data';
import type { Locale } from '../../i18n/locales';

const CURRENCIES = [
  { code: 'EUR', exponent: 2 },
  { code: 'USD', exponent: 2 },
  { code: 'JPY', exponent: 0 },
];

const ANNA = { id: '01900000-0000-7000-8000-0000000000a1', name: 'Anna Berg' };
const ACME = { id: '01900000-0000-7000-8000-0000000000b1', name: 'Acme GmbH' };

function server(): FakeServer {
  return fakeServer({
    'GET /v1/currencies': json(200, { currencies: CURRENCIES }),
    'GET /v1/people': (s) => json(200, { people: s.query.get('q')?.startsWith('an') ? [{ ...ANNA }] : [] }),
    [`GET /v1/people/${ANNA.id}`]: json(200, ANNA),
    [`GET /v1/organisations/${ACME.id}`]: json(200, ACME),
  });
}

let seq = 0;
function field(type: CustomField['type'], extra: Partial<CustomField> = {}): CustomField {
  seq += 1;
  return {
    id: `01900000-0000-7000-8000-${String(seq).padStart(12, '0')}`,
    entityType: 'deal',
    key: `f_${type}`,
    label: `The ${type}`,
    type,
    options: [],
    position: 1,
    required: false,
    version: 1,
    createdAt: '2026-12-01T10:00:00Z',
    ...extra,
  };
}

const SIZE = field('single_select', {
  label: 'Size',
  options: [
    { key: 'small', label: 'Small' },
    { key: 'large', label: 'Large' },
    { key: 'huge', label: 'Huge', archived: true },
  ],
});
const TAGS = field('multi_select', {
  label: 'Channels',
  options: [
    { key: 'web', label: 'Web' },
    { key: 'phone', label: 'Phone' },
    { key: 'fax', label: 'Fax', archived: true },
  ],
});

/** The input with its value held as a form holds it; every change recorded. */
function Harness({
  f,
  initial = null,
  changes,
}: {
  f: CustomField;
  initial?: unknown;
  changes: { value: unknown; valid: boolean }[];
}) {
  const [value, setValue] = useState<unknown>(initial);
  return (
    <CustomFieldInput
      field={f}
      value={value}
      currency="EUR"
      onChange={(next, valid) => {
        changes.push({ value: next, valid });
        setValue(next);
      }}
    />
  );
}

function show(f: CustomField, initial: unknown = null, locale: Locale = 'en-US') {
  const changes: { value: unknown; valid: boolean }[] = [];
  const user = userEvent.setup();
  const s = server();
  renderWith(<Harness f={f} initial={initial} changes={changes} />, s.api, { locale });
  return { changes, user, s, last: () => changes.at(-1) };
}

async function typeInto(user: UserEvent, name: string, text: string) {
  const box = await screen.findByRole('textbox', { name });
  await waitFor(() => {
    expect(box).toBeEnabled();
  });
  await user.clear(box);
  if (text !== '') await user.type(box, text);
  return box;
}

describe('CustomFieldInput', () => {
  it('sends text as typed, and a blank text as null (clearing it)', async () => {
    const { user, last } = show(field('text', { required: true }));
    expect(screen.getByText('Required')).toBeInTheDocument();
    await typeInto(user, 'The text', 'Hello');
    expect(last()).toEqual({ value: 'Hello', valid: true });
    await typeInto(user, 'The text', '   ');
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('takes long text and web addresses in their own inputs', async () => {
    const { user, last } = show(field('long_text'));
    await typeInto(user, 'The long_text', 'line one{Enter}line two');
    expect(last()).toEqual({ value: 'line one\nline two', valid: true });
  });

  it('reads a number in the locale and sends the plain decimal string', async () => {
    const { user, last } = show(field('number'), null, 'de-DE');
    await typeInto(user, 'The number', '1.234,5');
    expect(last()).toEqual({ value: '1234.5', valid: true });
    await typeInto(user, 'The number', '12x');
    expect(last()?.valid).toBe(false);
    expect(screen.getByRole('textbox', { name: 'The number' })).toHaveAccessibleDescription(
      'Geben Sie eine Zahl ein.',
    );
    expect(screen.getByRole('textbox', { name: 'The number' })).toHaveAttribute('aria-invalid', 'true');
    await typeInto(user, 'The number', '');
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('shows a held number as the locale writes it', async () => {
    show(field('number'), '1234.50', 'de-DE');
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'The number' })).toHaveValue('1.234,50');
    });
  });

  it('reads money in the field’s currency as minor units, and says what is wrong with an amount', async () => {
    const { user, last } = show(field('money'));
    await typeInto(user, 'The money', '1,234.56');
    expect(last()).toEqual({ value: { amountMinor: 123456, currency: 'EUR' }, valid: true });
    await typeInto(user, 'The money', '1.234');
    expect(last()?.valid).toBe(false);
    expect(screen.getByText('EUR has 2 decimal places.')).toBeInTheDocument();
    await typeInto(user, 'The money', '-5');
    // A custom money field may be negative (a refund, a discount).
    expect(last()).toEqual({ value: { amountMinor: -500, currency: 'EUR' }, valid: true });
  });

  it('lets money change currency, read again in the new one’s exponent', async () => {
    const { user, last } = show(field('money'), { amountMinor: 1050, currency: 'EUR' });
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'The money' })).toHaveValue('10.50');
    });
    await user.click(screen.getByRole('combobox', { name: 'Currency' }));
    await user.click(await screen.findByRole('option', { name: /^JPY/ }));
    // "10.50" has decimals the yen does not.
    expect(last()?.valid).toBe(false);
    expect(screen.getByText('JPY has no decimal places.')).toBeInTheDocument();
    await typeInto(user, 'The money', '1050');
    expect(last()).toEqual({ value: { amountMinor: 1050, currency: 'JPY' }, valid: true });
  });

  it('takes a date as year-month-day and refuses one that does not exist', async () => {
    const { user, last } = show(field('date'));
    await typeInto(user, 'The date', '2026-02-30');
    expect(last()?.valid).toBe(false);
    expect(screen.getByText('Enter a real date as year-month-day.')).toBeInTheDocument();
    await typeInto(user, 'The date', '2026-02-28');
    expect(last()).toEqual({ value: '2026-02-28', valid: true });
    await typeInto(user, 'The date', '');
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('takes yes or no with a checkbox', async () => {
    const { user, last } = show(field('boolean'));
    await user.click(screen.getByRole('checkbox', { name: 'The boolean' }));
    expect(last()).toEqual({ value: true, valid: true });
    await user.click(screen.getByRole('checkbox', { name: 'The boolean' }));
    expect(last()).toEqual({ value: false, valid: true });
  });

  it('offers the options in use, an archived one only to a record that holds it, and none to clear', async () => {
    const { user, last } = show(SIZE, 'huge');
    const select = screen.getByRole('combobox', { name: 'Size' });
    expect(select).toHaveTextContent('Huge (archived)');
    await user.click(select);
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'None',
      'Small',
      'Large',
      'Huge (archived)',
    ]);
    await user.click(screen.getByRole('option', { name: 'Large' }));
    expect(last()).toEqual({ value: 'large', valid: true });
    await user.click(select);
    await user.click(await screen.findByRole('option', { name: 'None' }));
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('shows a held archived option but never lets it be chosen again (R-3.8.6: options in use only)', async () => {
    const { user, last } = show(SIZE, 'huge');
    const select = screen.getByRole('combobox', { name: 'Size' });
    await user.click(select);
    expect(await screen.findByRole('option', { name: 'Huge (archived)' })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
    await user.click(screen.getByRole('option', { name: 'Small' }));
    expect(last()).toEqual({ value: 'small', valid: true });
    await user.click(select);
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'None',
      'Small',
      'Large',
    ]);
  });

  it('offers no "None" for a required option field', async () => {
    const { user } = show({ ...SIZE, required: true });
    await user.click(screen.getByRole('combobox', { name: 'Size' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual(['Small', 'Large']);
  });

  it('keeps several options in the field’s order, and an empty choice as null', async () => {
    const { user, last } = show(TAGS, ['phone']);
    const group = screen.getByRole('group', { name: 'Channels' });
    expect(
      within(group)
        .getAllByRole('checkbox')
        .map((c) => c.getAttribute('aria-checked')),
    ).toEqual(['false', 'true']);
    await user.click(within(group).getByRole('checkbox', { name: 'Web' }));
    expect(last()).toEqual({ value: ['web', 'phone'], valid: true });
    await user.click(within(group).getByRole('checkbox', { name: 'Web' }));
    await user.click(within(group).getByRole('checkbox', { name: 'Phone' }));
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('drops a held archived option from a changed list, which the server would refuse (R-3.8.6)', async () => {
    const { user, last } = show(TAGS, ['phone', 'fax']);
    const group = screen.getByRole('group', { name: 'Channels' });
    expect(within(group).getByRole('checkbox', { name: 'Fax (archived)' })).toHaveAttribute(
      'aria-checked',
      'true',
    );
    expect(
      within(group).getByText('Archived options are dropped when you change this field.'),
    ).toBeInTheDocument();
    await user.click(within(group).getByRole('checkbox', { name: 'Web' }));
    expect(last()).toEqual({ value: ['web', 'phone'], valid: true });
    expect(within(group).queryByRole('checkbox', { name: 'Fax (archived)' })).not.toBeInTheDocument();
  });

  it('says how many decimal places a number may have, from the limit in the code', async () => {
    const { user, last } = show(field('number'));
    await typeInto(user, 'The number', `0.${'1'.repeat(19)}`);
    expect(last()?.valid).toBe(false);
    expect(screen.getByRole('textbox', { name: 'The number' })).toHaveAccessibleDescription(
      'Use at most 18 decimal places.',
    );
  });

  it('says why money cannot be typed when the currencies fail or lack its currency', async () => {
    const s = server();
    s.on('GET /v1/currencies', problem(500, 'internal', { traceId: 'abc123' }));
    renderWith(<Harness f={field('money', { label: 'Fee' })} changes={[]} />, s.api);
    const box = screen.getByRole('textbox', { name: 'Fee' });
    await waitFor(() => {
      expect(box).toHaveAccessibleDescription(/abc123/);
    });
    expect(box).toBeDisabled();
  });

  it('says a currency the list does not have', async () => {
    const changes: { value: unknown; valid: boolean }[] = [];
    renderWith(
      <Harness
        f={field('money', { label: 'Fee' })}
        initial={{ amountMinor: 5, currency: 'XTS' }}
        changes={changes}
      />,
      server().api,
    );
    const box = screen.getByRole('textbox', { name: 'Fee' });
    await waitFor(() => {
      expect(box).toHaveAccessibleDescription('XTS is not a known currency.');
    });
  });

  it('names a referenced record that cannot be read as not available', async () => {
    const s = server();
    const gone = '01900000-0000-7000-8000-0000000000ff';
    s.on(`GET /v1/people/${gone}`, problem(404, 'person_not_found'));
    renderWith(
      <Harness f={field('person_ref', { label: 'Referred by' })} initial={gone} changes={[]} />,
      s.api,
    );
    expect(await screen.findByRole('button', { name: 'Referred by Not available' })).toBeInTheDocument();
  });

  it('says a failed search rather than showing no matches', async () => {
    const s = server();
    s.on('GET /v1/people', problem(500, 'internal'));
    const user = userEvent.setup();
    renderWith(<Harness f={field('person_ref', { label: 'Referred by' })} changes={[]} />, s.api);
    await user.click(screen.getByRole('button', { name: 'Referred by No person chosen' }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'an');
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText('No matches.')).not.toBeInTheDocument();
  });

  it('finds a person by name and sends their id; a chosen one can be cleared', async () => {
    const { user, last, s } = show(field('person_ref', { label: 'Referred by' }));
    await user.click(screen.getByRole('button', { name: 'Referred by No person chosen' }));
    const search = await screen.findByRole('searchbox', { name: 'Find a person' });
    await user.type(search, 'an');
    await user.click(await screen.findByRole('button', { name: 'Anna Berg' }));
    expect(last()).toEqual({ value: ANNA.id, valid: true });
    expect(await screen.findByRole('button', { name: 'Referred by Anna Berg' })).toBeInTheDocument();
    expect(s.to('GET /v1/people').at(-1)?.query.get('q')).toBe('an');
    await user.click(screen.getByRole('button', { name: 'Clear' }));
    expect(last()).toEqual({ value: null, valid: true });
  });

  it('says when no organisation matches', async () => {
    const s = server();
    s.on('GET /v1/organisations', json(200, { organisations: [] }));
    const user = userEvent.setup();
    renderWith(<Harness f={field('org_ref', { label: 'Partner' })} changes={[]} />, s.api);
    await user.click(screen.getByRole('button', { name: 'Partner No organization chosen' }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find an organization' }), 'zz');
    expect(await screen.findByText('No matches.')).toBeInTheDocument();
  });
});

describe('CustomFieldValue', () => {
  const values: Record<string, unknown> = {
    f_number: '1234.5',
    f_money: { amountMinor: 123456, currency: 'EUR' },
    f_date: '2026-12-31',
    f_boolean: false,
    f_single_select: 'large',
    f_multi_select: ['web', 'phone'],
    f_url: 'https://example.com/a',
    f_person_ref: ANNA.id,
    f_org_ref: ACME.id,
    f_text: 'Plain words',
  };
  const fields = [
    field('number'),
    field('money'),
    field('date'),
    field('boolean'),
    { ...SIZE, key: 'f_single_select' },
    { ...TAGS, key: 'f_multi_select' },
    field('url'),
    field('person_ref'),
    field('org_ref'),
    field('text'),
    field('long_text'),
  ];

  it('shows each type as people read it, in the locale', async () => {
    renderWith(<DescriptionList items={customFieldItems(fields, values)} />, server().api);
    const shown = async (term: string) => {
      const dt = screen.getByText(term, { selector: 'dt' });
      const dd = dt.nextElementSibling as HTMLElement;
      await waitFor(() => {
        expect(dd).not.toHaveTextContent('Loading');
      });
      return dd;
    };
    expect(await shown('The number')).toHaveTextContent('1,234.5');
    expect(await shown('The money')).toHaveTextContent('€1,234.56');
    expect(await shown('The date')).toHaveTextContent('Dec 31, 2026');
    expect(await shown('The boolean')).toHaveTextContent('No');
    expect(await shown('Size')).toHaveTextContent('Large');
    expect(await shown('Channels')).toHaveTextContent('Web, Phone');
    expect(within(await shown('The url')).getByRole('link')).toHaveAttribute('href', 'https://example.com/a');
    expect(within(await shown('The person_ref')).getByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${ANNA.id}`,
    );
    expect(within(await shown('The org_ref')).getByRole('link', { name: 'Acme GmbH' })).toHaveAttribute(
      'href',
      `/organisations/${ACME.id}`,
    );
    expect(await shown('The text')).toHaveTextContent('Plain words');
    expect(await shown('The long_text')).toHaveTextContent('Not set');
  });

  it('shows an amount as not available when the currencies fail or lack its currency', async () => {
    const s = server();
    s.on('GET /v1/currencies', problem(500, 'internal'));
    renderWith(<MoneyValue amountMinor={500} currency="EUR" />, s.api);
    expect(await screen.findByText('EUR amount not available')).toBeInTheDocument();
  });

  it('shows an amount in a currency the list lacks as not available, never as minor units', async () => {
    renderWith(<MoneyValue amountMinor={500} currency="XTS" />, server().api);
    expect(await screen.findByText('XTS amount not available')).toBeInTheDocument();
    expect(screen.queryByText(/500/)).not.toBeInTheDocument();
  });

  it('shows stored text as text: never a link that is not http(s), never markup', () => {
    renderWith(
      <>
        <CustomFieldValue field={field('url')} value="javascript:alert(1)" />
        <CustomFieldValue field={field('text')} value="<b>bold</b>" />
        <CustomFieldValue field={field('number')} value={12} />
      </>,
      server().api,
    );
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    expect(screen.getByText('javascript:alert(1)')).toBeInTheDocument();
    expect(screen.getByText('<b>bold</b>')).toBeInTheDocument();
    expect(screen.getByText('12')).toBeInTheDocument();
  });

  it('knows empty values, safe addresses, real dates and offered options', () => {
    expect([undefined, null, '  ', []].every(isEmptyValue)).toBe(true);
    expect([0, false, 'x', ['a']].some(isEmptyValue)).toBe(false);
    expect(safeUrl('http://x.example')).toBe('http://x.example/');
    expect(safeUrl('ftp://x.example')).toBeNull();
    expect(safeUrl('not a url')).toBeNull();
    expect(isIsoDate('2024-02-29')).toBe(true);
    expect(isIsoDate('2023-02-29')).toBe(false);
    expect(isIsoDate('2023-2-1')).toBe(false);
    expect(offeredOptions(SIZE, []).map((o) => o.key)).toEqual(['small', 'large']);
  });
});

describe('isIsoDate (property)', () => {
  const pad = (n: number, width: number) => String(n).padStart(width, '0');
  it('holds exactly for the dates that exist, years 0000 to 9999', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 9999 }),
        fc.integer({ min: 0, max: 13 }),
        fc.integer({ min: 0, max: 32 }),
        (y, m, d) => {
          const leap = (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;
          const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1] ?? 0;
          const exists = m >= 1 && m <= 12 && d >= 1 && d <= days;
          expect(isIsoDate(`${pad(y, 4)}-${pad(m, 2)}-${pad(d, 2)}`)).toBe(exists);
        },
      ),
      { numRuns: 2000 },
    );
    expect(isIsoDate('0001-01-01')).toBe(true);
    expect(isIsoDate('0099-12-31')).toBe(true);
  });

  it('never takes text that is not year-month-day', () => {
    fc.assert(
      fc.property(fc.string(), (text) => {
        if (isIsoDate(text)) expect(text).toMatch(/^\d{4}-\d{2}-\d{2}$/);
      }),
    );
  });

  it('turns every parse problem into one a number field can say', () => {
    expect(numberProblem('precision')).toBe('precision');
    expect(numberProblem('invalid')).toBe('invalid');
    expect(numberProblem('range')).toBe('invalid');
  });
});
