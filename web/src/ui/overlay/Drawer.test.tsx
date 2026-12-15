import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { DialogClose, Drawer, type DrawerSide } from './Dialog';
import { scrollLockStyle, withNonce } from './testing';

function EditMember({ side }: { side?: DrawerSide }) {
  return (
    <Drawer
      trigger={<Button>Change role and access</Button>}
      title="Ana Lima"
      description="Role and business lines"
      {...(side !== undefined && { side })}
      footer={
        <DialogClose>
          <Button variant="primary">Done</Button>
        </DialogClose>
      }
    >
      <input aria-label="Role" />
    </Drawer>
  );
}

describe('Drawer', () => {
  it('opens as a modal dialog named by its title and described', async () => {
    const user = userEvent.setup();
    renderUi(<EditMember />);
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    const drawer = screen.getByRole('dialog', { name: 'Ana Lima' });
    expect(drawer).toHaveAccessibleDescription('Role and business lines');
    expect(drawer).toHaveAttribute('aria-modal', 'true');
  });

  it('keeps the focus inside and gives it back on close', async () => {
    const user = userEvent.setup();
    renderUi(<EditMember />);
    const trigger = screen.getByRole('button', { name: 'Change role and access' });
    await user.click(trigger);
    const drawer = screen.getByRole('dialog');
    for (let i = 0; i < 5; i++) {
      await user.tab({ shift: i % 2 === 1 });
      expect(drawer).toContainElement(document.activeElement as HTMLElement);
    }
    await user.click(screen.getByRole('button', { name: 'Done' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('closes on Esc and from its close button', async () => {
    const user = userEvent.setup();
    renderUi(<EditMember side="left" />);
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    await user.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('slides from the side asked for, the right by default', async () => {
    const user = userEvent.setup();
    const { unmount } = renderUi(<EditMember />);
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    const right = screen.getByRole('dialog').className;
    unmount();
    renderUi(<EditMember side="left" />);
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    expect(screen.getByRole('dialog').className).not.toBe(right);
  });

  it('locks the page’s scroll under the CSP nonce', async () => {
    withNonce('ZHJhd2VyLW5vbmNlLTAwMDE');
    const user = userEvent.setup();
    renderUi(<EditMember />);
    await user.click(screen.getByRole('button', { name: 'Change role and access' }));
    expect(scrollLockStyle()?.getAttribute('nonce')).toBe('ZHJhd2VyLW5vbmNlLTAwMDE');
  });
});
