// docs/SPEC.md R-3.3.6, R-5.1.13: a search box and its address parameter follow each other. What typing
// settles on is written to the address once; an address the page did not write is put in the box.
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { useSearchParams } from '../../app/router';
import { fakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { Button, FormField, TextInput } from '../../ui/base';
import { useAddressSearch } from './useAddressSearch';

function SearchBox() {
  const [typed, setTyped] = useAddressSearch('tag');
  const [params, setParams] = useSearchParams();
  return (
    <>
      <FormField label="Tags">
        <TextInput
          value={typed}
          onChange={(e) => {
            setTyped(e.target.value);
          }}
        />
      </FormField>
      <Button
        onClick={() => {
          setParams({ ...Object.fromEntries(params), tag: undefined });
        }}
      >
        Clear
      </Button>
    </>
  );
}

describe('useAddressSearch', () => {
  it('starts from the address, writes what typing settles on, keeps other parameters', async () => {
    const user = userEvent.setup();
    renderWith(<SearchBox />, fakeServer().api, { path: '/deals?tag=eu&view=list' });
    const box = screen.getByRole('textbox', { name: 'Tags' });
    expect(box).toHaveValue('eu');
    await user.type(box, ', pilot');
    await waitFor(() => {
      expect(new URLSearchParams(window.location.search).get('tag')).toBe('eu, pilot');
    });
    expect(new URLSearchParams(window.location.search).get('view')).toBe('list');
    expect(box).toHaveValue('eu, pilot');
  });

  it('puts an address it did not write in the box (Clear filters, Back)', async () => {
    const user = userEvent.setup();
    renderWith(<SearchBox />, fakeServer().api, { path: '/deals?tag=eu' });
    await user.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.getByRole('textbox', { name: 'Tags' })).toHaveValue('');
    act(() => {
      window.history.pushState(null, '', '/deals?tag=apac');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    expect(screen.getByRole('textbox', { name: 'Tags' })).toHaveValue('apac');
  });
});
