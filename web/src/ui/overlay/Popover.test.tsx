import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { Popover } from './Popover';
import { pressOutside, scrollLockStyle } from './testing';

function Filter({ modal }: { modal?: boolean }) {
  return (
    <>
      <Button>Outside</Button>
      <Popover trigger={<Button>Filter</Button>} label="Filter deals" {...(modal !== undefined && { modal })}>
        <input aria-label="Owner" />
      </Popover>
    </>
  );
}

describe('Popover', () => {
  it('opens a panel named by its label from its trigger', async () => {
    const user = userEvent.setup();
    renderUi(<Filter />);
    const trigger = screen.getByRole('button', { name: 'Filter' });
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    await user.click(trigger);
    expect(screen.getByRole('dialog', { name: 'Filter deals' })).toBeInTheDocument();
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
  });

  it('closes on Esc and gives the focus back', async () => {
    const user = userEvent.setup();
    renderUi(<Filter />);
    const trigger = screen.getByRole('button', { name: 'Filter' });
    await user.click(trigger);
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('is not modal by default: the page stays reachable, a press outside closes it', async () => {
    const user = userEvent.setup();
    renderUi(<Filter />);
    await user.click(screen.getByRole('button', { name: 'Filter' }));
    expect(screen.getByRole('button', { name: 'Outside' })).toBeInTheDocument();
    expect(scrollLockStyle()).toBeUndefined();
    await pressOutside();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('can be modal: the page behind inert and its scroll locked', async () => {
    const user = userEvent.setup();
    renderUi(<Filter modal />);
    await user.click(screen.getByRole('button', { name: 'Filter' }));
    expect(screen.queryByRole('button', { name: 'Outside' })).not.toBeInTheDocument();
    expect(scrollLockStyle()).toBeDefined();
  });

  // A26 (docs/assumptions/design-system.md): modal means the page behind is inert, not only hidden
  // with aria-hidden (axe aria-hidden-focus, found by web/e2e/a11y.spec.ts on the modal Menu).
  it('when modal, makes the page behind inert while open, and gives it back on close', async () => {
    const user = userEvent.setup();
    renderUi(<Filter modal />);
    const outside = screen.getByRole('button', { name: 'Outside' });
    await user.click(screen.getByRole('button', { name: 'Filter' }));
    const panel = await screen.findByRole('dialog', { name: 'Filter deals' });
    expect(outside.closest('[inert]')).not.toBeNull();
    expect(panel.closest('[inert]')).toBeNull();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(document.querySelector('[inert]')).toBeNull();
  });

  it('when not modal, makes nothing inert', async () => {
    const user = userEvent.setup();
    renderUi(<Filter />);
    await user.click(screen.getByRole('button', { name: 'Filter' }));
    await screen.findByRole('dialog', { name: 'Filter deals' });
    expect(document.querySelector('[inert]')).toBeNull();
  });
});
