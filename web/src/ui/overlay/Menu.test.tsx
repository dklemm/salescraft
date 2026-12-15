import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { Button, IconButton, Icon } from '../base';
import { renderUi } from '../base/testing';
import {
  Menu,
  MenuCheckboxItem,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
} from './Menu';
import { Confirm } from './Confirm';
import { scrollLockStyle, withNonce } from './testing';

function RowActions({
  onEdit,
  onRevoke,
  modal,
}: {
  onEdit: () => void;
  onRevoke: () => void;
  modal?: boolean;
}) {
  return (
    <>
      <Button>Outside</Button>
      <Menu
        trigger={<IconButton label="Actions for Ana Lima" icon={<Icon.ChevronDown size={16} />} />}
        {...(modal !== undefined && { modal })}
      >
        <MenuLabel>ana@example.com</MenuLabel>
        <MenuItem onSelect={onEdit} icon={<Icon.User size={14} />}>
          Change role and access
        </MenuItem>
        <MenuItem onSelect={vi.fn()} disabled>
          Remove member
        </MenuItem>
        <MenuSeparator />
        <MenuItem onSelect={onRevoke} tone="danger">
          Revoke invitation
        </MenuItem>
      </Menu>
    </>
  );
}

// The pattern MenuItem's doc gives for a danger item: the item opens a controlled Confirm rendered
// beside the menu, not inside it (the menu's content unmounts when the menu closes).
function RevokeFromMenu({ onRevoke }: { onRevoke: () => void }) {
  const [confirming, setConfirming] = useState(false);
  return (
    <>
      <RowActions
        onEdit={vi.fn()}
        onRevoke={() => {
          setConfirming(true);
        }}
      />
      <Confirm
        open={confirming}
        onOpenChange={setConfirming}
        title="Revoke the invitation to ana@example.com?"
        description="They can no longer use the link."
        confirmLabel="Revoke invitation"
        onConfirm={onRevoke}
      />
    </>
  );
}

function Settings() {
  const [theme, setTheme] = useState('system');
  const [compact, setCompact] = useState(false);
  return (
    <Menu trigger={<Button>Ana Lima</Button>} align="end">
      <MenuSub label="Theme">
        <MenuRadioGroup value={theme} onValueChange={setTheme}>
          <MenuRadioItem value="system">System</MenuRadioItem>
          <MenuRadioItem value="light">Light</MenuRadioItem>
          <MenuRadioItem value="dark" lang="en">
            Dark
          </MenuRadioItem>
        </MenuRadioGroup>
      </MenuSub>
      <MenuCheckboxItem checked={compact} onCheckedChange={setCompact}>
        Compact
      </MenuCheckboxItem>
    </Menu>
  );
}

describe('Menu', () => {
  it('is a menu button that opens a menu of its items', async () => {
    const user = userEvent.setup();
    renderUi(<RowActions onEdit={vi.fn()} onRevoke={vi.fn()} />);
    const trigger = screen.getByRole('button', { name: 'Actions for Ana Lima' });
    expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    await user.click(trigger);
    const menu = screen.getByRole('menu');
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((i) => i.textContent),
    ).toEqual(['Change role and access', 'Remove member', 'Revoke invitation']);
    expect(within(menu).getByText('ana@example.com')).not.toHaveAttribute('role', 'menuitem');
    expect(within(menu).getByRole('separator')).toBeInTheDocument();
    expect(within(menu).getByRole('menuitem', { name: 'Remove member' })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
  });

  it('is worked by keyboard: arrows skip disabled items, Enter chooses, the focus goes back', async () => {
    const user = userEvent.setup();
    const onEdit = vi.fn();
    const onRevoke = vi.fn();
    renderUi(<RowActions onEdit={onEdit} onRevoke={onRevoke} />);
    const trigger = screen.getByRole('button', { name: 'Actions for Ana Lima' });
    trigger.focus();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('menuitem', { name: 'Change role and access' })).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(screen.getByRole('menuitem', { name: 'Revoke invitation' })).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(onRevoke).toHaveBeenCalledTimes(1);
    expect(onEdit).not.toHaveBeenCalled();
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('closes on Esc without choosing', async () => {
    const user = userEvent.setup();
    const onEdit = vi.fn();
    renderUi(<RowActions onEdit={onEdit} onRevoke={vi.fn()} />);
    await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    expect(onEdit).not.toHaveBeenCalled();
  });

  it('chooses with a click', async () => {
    const user = userEvent.setup();
    const onEdit = vi.fn();
    renderUi(<RowActions onEdit={onEdit} onRevoke={vi.fn()} />);
    await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
    await user.click(screen.getByRole('menuitem', { name: 'Change role and access' }));
    expect(onEdit).toHaveBeenCalledTimes(1);
  });

  it('opens a submenu with the right arrow and ticks the chosen radio item', async () => {
    const user = userEvent.setup();
    renderUi(<Settings />);
    screen.getByRole('button', { name: 'Ana Lima' }).focus();
    await user.keyboard('{Enter}');
    const theme = screen.getByRole('menuitem', { name: 'Theme' });
    expect(theme).toHaveAttribute('aria-haspopup', 'menu');
    expect(theme).toHaveFocus();
    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('menuitemradio', { name: 'System' })).toHaveAttribute('aria-checked', 'true');
    expect(screen.getByRole('menuitemradio', { name: 'Dark' })).toHaveAttribute('lang', 'en');
    await user.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    await user.keyboard('{Enter}{ArrowRight}');
    expect(screen.getByRole('menuitemradio', { name: 'Dark' })).toHaveAttribute('aria-checked', 'true');
    expect(screen.getByRole('menuitemradio', { name: 'System' })).toHaveAttribute('aria-checked', 'false');
  });

  it('switches a checkbox item', async () => {
    const user = userEvent.setup();
    renderUi(<Settings />);
    await user.click(screen.getByRole('button', { name: 'Ana Lima' }));
    expect(screen.getByRole('menuitemcheckbox', { name: 'Compact' })).toHaveAttribute(
      'aria-checked',
      'false',
    );
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'Compact' }));
    await user.click(screen.getByRole('button', { name: 'Ana Lima' }));
    expect(screen.getByRole('menuitemcheckbox', { name: 'Compact' })).toHaveAttribute('aria-checked', 'true');
  });

  it('is modal by default: the page behind is inert and its scroll locked under the CSP nonce', async () => {
    withNonce('bWVudS1ub25jZS0wMDAwMDE');
    const user = userEvent.setup();
    renderUi(<RowActions onEdit={vi.fn()} onRevoke={vi.fn()} />);
    await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
    expect(screen.queryByRole('button', { name: 'Outside' })).not.toBeInTheDocument();
    expect(scrollLockStyle()?.getAttribute('nonce')).toBe('bWVudS1ub25jZS0wMDAwMDE');
  });

  // Found by web/e2e/a11y.spec.ts (axe aria-hidden-focus): Radix hid the page with aria-hidden alone,
  // leaving its buttons focusable. A26 (docs/assumptions/design-system.md): the page behind is inert.
  it('makes the page behind inert while open, and gives it back on close', async () => {
    const user = userEvent.setup();
    renderUi(<RowActions onEdit={vi.fn()} onRevoke={vi.fn()} />);
    const outside = screen.getByRole('button', { name: 'Outside' });
    const trigger = screen.getByRole('button', { name: 'Actions for Ana Lima' });
    await user.click(trigger);
    const menu = await screen.findByRole('menu');
    expect(outside.closest('[inert]')).not.toBeNull();
    expect(trigger.closest('[inert]')).not.toBeNull();
    expect(menu.closest('[inert]')).toBeNull();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    expect(document.querySelector('[inert]')).toBeNull();
    await waitFor(() => {
      expect(trigger).toHaveFocus();
    });
  });

  it('can be non-modal: nothing locked, the page stays reachable', async () => {
    const user = userEvent.setup();
    renderUi(<RowActions onEdit={vi.fn()} onRevoke={vi.fn()} modal={false} />);
    await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
    expect(screen.getByRole('menu')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Outside' })).toBeInTheDocument();
    expect(scrollLockStyle()).toBeUndefined();
    expect(document.querySelector('[inert]')).toBeNull();
  });

  describe('a danger item that asks with a Confirm beside the menu', () => {
    async function expectConfirmThenEscBack(user: ReturnType<typeof userEvent.setup>, onRevoke: () => void) {
      const dialog = await screen.findByRole('alertdialog', {
        name: 'Revoke the invitation to ana@example.com?',
      });
      expect(screen.queryByRole('menu')).not.toBeInTheDocument();
      await waitFor(() => {
        expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus();
      });
      await user.keyboard('{Escape}');
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Actions for Ana Lima' })).toHaveFocus();
      });
      expect(document.body.style.pointerEvents).not.toBe('none');
      expect(onRevoke).not.toHaveBeenCalled();
      // The page is usable again: the Outside button takes a click.
      await user.click(screen.getByRole('button', { name: 'Outside' }));
    }

    it('chosen by keyboard: the confirmation opens on Cancel, Esc gives the focus back', async () => {
      const user = userEvent.setup();
      const onRevoke = vi.fn();
      renderUi(<RevokeFromMenu onRevoke={onRevoke} />);
      screen.getByRole('button', { name: 'Actions for Ana Lima' }).focus();
      await user.keyboard('{Enter}');
      await user.keyboard('{ArrowDown}{Enter}');
      await expectConfirmThenEscBack(user, onRevoke);
    });

    it('chosen by click: the confirmation opens on Cancel, Esc gives the focus back', async () => {
      const user = userEvent.setup();
      const onRevoke = vi.fn();
      renderUi(<RevokeFromMenu onRevoke={onRevoke} />);
      await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
      await user.click(screen.getByRole('menuitem', { name: 'Revoke invitation' }));
      await expectConfirmThenEscBack(user, onRevoke);
    });

    it('confirmed: the action runs and the page is usable again', async () => {
      const user = userEvent.setup();
      const onRevoke = vi.fn();
      renderUi(<RevokeFromMenu onRevoke={onRevoke} />);
      await user.click(screen.getByRole('button', { name: 'Actions for Ana Lima' }));
      await user.click(screen.getByRole('menuitem', { name: 'Revoke invitation' }));
      await user.click(await screen.findByRole('button', { name: 'Revoke invitation' }));
      expect(onRevoke).toHaveBeenCalledTimes(1);
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(document.body.style.pointerEvents).not.toBe('none');
    });
  });
});
