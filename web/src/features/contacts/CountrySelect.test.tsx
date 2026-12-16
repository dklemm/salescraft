// The country picker holds some 250 options. A form re-renders on every keystroke, and re-rendering
// them each time made typing in "Add a rule" slow enough to time its test out under load (agents/12's
// gate). Regression: typing in another field of the form leaves the picker alone.
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useCallback, useState } from 'react';
import { vi } from 'vitest';

import { fakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { TextInput } from '../../ui/base';
import { CountrySelect, PersonFields } from './ContactFields';
import { emptyPerson, type PersonDraft } from './drafts';

const selectRenders = vi.hoisted(() => ({ count: 0 }));

vi.mock('../../ui/base', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../ui/base')>();
  return {
    ...actual,
    Select: (props: Parameters<typeof actual.Select>[0]) => {
      // Only the country picker's (the forms hold other Selects, the owner's among them).
      if (props.options.length > 100) selectRenders.count += 1;
      return <actual.Select {...props} />;
    },
  };
});

function Form() {
  const [name, setName] = useState('');
  const [country, setCountry] = useState('');
  const onChange = useCallback((c: string) => {
    setCountry(c);
  }, []);
  return (
    <>
      <TextInput
        aria-label="Name"
        value={name}
        onChange={(e) => {
          setName(e.target.value);
        }}
      />
      <CountrySelect label="Country" noneLabel="None" value={country} onChange={onChange} />
    </>
  );
}

/** The person form as the new-contact dialog holds it: its `set` is a fresh arrow on every render. */
function PersonForm() {
  const [draft, setDraft] = useState<PersonDraft>(() => emptyPerson(null));
  return (
    <>
      <PersonFields draft={draft} onChange={setDraft} onValidity={() => undefined} currency="EUR" />
      <output aria-label="Chosen">{draft.country}</output>
    </>
  );
}

describe('CountrySelect', () => {
  it('is not re-rendered while another field of the form is typed in', async () => {
    const user = userEvent.setup({ delay: null });
    renderWith(<Form />, fakeServer().api);
    expect(await screen.findByRole('combobox', { name: 'Country' })).toBeInTheDocument();
    const before = selectRenders.count;
    await user.type(screen.getByRole('textbox', { name: 'Name' }), 'no-cold-sms');
    expect(selectRenders.count).toBe(before);
  });

  // Regression (web-crm#2): the person form passes a new onChange arrow on every render.
  it('is not re-rendered while the name in the person form is typed in, and still sets the latest draft', async () => {
    const user = userEvent.setup({ delay: null });
    renderWith(<PersonForm />, fakeServer().api);
    const name = await screen.findByRole('textbox', { name: /name/i });
    const before = selectRenders.count;
    await user.type(name, 'Anna Berg');
    expect(selectRenders.count).toBe(before);
    await user.click(screen.getByRole('combobox', { name: 'Country' }));
    await user.click(await screen.findByRole('option', { name: 'Germany' }));
    expect(screen.getByRole('status', { name: 'Chosen' })).toHaveTextContent('DE');
    expect(name).toHaveValue('Anna Berg');
  });
});
