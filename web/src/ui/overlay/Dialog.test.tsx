import { act, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { Dialog, DialogClose } from './Dialog';
import { pressOutside, scrollLockStyle, withNonce } from './testing';

function Invite({ description }: { description?: string }) {
  return (
    <>
      <Button>Outside</Button>
      <Dialog
        trigger={<Button>Invite member</Button>}
        title="Invite a member"
        {...(description !== undefined && { description })}
        footer={
          <>
            <DialogClose>
              <Button>Cancel</Button>
            </DialogClose>
            <Button variant="primary">Send invitation</Button>
          </>
        }
      >
        <input aria-label="Email" />
      </Dialog>
    </>
  );
}

function HeldOpen() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        onClick={() => {
          setOpen(true);
        }}
      >
        Open from elsewhere
      </Button>
      <Dialog open={open} onOpenChange={setOpen} title="Held open">
        <input aria-label="Name" />
      </Dialog>
    </>
  );
}

describe('Dialog', () => {
  it('gives the focus back to what opened it when it has no trigger', async () => {
    const user = userEvent.setup();
    renderUi(<HeldOpen />);
    const opener = screen.getByRole('button', { name: 'Open from elsewhere' });
    await user.click(opener);
    expect(screen.getByRole('dialog', { name: 'Held open' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
  });

  it('opens from its trigger, named by its title and described by its description', async () => {
    const user = userEvent.setup();
    renderUi(<Invite description="They get an email with a link." />);
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    const dialog = screen.getByRole('dialog', { name: 'Invite a member' });
    expect(dialog).toHaveAccessibleDescription('They get an email with a link.');
    expect(screen.getByRole('heading', { name: 'Invite a member' })).toBeInTheDocument();
  });

  it('has no description unless given one', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />);
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    expect(screen.getByRole('dialog')).not.toHaveAttribute('aria-describedby');
  });

  it('traps the focus, closes on Esc and returns the focus to its trigger', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />);
    const trigger = screen.getByRole('button', { name: 'Invite member' });
    await user.click(trigger);
    const dialog = screen.getByRole('dialog');
    expect(dialog).toContainElement(document.activeElement as HTMLElement);
    // Tab around more often than there are controls: the focus never leaves the dialog.
    for (let i = 0; i < 6; i++) {
      await user.tab();
      expect(dialog).toContainElement(document.activeElement as HTMLElement);
    }
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('makes the page behind inert while open', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />);
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    expect(screen.queryByRole('button', { name: 'Outside' })).not.toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(screen.getByRole('button', { name: 'Outside' })).toBeInTheDocument();
  });

  it('closes from its close button and from a DialogClose in the footer', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />);
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    await user.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('closes on a press outside, unlike a Confirm', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />);
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    await pressOutside();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('stays open on a press outside when asked to keep, and still closes on Esc', async () => {
    const user = userEvent.setup();
    renderUi(
      <Dialog keepOnPressOutside trigger={<Button>Show secret</Button>} title="Your secret">
        <p>s3cret</p>
      </Dialog>,
    );
    await user.click(screen.getByRole('button', { name: 'Show secret' }));
    await pressOutside();
    expect(screen.getByRole('dialog', { name: 'Your secret' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('names its close button in the reader’s language', async () => {
    const user = userEvent.setup();
    renderUi(<Invite />, 'de-CH');
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    expect(screen.getByRole('button', { name: 'Schliessen' })).toBeInTheDocument();
  });

  it('can be held open by the caller, which hears every change', async () => {
    const user = userEvent.setup();
    const changes: boolean[] = [];
    function Held() {
      const [open, setOpen] = useState(true);
      return (
        <Dialog
          open={open}
          onOpenChange={(next) => {
            changes.push(next);
            setOpen(next);
          }}
          title="Edit"
          size="lg"
        />
      );
    }
    renderUi(<Held />);
    expect(screen.getByRole('dialog', { name: 'Edit' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(changes).toEqual([false]);
  });

  it('locks the page’s scroll with a style element carrying the page’s CSP nonce', async () => {
    withNonce('dGVzdC1ub25jZS0xMjM0NQ');
    const user = userEvent.setup();
    renderUi(<Invite />);
    expect(scrollLockStyle()).toBeUndefined();
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    expect(scrollLockStyle()?.getAttribute('nonce')).toBe('dGVzdC1ub25jZS0xMjM0NQ');
    await user.keyboard('{Escape}');
    await act(() => Promise.resolve());
    expect(scrollLockStyle()).toBeUndefined();
  });
});
