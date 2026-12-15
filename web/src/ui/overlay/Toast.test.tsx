import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Component, type ReactNode } from 'react';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { MAX_TOASTS, TOAST_DURATION_MS, ToastProvider, useToast } from './Toast';

function Members() {
  const toast = useToast();
  return (
    <>
      <Button
        onClick={() => {
          toast.success('Invitation sent', { description: 'ana@example.com gets an email with a link.' });
        }}
      >
        Invite
      </Button>
      <Button
        onClick={() => {
          toast.info('Access changed');
        }}
      >
        Change
      </Button>
    </>
  );
}

function renderToasts(locale?: 'de-CH') {
  return renderUi(
    <ToastProvider>
      <Members />
    </ToastProvider>,
    locale,
  );
}

describe('Toast', () => {
  it('shows a toast in a labelled notifications region', async () => {
    const user = userEvent.setup();
    renderToasts();
    const region = screen.getByRole('region', { name: 'Notifications (F8)' });
    await user.click(screen.getByRole('button', { name: 'Invite' }));
    const toast = within(region).getByRole('listitem');
    expect(toast).toHaveTextContent('Invitation sent');
    expect(toast).toHaveTextContent('ana@example.com gets an email with a link.');
  });

  it('is announced politely as a status, never interrupting', async () => {
    const user = userEvent.setup();
    renderToasts();
    await user.click(screen.getByRole('button', { name: 'Change' }));
    const status = await screen.findByRole('status');
    expect(status).toHaveAttribute('aria-live', 'polite');
    await screen.findByText(/Notification: Access changed/);
  });

  it('is dismissed by its close button, named in the reader’s language', async () => {
    const user = userEvent.setup();
    renderToasts('de-CH');
    expect(screen.getByRole('region', { name: 'Benachrichtigungen (F8)' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Invite' }));
    await user.click(screen.getByRole('button', { name: 'Benachrichtigung schliessen' }));
    expect(screen.queryByText('Invitation sent')).not.toBeInTheDocument();
  });

  it('goes by itself after its time', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
    renderToasts();
    await user.click(screen.getByRole('button', { name: 'Change' }));
    expect(screen.getByText('Access changed')).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(TOAST_DURATION_MS - 100);
    });
    expect(screen.getByText('Access changed')).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(200);
    });
    expect(screen.queryByText('Access changed')).not.toBeInTheDocument();
  });

  // docs/SPEC.md §4.2 (A25): gone after five seconds unless pointed at or focused.
  it('stays while pointed at, and goes its time after the pointer leaves', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
    renderToasts();
    await user.click(screen.getByRole('button', { name: 'Change' }));
    await user.hover(screen.getByText('Access changed'));
    act(() => {
      vi.advanceTimersByTime(TOAST_DURATION_MS * 2);
    });
    expect(screen.getByText('Access changed')).toBeInTheDocument();
    await user.unhover(screen.getByText('Access changed'));
    act(() => {
      vi.advanceTimersByTime(TOAST_DURATION_MS + 100);
    });
    expect(screen.queryByText('Access changed')).not.toBeInTheDocument();
  });

  it('stays while focused, and goes its time after the focus leaves', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
    renderToasts();
    await user.click(screen.getByRole('button', { name: 'Change' }));
    act(() => {
      screen.getByRole('button', { name: 'Dismiss notification' }).focus();
    });
    act(() => {
      vi.advanceTimersByTime(TOAST_DURATION_MS * 2);
    });
    expect(screen.getByText('Access changed')).toBeInTheDocument();
    act(() => {
      screen.getByRole('button', { name: 'Invite' }).focus();
    });
    act(() => {
      vi.advanceTimersByTime(TOAST_DURATION_MS + 100);
    });
    expect(screen.queryByText('Access changed')).not.toBeInTheDocument();
  });

  it(`shows at most ${String(MAX_TOASTS)} at once, the newest kept`, async () => {
    const user = userEvent.setup();
    renderToasts();
    await user.click(screen.getByRole('button', { name: 'Invite' }));
    for (let i = 0; i < MAX_TOASTS; i++) await user.click(screen.getByRole('button', { name: 'Change' }));
    const region = screen.getByRole('region', { name: 'Notifications (F8)' });
    const toasts = within(region).getAllByRole('listitem');
    expect(toasts).toHaveLength(MAX_TOASTS);
    for (const toast of toasts) expect(toast).toHaveTextContent('Access changed');
  });

  it('needs a ToastProvider: without one, useToast fails loudly rather than drop the message', () => {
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
    render(
      <Catch>
        <Members />
      </Catch>,
      { onCaughtError },
    );
    expect(screen.getByText('useToast needs a ToastProvider around the component')).toBeInTheDocument();
    expect(onCaughtError).toHaveBeenCalledTimes(1);
  });
});
