import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { Badge } from '../base';
import { renderUi } from '../base/testing';
import { Tab, TabList, TabPanel, Tabs } from './Tabs';
import tabsCss from './Tabs.module.css?raw';

function MemberViews({ onChange }: { onChange?: (value: string) => void }) {
  return (
    <Tabs defaultValue="members" {...(onChange && { onValueChange: onChange })}>
      <TabList label="Member views">
        <Tab value="members">Members</Tab>
        <Tab value="invitations" extra={<Badge>2</Badge>}>
          Invitations
        </Tab>
        <Tab value="removed" disabled>
          Removed
        </Tab>
        <Tab value="audit">Audit</Tab>
      </TabList>
      <TabPanel value="members">The members</TabPanel>
      <TabPanel value="invitations">The open invitations</TabPanel>
      <TabPanel value="removed">Removed members</TabPanel>
      <TabPanel value="audit">The audit log</TabPanel>
    </Tabs>
  );
}

describe('Tabs', () => {
  it('is a named tab list whose chosen tab names the one panel shown', () => {
    renderUi(<MemberViews />);
    expect(screen.getByRole('tablist', { name: 'Member views' })).toBeInTheDocument();
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual([
      'Members',
      'Invitations 2',
      'Removed',
      'Audit',
    ]);
    const members = screen.getByRole('tab', { name: 'Members' });
    expect(members).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tab', { name: 'Invitations 2' })).toHaveAttribute('aria-selected', 'false');
    const panel = screen.getByRole('tabpanel', { name: 'Members' });
    expect(panel).toHaveTextContent('The members');
    expect(members).toHaveAttribute('aria-controls', panel.id);
    expect(screen.getAllByRole('tabpanel')).toHaveLength(1);
  });

  it('shows another view on a click', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderUi(<MemberViews onChange={onChange} />);
    await user.click(screen.getByRole('tab', { name: 'Invitations 2' }));
    expect(onChange).toHaveBeenCalledWith('invitations');
    expect(screen.getByRole('tabpanel', { name: 'Invitations 2' })).toHaveTextContent('The open invitations');
    expect(screen.queryByText('The members')).toBeNull();
  });

  it('moves with the arrow keys, Home and End, skipping a disabled tab, and Tab enters the panel', async () => {
    const user = userEvent.setup();
    renderUi(<MemberViews />);
    await user.tab();
    expect(screen.getByRole('tab', { name: 'Members' })).toHaveFocus();

    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('tab', { name: 'Invitations 2' })).toHaveFocus();
    expect(screen.getByRole('tabpanel')).toHaveTextContent('The open invitations');

    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('tab', { name: 'Audit' })).toHaveFocus();
    expect(screen.getByRole('tabpanel')).toHaveTextContent('The audit log');

    await user.keyboard('{Home}');
    expect(screen.getByRole('tab', { name: 'Members' })).toHaveFocus();
    await user.keyboard('{End}');
    expect(screen.getByRole('tab', { name: 'Audit' })).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(screen.getByRole('tab', { name: 'Invitations 2' })).toHaveFocus();

    await user.tab();
    expect(screen.getByRole('tabpanel', { name: 'Invitations 2' })).toHaveFocus();
  });

  it('follows its value when controlled', async () => {
    const user = userEvent.setup();
    function Controlled() {
      const [value, setValue] = useState('a');
      return (
        <>
          <p>Showing {value}</p>
          <Tabs value={value} onValueChange={setValue}>
            <TabList label="Views">
              <Tab value="a">First</Tab>
              <Tab value="b">Second</Tab>
            </TabList>
            <TabPanel value="a">One</TabPanel>
            <TabPanel value="b">Two</TabPanel>
          </Tabs>
        </>
      );
    }
    renderUi(<Controlled />);
    await user.click(screen.getByRole('tab', { name: 'Second' }));
    expect(screen.getByText('Showing b')).toBeInTheDocument();
    expect(screen.getByRole('tabpanel')).toHaveTextContent('Two');
  });

  it('cannot choose a disabled tab', async () => {
    const user = userEvent.setup();
    renderUi(<MemberViews />);
    const removed = screen.getByRole('tab', { name: 'Removed' });
    expect(removed).toBeDisabled();
    await user.click(removed);
    expect(screen.getByRole('tabpanel')).toHaveTextContent('The members');
  });

  it('draws the chosen tab’s 2 px bar over the list’s rule, inside the list’s clip', () => {
    // The list scrolls sideways, so it clips at its padding box: a border, or a bar reaching below
    // the padding box, would be cut. The rule is an inset shadow and the bar sits at the bottom edge.
    const list = /\.list\s*\{([^}]*)\}/.exec(tabsCss)?.[1] ?? '';
    expect(list).toMatch(/overflow-x: auto;/);
    expect(list).toMatch(/box-shadow: inset 0 -1px 0 var\(--border\);/);
    expect(list).not.toMatch(/border-bottom/);
    const bar = /\[data-state='active'\]::after\s*\{([^}]*)\}/.exec(tabsCss)?.[1] ?? '';
    expect(bar).toMatch(/inset: auto 0 0;/);
    expect(bar).toMatch(/height: 2px;/);
  });
});
