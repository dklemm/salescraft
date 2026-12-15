import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { Button, Icon } from '../base';
import { renderUi } from '../base/testing';
import { EmptyState } from './EmptyState';

describe('EmptyState', () => {
  it('says what is missing, why, and offers the first action', async () => {
    const user = userEvent.setup();
    const onInvite = vi.fn();
    renderUi(
      <EmptyState
        icon={Icon.User}
        title="You’re the only member"
        description="Invite your team to work on deals together."
        action={<Button onClick={onInvite}>Invite member</Button>}
      />,
    );
    expect(screen.getByRole('heading', { level: 2, name: 'You’re the only member' })).toBeInTheDocument();
    expect(screen.getByText('Invite your team to work on deals together.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    expect(onInvite).toHaveBeenCalledOnce();
  });

  it('keeps its icon from screen readers', () => {
    const { container } = renderUi(<EmptyState icon={Icon.User} title="Nothing here" />);
    const svg = container.querySelector('svg');
    expect(svg).toHaveAttribute('aria-hidden', 'true');
    expect(screen.getByRole('heading')).toHaveAccessibleName('Nothing here');
  });

  it('shows only what it is given', () => {
    const { container } = renderUi(<EmptyState title="No results" headingLevel={3} />);
    expect(screen.getByRole('heading', { level: 3, name: 'No results' })).toBeInTheDocument();
    expect(container.querySelector('svg')).toBeNull();
    expect(container.querySelector('p')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
  });
});
