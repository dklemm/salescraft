import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { IconButton, Icon } from '../base';
import { renderUi } from '../base/testing';
import { Tooltip } from './Tooltip';

function Copy() {
  return (
    <Tooltip content="Copy link">
      <IconButton label="Copy link" icon={<Icon.Check size={16} />} />
    </Tooltip>
  );
}

describe('Tooltip', () => {
  it('shows on keyboard focus and describes what it sits on', async () => {
    const user = userEvent.setup();
    renderUi(<Copy />);
    await user.tab();
    const button = screen.getByRole('button', { name: 'Copy link' });
    expect(button).toHaveFocus();
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent('Copy link');
    expect(button).toHaveAccessibleDescription('Copy link');
  });

  it('hides on Esc, the focus staying where it was', async () => {
    const user = userEvent.setup();
    renderUi(<Copy />);
    await user.tab();
    await screen.findByRole('tooltip');
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Copy link' })).toHaveFocus();
  });

  it('never replaces the name: the button is named without it', () => {
    renderUi(<Copy />);
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeInTheDocument();
  });
});
