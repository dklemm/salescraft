import { act, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { Confirm, type ConfirmProps } from './Confirm';
import { pressOutside, scrollLockStyle, withNonce } from './testing';

/** A promise the test settles by hand. */
function deferred() {
  let resolve: () => void = () => undefined;
  let reject: (e: Error) => void = () => undefined;
  const promise = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function Revoke({ onConfirm, tone }: { onConfirm: ConfirmProps['onConfirm']; tone?: 'primary' }) {
  return (
    <>
      <Button>Outside</Button>
      <Confirm
        trigger={<Button variant="danger">Revoke</Button>}
        title="Revoke the invitation to ana@example.com?"
        description="The link in their email stops working."
        confirmLabel="Revoke invitation"
        onConfirm={onConfirm}
        {...(tone !== undefined && { tone })}
      />
    </>
  );
}

async function open() {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Revoke' }));
  return user;
}

describe('Confirm', () => {
  it('is an alert dialog named by its question, the action named on its button', async () => {
    renderUi(<Revoke onConfirm={vi.fn()} />);
    await open();
    const dialog = screen.getByRole('alertdialog', { name: 'Revoke the invitation to ana@example.com?' });
    expect(dialog).toHaveAccessibleDescription('The link in their email stops working.');
    expect(dialog).toHaveAttribute('aria-modal', 'true');
    expect(screen.getByRole('button', { name: 'Revoke invitation' })).toBeInTheDocument();
  });

  it('starts on Cancel, so Enter alone never confirms', async () => {
    const onConfirm = vi.fn();
    renderUi(<Revoke onConfirm={onConfirm} />);
    const user = await open();
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(onConfirm).not.toHaveBeenCalled();
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoke' })).toHaveFocus();
  });

  it('runs the action and closes', async () => {
    const onConfirm = vi.fn();
    renderUi(<Revoke onConfirm={onConfirm} />);
    const user = await open();
    await user.click(screen.getByRole('button', { name: 'Revoke invitation' }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('holds the action back while it is disabled, and still lets the person cancel', async () => {
    const onConfirm = vi.fn();
    const onOpenChange = vi.fn();
    const user = userEvent.setup();
    renderUi(
      <Confirm
        open
        onOpenChange={onOpenChange}
        title="Revoke the invitation to ana@example.com?"
        confirmLabel="Revoke invitation"
        confirmDisabled
        onConfirm={onConfirm}
      />,
    );
    const action = screen.getByRole('button', { name: 'Revoke invitation' });
    expect(action).toBeDisabled();
    await user.click(action);
    expect(onConfirm).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('does not close on a click outside, only on Esc or Cancel', async () => {
    renderUi(<Revoke onConfirm={vi.fn()} />);
    const user = await open();
    await pressOutside();
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('stays open and busy while the action runs, then closes when it succeeds', async () => {
    const action = deferred();
    const onConfirm = vi.fn(() => action.promise);
    renderUi(<Revoke onConfirm={onConfirm} />);
    const user = await open();
    const confirm = screen.getByRole('button', { name: 'Revoke invitation' });
    await user.click(confirm);
    expect(confirm).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    await user.click(confirm);
    await user.keyboard('{Escape}');
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    await act(async () => {
      action.resolve();
      await action.promise;
    });
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('stays open when the action fails, for the caller’s error and another try', async () => {
    const action = deferred();
    function WithError() {
      const [error, setError] = useState<string>();
      return (
        <Confirm
          defaultOpen
          title="Revoke?"
          confirmLabel="Revoke invitation"
          tone="primary"
          onConfirm={() =>
            action.promise.catch((e: unknown) => {
              setError(String(e));
              throw e;
            })
          }
        >
          {error ? <p role="alert">{error}</p> : null}
        </Confirm>
      );
    }
    const user = userEvent.setup();
    renderUi(<WithError />);
    await user.click(screen.getByRole('button', { name: 'Revoke invitation' }));
    await act(async () => {
      action.reject(new Error('conflict'));
      await action.promise.catch(() => undefined);
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('conflict');
    const confirm = screen.getByRole('button', { name: 'Revoke invitation' });
    expect(confirm).not.toHaveAttribute('aria-busy');
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('can be held open by the caller and says Cancel in the reader’s language', async () => {
    const onOpenChange = vi.fn();
    const user = userEvent.setup();
    renderUi(
      <Confirm
        open
        onOpenChange={onOpenChange}
        title="Widerrufen?"
        confirmLabel="Einladung widerrufen"
        onConfirm={vi.fn()}
      />,
      'de-DE',
    );
    expect(screen.getByRole('alertdialog')).not.toHaveAttribute('aria-describedby');
    await user.click(screen.getByRole('button', { name: 'Abbrechen' }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('without a trigger, gives the focus back on close to where it was when it opened', async () => {
    function HeldByOwner() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <Button
            onClick={() => {
              setOpen(true);
            }}
          >
            Revoke…
          </Button>
          <Confirm
            open={open}
            onOpenChange={setOpen}
            title="Revoke?"
            confirmLabel="Revoke"
            onConfirm={vi.fn()}
          />
        </>
      );
    }
    const user = userEvent.setup();
    renderUi(<HeldByOwner />);
    await user.click(screen.getByRole('button', { name: 'Revoke…' }));
    expect(await screen.findByRole('button', { name: 'Cancel' })).toHaveFocus();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoke…' })).toHaveFocus();
  });

  it('takes a cancel label of its own', () => {
    renderUi(
      <Confirm defaultOpen title="Leave?" confirmLabel="Leave" cancelLabel="Stay" onConfirm={vi.fn()} />,
    );
    expect(screen.getByRole('button', { name: 'Stay' })).toHaveFocus();
  });

  it('locks the page’s scroll under the CSP nonce', async () => {
    withNonce('Y29uZmlybS1ub25jZS0wMDE');
    renderUi(<Revoke onConfirm={vi.fn()} />);
    await open();
    expect(scrollLockStyle()?.getAttribute('nonce')).toBe('Y29uZmlybS1ub25jZS0wMDE');
  });
});
