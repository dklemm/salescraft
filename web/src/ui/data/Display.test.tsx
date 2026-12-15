// PageHeader, DescriptionList and Skeleton: the smaller parts of the data display.
import { screen, within } from '@testing-library/react';

import { Button } from '../base';
import { renderUi } from '../base/testing';
import { DescriptionList } from './DescriptionList';
import { PageHeader } from './PageHeader';
import { Skeleton } from './Skeleton';
import { Tab, TabList, Tabs } from './Tabs';

describe('PageHeader', () => {
  it('gives the page its one h1, a description, its actions and what goes below', () => {
    renderUi(
      <PageHeader
        title="Members"
        description="Who works in this workspace, and on which business lines."
        actions={<Button variant="primary">Invite member</Button>}
      >
        <Tabs defaultValue="a">
          <TabList label="Member views">
            <Tab value="a">Members</Tab>
          </TabList>
        </Tabs>
      </PageHeader>,
    );
    const header = screen.getByRole('banner');
    expect(within(header).getAllByRole('heading')).toHaveLength(1);
    expect(within(header).getByRole('heading', { level: 1, name: 'Members' })).toBeInTheDocument();
    expect(within(header).getByText(/on which business lines/)).toBeInTheDocument();
    expect(within(header).getByRole('button', { name: 'Invite member' })).toBeInTheDocument();
    expect(within(header).getByRole('tablist', { name: 'Member views' })).toBeInTheDocument();
  });

  it('shows only the title when that is all it has', () => {
    const { container } = renderUi(<PageHeader title="Home" />);
    expect(screen.getByRole('heading', { level: 1, name: 'Home' })).toBeInTheDocument();
    expect(container.querySelector('p')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('DescriptionList', () => {
  it('pairs each term with its value in a description list', () => {
    const { container } = renderUi(
      <DescriptionList
        items={[
          { key: 'email', term: 'Email', details: 'ana@example.com' },
          { key: 'role', term: 'Role', details: 'Admin' },
        ]}
      />,
    );
    const list = container.querySelector('dl');
    if (!list) throw new Error('no <dl>');
    const terms = within(list).getAllByRole('term');
    const details = within(list).getAllByRole('definition');
    expect(terms.map((t) => t.textContent)).toEqual(['Email', 'Role']);
    expect(details.map((d) => d.textContent)).toEqual(['ana@example.com', 'Admin']);
    expect(terms[0]?.nextElementSibling).toBe(details[0]);
  });

  it('stacks terms above values when asked', () => {
    const { container } = renderUi(
      <DescriptionList layout="stacked" items={[{ key: 'a', term: 'A', details: '1' }]} />,
    );
    const columns = renderUi(<DescriptionList items={[{ key: 'a', term: 'A', details: '1' }]} />).container;
    expect(container.querySelector('dl')?.className).not.toBe(columns.querySelector('dl')?.className);
  });
});

describe('Skeleton', () => {
  it('is hidden from screen readers', () => {
    const { container } = renderUi(<Skeleton />);
    expect(container.firstElementChild).toHaveAttribute('aria-hidden', 'true');
  });

  it('takes its shape and width from classes, never an inline style (the CSP)', () => {
    const { container } = renderUi(
      <>
        <Skeleton />
        <Skeleton shape="heading" width="half" />
        <Skeleton shape="circle" width="quarter" />
        <Skeleton shape="block" />
      </>,
    );
    const shapes = Array.from(container.children);
    expect(new Set(shapes.map((s) => s.className)).size).toBe(4);
    for (const shape of shapes) {
      expect(shape).not.toHaveAttribute('style');
    }
  });
});
