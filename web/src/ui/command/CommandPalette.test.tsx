import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Component, StrictMode, useMemo, useState, type ReactNode } from 'react';

import type { Locale } from '../../i18n/locales';
import { Button, Select } from '../base';
import { renderUi } from '../base/testing';
import { Dialog, Menu, MenuItem } from '../overlay';
import { scrollLockStyle, withNonce } from '../overlay/testing';
import { CommandProvider, useCommandCenter } from './CommandProvider';
import { useRegisterCommands, type CommandItem } from './registry';

interface Spies {
  home: () => void;
  members: () => void;
}

function Navigation({ spies }: { spies: Spies }) {
  const commands = useMemo<CommandItem[]>(
    () => [
      { id: 'home', label: 'Go to Home', shortcut: ['g', 'h'], run: spies.home },
      {
        id: 'members',
        label: 'Go to Members',
        keywords: ['staff'],
        shortcut: ['g', 'm'],
        run: spies.members,
      },
    ],
    [spies],
  );
  useRegisterCommands('Navigation', commands);
  return null;
}

function Theme({ onDark }: { onDark: () => void }) {
  const commands = useMemo<CommandItem[]>(
    () => [{ id: 'dark', label: 'Use the dark theme', run: onDark }],
    [onDark],
  );
  useRegisterCommands('Theme', commands);
  return null;
}

function SearchButton() {
  const { openPalette, openShortcuts } = useCommandCenter();
  return (
    <>
      <Button onClick={openPalette}>Search</Button>
      <Button onClick={openShortcuts}>Shortcuts</Button>
    </>
  );
}

function App({
  spies,
  apple = false,
  onDark = () => undefined,
}: {
  spies: Spies;
  apple?: boolean;
  onDark?: () => void;
}) {
  const [screens, setScreens] = useState(true);
  return (
    <CommandProvider apple={apple}>
      <SearchButton />
      <Button
        onClick={() => {
          setScreens(false);
        }}
      >
        Leave
      </Button>
      <input aria-label="Notes" />
      {screens ? <Navigation spies={spies} /> : null}
      <Theme onDark={onDark} />
    </CommandProvider>
  );
}

function setup(props: Partial<Parameters<typeof App>[0]> = {}, locale: Locale = 'en-US') {
  const user = userEvent.setup();
  const spies = { home: vi.fn(), members: vi.fn() };
  renderUi(<App spies={spies} {...props} />, locale);
  return { user, spies };
}

const palette = () => screen.queryByRole('dialog', { name: 'Search or jump to' });

describe('CommandPalette', () => {
  it('opens with Ctrl+K, starts in the search field, and closes with Ctrl+K again', async () => {
    const { user } = setup();
    const search = screen.getByRole('button', { name: 'Search' });
    search.focus();
    await user.keyboard('{Control>}k{/Control}');
    expect(palette()).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Search or jump to' })).toHaveFocus();
    await user.keyboard('{Control>}k{/Control}');
    expect(palette()).not.toBeInTheDocument();
    await waitFor(() => {
      expect(search).toHaveFocus();
    });
  });

  it('opens with ⌘K on Apple platforms, not with Ctrl+K', async () => {
    const { user } = setup({ apple: true });
    await user.keyboard('{Control>}k{/Control}');
    expect(palette()).not.toBeInTheDocument();
    await user.keyboard('{Meta>}k{/Meta}');
    expect(palette()).toBeInTheDocument();
  });

  it('opens from a text field too', async () => {
    const { user } = setup();
    await user.click(screen.getByRole('textbox', { name: 'Notes' }));
    await user.keyboard('{Control>}k{/Control}');
    expect(palette()).toBeInTheDocument();
  });

  it('lists the registered commands under their headings, with their shortcuts', async () => {
    const { user } = setup();
    await user.click(screen.getByRole('button', { name: 'Search' }));
    const navigation = screen.getByRole('group', { name: 'Navigation' });
    const options = within(navigation).getAllByRole('option');
    expect(options.map((o) => o.textContent)).toEqual(['Go to HomeGthenH', 'Go to MembersGthenM']);
    expect(within(screen.getByRole('group', { name: 'Theme' })).getByRole('option')).toHaveTextContent(
      'Use the dark theme',
    );
    // The palette's own command comes first.
    expect(screen.getByRole('group', { name: 'General' })).toHaveTextContent('Show keyboard shortcuts?');
  });

  it('narrows the list as you type, by label and keywords, and says when nothing matches', async () => {
    const { user } = setup();
    await user.click(screen.getByRole('button', { name: 'Search' }));
    await user.keyboard('staff');
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Go to MembersGthenM']);
    await user.clear(screen.getByRole('combobox'));
    await user.keyboard('dark');
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Use the dark theme']);
    await user.keyboard('zzzz');
    expect(screen.queryAllByRole('option')).toEqual([]);
    expect(screen.getByText('No matches.')).toBeInTheDocument();
  });

  it('never finds a command by its id or another group’s heading', async () => {
    const { user } = setup();
    await user.click(screen.getByRole('button', { name: 'Search' }));
    await user.keyboard('Navigation');
    expect(screen.queryAllByRole('option')).toEqual([]);
  });

  it('runs the highlighted command with Enter once the palette has closed and the focus is back', async () => {
    const { user, spies } = setup();
    const search = screen.getByRole('button', { name: 'Search' });
    let focusedOnRun: Element | null = null;
    spies.members.mockImplementation(() => {
      focusedOnRun = document.activeElement;
    });
    await user.click(search);
    await user.keyboard('members');
    expect(screen.getByRole('option', { name: /Go to Members/ })).toHaveAttribute('aria-selected', 'true');
    await user.keyboard('{Enter}');
    expect(palette()).not.toBeInTheDocument();
    await waitFor(() => {
      expect(spies.members).toHaveBeenCalledTimes(1);
    });
    expect(focusedOnRun).toBe(search);
    expect(spies.home).not.toHaveBeenCalled();
  });

  it('moves with the arrows, wrapping round, and runs a command chosen with the pointer', async () => {
    const onDark = vi.fn();
    const { user, spies } = setup({ onDark });
    await user.click(screen.getByRole('button', { name: 'Search' }));
    const selected = () =>
      screen.getAllByRole('option').find((o) => o.getAttribute('aria-selected') === 'true');
    expect(selected()).toHaveTextContent('Show keyboard shortcuts');
    await user.keyboard('{ArrowDown}');
    expect(selected()).toHaveTextContent('Go to Home');
    await user.keyboard('{ArrowUp}{ArrowUp}');
    expect(selected()).toHaveTextContent('Use the dark theme');
    await user.click(screen.getByRole('option', { name: /Go to Home/ }));
    await waitFor(() => {
      expect(spies.home).toHaveBeenCalledTimes(1);
    });
    expect(onDark).not.toHaveBeenCalled();
  });

  it('closes with Esc without running anything', async () => {
    const { user, spies } = setup();
    const search = screen.getByRole('button', { name: 'Search' });
    await user.click(search);
    await user.keyboard('{Escape}');
    expect(palette()).not.toBeInTheDocument();
    await waitFor(() => {
      expect(search).toHaveFocus();
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 5)));
    expect(spies.home).not.toHaveBeenCalled();
    expect(spies.members).not.toHaveBeenCalled();
  });

  it('drops the commands of a screen that is gone', async () => {
    const { user } = setup();
    await user.click(screen.getByRole('button', { name: 'Leave' }));
    await user.click(screen.getByRole('button', { name: 'Search' }));
    expect(screen.queryByRole('group', { name: 'Navigation' })).not.toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Theme' })).toBeInTheDocument();
  });

  it('hands the focus to a dialog the command opens, and leaves it there', async () => {
    const user = userEvent.setup();
    function Invite() {
      const [open, setOpen] = useState(false);
      const commands = useMemo<CommandItem[]>(
        () => [
          {
            id: 'invite',
            label: 'Invite a member',
            run: () => {
              setOpen(true);
            },
          },
        ],
        [],
      );
      useRegisterCommands('Members', commands);
      return (
        <Dialog open={open} onOpenChange={setOpen} title="Invite">
          <input aria-label="Email" />
        </Dialog>
      );
    }
    renderUi(
      <CommandProvider apple={false}>
        <SearchButton />
        <Invite />
      </CommandProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Search' }));
    await user.keyboard('invite{Enter}');
    const invite = await screen.findByRole('dialog', { name: 'Invite' });
    await waitFor(() => {
      expect(invite).toContainElement(document.activeElement as HTMLElement);
    });
    // It stays there: nothing the palette left behind takes it away.
    await act(() => new Promise((resolve) => setTimeout(resolve, 5)));
    expect(invite).toContainElement(document.activeElement as HTMLElement);
  });

  it('keeps the focus in the field under StrictMode, and gives it back on close', async () => {
    const user = userEvent.setup();
    const spies = { home: vi.fn(), members: vi.fn() };
    renderUi(
      <StrictMode>
        <App spies={spies} />
      </StrictMode>,
    );
    const search = screen.getByRole('button', { name: 'Search' });
    await user.click(search);
    await act(() => new Promise((resolve) => setTimeout(resolve, 5)));
    expect(screen.getByRole('combobox')).toHaveFocus();
    await user.keyboard('home{Enter}');
    await waitFor(() => {
      expect(spies.home).toHaveBeenCalledTimes(1);
    });
    expect(search).toHaveFocus();
  });

  it('ignores Ctrl+K inside another dialog', async () => {
    const user = userEvent.setup();
    renderUi(
      <CommandProvider apple={false}>
        <Dialog defaultOpen title="Edit">
          <input aria-label="Name" />
        </Dialog>
      </CommandProvider>,
    );
    await user.click(screen.getByRole('textbox', { name: 'Name' }));
    await user.keyboard('{Control>}k{/Control}');
    expect(palette()).not.toBeInTheDocument();
  });

  it('locks the page’s scroll with a style element carrying the page’s nonce', async () => {
    withNonce('palette-nonce');
    const { user } = setup();
    await user.keyboard('{Control>}k{/Control}');
    expect(scrollLockStyle()?.nonce).toBe('palette-nonce');
  });

  it.each([
    ['useCommandCenter', <SearchButton key="center" />],
    ['useRegisterCommands', <Theme key="registry" onDark={() => undefined} />],
  ])('%s needs a CommandProvider and says so', (hook, ui) => {
    class Catch extends Component<{ children: ReactNode }, { error?: Error }> {
      override state: { error?: Error } = {};
      static getDerivedStateFromError(error: Error) {
        return { error };
      }
      override render() {
        return this.state.error ? <p>{this.state.error.message}</p> : this.props.children;
      }
    }
    // React reports an error its boundary caught; this test expects exactly that one.
    const onCaughtError = vi.fn();
    render(<Catch>{ui}</Catch>, { onCaughtError });
    expect(screen.getByText(`${hook} needs a CommandProvider above it`)).toBeInTheDocument();
    expect(onCaughtError).toHaveBeenCalledTimes(1);
  });
});

describe('shortcuts', () => {
  it('runs a command by its sequence, `g` then a letter', async () => {
    const { user, spies } = setup();
    await user.keyboard('gm');
    expect(spies.members).toHaveBeenCalledTimes(1);
    await user.keyboard('gh');
    expect(spies.home).toHaveBeenCalledTimes(1);
  });

  it('does nothing while typing in a field', async () => {
    const { user, spies } = setup();
    const notes = screen.getByRole('textbox', { name: 'Notes' });
    await user.click(notes);
    await user.keyboard('gm?');
    expect(spies.members).not.toHaveBeenCalled();
    expect(notes).toHaveValue('gm?');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('does nothing while typing ahead in a Select, which still takes the keys', async () => {
    const user = userEvent.setup();
    const spies = { home: vi.fn(), members: vi.fn() };
    renderUi(
      <CommandProvider apple={false}>
        <Navigation spies={spies} />
        <Select
          aria-label="Country"
          defaultValue="at"
          options={[
            { value: 'at', label: 'Austria' },
            { value: 'gh', label: 'Ghana' },
            { value: 'ml', label: 'Mali' },
          ]}
        />
      </CommandProvider>,
    );
    const country = screen.getByRole('combobox', { name: 'Country' });
    country.focus();
    await user.keyboard('gm');
    expect(country).not.toHaveTextContent('Austria');
    expect(spies.members).not.toHaveBeenCalled();
    expect(spies.home).not.toHaveBeenCalled();
  });

  it('does nothing while a menu has the focus', async () => {
    const user = userEvent.setup();
    const spies = { home: vi.fn(), members: vi.fn() };
    renderUi(
      <CommandProvider apple={false}>
        <Navigation spies={spies} />
        <Menu trigger={<Button>Actions</Button>}>
          <MenuItem onSelect={() => undefined}>Archive</MenuItem>
        </Menu>
      </CommandProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Actions' }));
    const menu = await screen.findByRole('menu');
    await waitFor(() => {
      expect(menu).toContainElement(document.activeElement as HTMLElement);
    });
    await user.keyboard('gm');
    expect(spies.members).not.toHaveBeenCalled();
  });

  it('does nothing while a dialog’s button has the focus', async () => {
    const { user, spies } = setup();
    await user.keyboard('?');
    const overview = screen.getByRole('dialog', { name: 'Keyboard shortcuts' });
    const close = within(overview).getByRole('button', { name: 'Close' });
    close.focus();
    await user.keyboard('gm');
    expect(spies.members).not.toHaveBeenCalled();
    expect(overview).toBeInTheDocument();
  });

  it('does nothing with a key the page has already handled', async () => {
    const user = userEvent.setup();
    const spies = { home: vi.fn(), members: vi.fn() };
    renderUi(
      <CommandProvider apple={false}>
        <Navigation spies={spies} />
        <Button
          onKeyDown={(event) => {
            if (event.key === 'm') event.preventDefault();
          }}
        >
          Card
        </Button>
      </CommandProvider>,
    );
    screen.getByRole('button', { name: 'Card' }).focus();
    await user.keyboard('gm');
    expect(spies.members).not.toHaveBeenCalled();
    await user.keyboard('gh');
    expect(spies.home).toHaveBeenCalledTimes(1);
  });

  it('does nothing with a modifier held, or on a held key’s repeats', async () => {
    const { user, spies } = setup();
    await user.keyboard('g{Alt>}m{/Alt}');
    expect(spies.members).not.toHaveBeenCalled();
    await user.keyboard('{g>2/}m');
    expect(spies.members).not.toHaveBeenCalled();
  });

  it('stops when the screen that registered it is gone', async () => {
    const { user, spies } = setup();
    await user.click(screen.getByRole('button', { name: 'Leave' }));
    await user.keyboard('gm');
    expect(spies.members).not.toHaveBeenCalled();
  });

  it('lists every shortcut with `?`, in groups, the palette’s chord first', async () => {
    const { user } = setup();
    await user.keyboard('?');
    const overview = screen.getByRole('dialog', { name: 'Keyboard shortcuts' });
    expect(overview).toHaveAccessibleDescription(
      "They work anywhere on the page, except while you're typing in a field or while a dialog or menu is open. ⌘K / Ctrl+K also works in a field.",
    );
    const headings = within(overview).getAllByRole('heading', { level: 3 });
    expect(headings.map((h) => h.textContent)).toEqual(['General', 'Navigation']);
    const terms = within(overview).getAllByRole('term');
    const definitions = within(overview).getAllByRole('definition');
    expect(terms.map((t) => t.textContent)).toEqual([
      'Search or jump to',
      'Show keyboard shortcuts',
      'Go to Home',
      'Go to Members',
    ]);
    expect(definitions.map((d) => d.textContent)).toEqual(['CtrlK', '?', 'GthenH', 'GthenM']);
    // A command without a shortcut is not listed.
    expect(overview).not.toHaveTextContent('Use the dark theme');
  });

  it('shows ⌘ on Apple platforms', async () => {
    const { user } = setup({ apple: true });
    await user.click(screen.getByRole('button', { name: 'Shortcuts' }));
    const overview = screen.getByRole('dialog', { name: 'Keyboard shortcuts' });
    expect(within(overview).getAllByRole('definition')[0]).toHaveTextContent('⌘K');
  });

  it('shows the keys the same in every language, with the words around them translated', async () => {
    const { user } = setup({}, 'de-DE');
    await user.keyboard('?');
    const overview = screen.getByRole('dialog', { name: 'Tastenkürzel' });
    expect(
      within(overview)
        .getAllByRole('term')
        .map((t) => t.textContent),
    ).toEqual(['Suchen oder direkt öffnen', 'Tastenkürzel anzeigen', 'Go to Home', 'Go to Members']);
    expect(
      within(overview)
        .getAllByRole('definition')
        .map((d) => d.textContent),
    ).toEqual(['CtrlK', '?', 'GdannH', 'GdannM']);
  });

  it('opens the overview from the palette', async () => {
    const { user } = setup();
    await user.keyboard('{Control>}k{/Control}');
    await user.keyboard('shortcuts{Enter}');
    expect(await screen.findByRole('dialog', { name: 'Keyboard shortcuts' })).toBeInTheDocument();
  });
});
