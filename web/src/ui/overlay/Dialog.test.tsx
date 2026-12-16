import { act, screen, waitFor } from '@testing-library/react';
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
  describe('a body taller than its room', () => {
    // jsdom lays nothing out: a body "scrolls" here when it holds more than `rows` paragraphs.
    function layOut(rows: number) {
      vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(100);
      vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockImplementation(function (this: HTMLElement) {
        return this.querySelectorAll(':scope > p').length > rows ? 400 : 100;
      });
    }

    // The setup's ResizeObserver does nothing; this one hands its callback to the test, to fire.
    function captureResize() {
      let report: ResizeObserverCallback = () => undefined;
      const original = globalThis.ResizeObserver;
      globalThis.ResizeObserver = class {
        constructor(callback: ResizeObserverCallback) {
          report = callback;
        }
        observe() {
          return undefined;
        }
        unobserve() {
          return undefined;
        }
        disconnect() {
          return undefined;
        }
      };
      return {
        fire: () => {
          act(() => {
            report([], {} as ResizeObserver);
          });
        },
        restore: () => {
          globalThis.ResizeObserver = original;
        },
      };
    }

    function Notes({ count }: { count: number }) {
      return (
        <Dialog open title="Shortcuts">
          {Array.from({ length: count }, (_, i) => (
            <p key={i}>Note {i}</p>
          ))}
        </Dialog>
      );
    }

    it('is a Tab stop named by the title, after the close button, which keeps the first focus', async () => {
      // Regression: the `?` shortcuts dialog held only text and overflowed, so the keyboard could
      // not scroll it (axe scrollable-region-focusable).
      layOut(3);
      const user = userEvent.setup();
      renderUi(<Notes count={10} />);
      const region = screen.getByRole('region', { name: 'Shortcuts' });
      expect(region).toHaveAttribute('tabindex', '0');
      expect(region).toHaveTextContent('Note 9');
      expect(screen.getByRole('button', { name: 'Close' })).toHaveFocus();
      await user.tab();
      expect(region).toHaveFocus();
      expect(screen.getByRole('dialog', { name: 'Shortcuts' })).toBeInTheDocument();
    });

    it('is no Tab stop while its content fits, and becomes one when the content grows', async () => {
      layOut(3);
      const user = userEvent.setup();
      function Growing() {
        const [count, setCount] = useState(2);
        return (
          <Dialog open title="Shortcuts">
            <Button
              onClick={() => {
                setCount(5);
              }}
            >
              More
            </Button>
            {Array.from({ length: count }, (_, i) => (
              <p key={i}>Note {i}</p>
            ))}
          </Dialog>
        );
      }
      renderUi(<Growing />);
      expect(screen.queryByRole('region')).not.toBeInTheDocument();
      expect(screen.getByText('Note 0').parentElement).not.toHaveAttribute('tabindex');
      await user.click(screen.getByRole('button', { name: 'More' }));
      expect(await screen.findByRole('region', { name: 'Shortcuts' })).toHaveAttribute('tabindex', '0');
    });

    function Shrinking({ from }: { from: number }) {
      const [count, setCount] = useState(from);
      return (
        <Dialog open title="Shortcuts">
          <Button
            onClick={() => {
              setCount(2);
            }}
          >
            Fewer
          </Button>
          {Array.from({ length: count }, (_, i) => (
            <p key={i}>Note {i}</p>
          ))}
        </Dialog>
      );
    }

    it('stops being a Tab stop once its content fits again', async () => {
      layOut(3);
      const user = userEvent.setup();
      renderUi(<Shrinking from={6} />);
      expect(screen.getByRole('region', { name: 'Shortcuts' })).toHaveAttribute('tabindex', '0');
      await user.click(screen.getByRole('button', { name: 'Fewer' }));
      await waitFor(() => {
        expect(screen.queryByRole('region')).not.toBeInTheDocument();
      });
      expect(screen.getByText('Note 0').parentElement).not.toHaveAttribute('tabindex');
    });

    it('keeps the focus inside while it holds it and its content comes to fit, then stops being a Tab stop', async () => {
      // Regression (review web-ui#1): dropping the tabindex of the focused body sent the focus to the
      // document's body, out of the dialog.
      let fits = false;
      vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(100);
      vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockImplementation(() => (fits ? 100 : 400));
      const resize = captureResize();
      try {
        const user = userEvent.setup();
        renderUi(<Notes count={1} />);
        const region = screen.getByRole('region', { name: 'Shortcuts' });
        await user.tab();
        expect(region).toHaveFocus();
        fits = true;
        resize.fire();
        expect(region).toHaveAttribute('tabindex', '0');
        expect(region).toHaveFocus();
        await user.tab();
        expect(screen.getByRole('button', { name: 'Close' })).toHaveFocus();
        expect(screen.queryByRole('region')).not.toBeInTheDocument();
      } finally {
        resize.restore();
      }
    });

    it('becomes a Tab stop when a resize leaves its content less room', () => {
      let room = 400;
      vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(() => room);
      vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(300);
      const resize = captureResize();
      try {
        renderUi(<Notes count={2} />);
        expect(screen.queryByRole('region')).not.toBeInTheDocument();
        room = 100;
        resize.fire();
        expect(screen.getByRole('region', { name: 'Shortcuts' })).toHaveAttribute('tabindex', '0');
      } finally {
        resize.restore();
      }
    });
  });
});
