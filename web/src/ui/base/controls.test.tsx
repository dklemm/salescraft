// The smaller base components: choices (Checkbox, Switch, RadioGroup) and the display ones (Badge, Kbd,
// Card, Spinner).
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import { Badge } from './Badge';
import { Card } from './Card';
import { Checkbox, type CheckedState } from './Checkbox';
import { Kbd } from './Kbd';
import { RadioGroup } from './RadioGroup';
import { Spinner, SpinnerGlyph } from './Spinner';
import { Switch } from './Switch';
import { renderUi } from './testing';

describe('Checkbox', () => {
  it('is a checkbox named by its label; Space and a click on the label toggle it', async () => {
    const user = userEvent.setup();
    const onCheckedChange = vi.fn();
    render(<Checkbox label="All business lines" onCheckedChange={onCheckedChange} />);
    const box = screen.getByRole('checkbox', { name: 'All business lines' });
    expect(box).not.toBeChecked();
    await user.click(screen.getByText('All business lines'));
    expect(box).toBeChecked();
    box.focus();
    await user.keyboard(' ');
    expect(box).not.toBeChecked();
    expect(onCheckedChange.mock.calls).toEqual([[true], [false]]);
  });

  it('shows a mixed state', () => {
    function Mixed() {
      const [checked, setChecked] = useState<CheckedState>('indeterminate');
      return <Checkbox label="Some" checked={checked} onCheckedChange={setChecked} id="some" />;
    }
    render(<Mixed />);
    const box = screen.getByRole('checkbox', { name: 'Some' });
    expect(box).toHaveAttribute('aria-checked', 'mixed');
    expect(box).toHaveAttribute('id', 'some');
    expect(box.querySelector('svg')).toHaveClass('lucide-minus');
  });

  it('shows a dash, not a check, for an uncontrolled mixed state, and a check once ticked', async () => {
    const user = userEvent.setup();
    render(<Checkbox label="Some" defaultChecked="indeterminate" />);
    const box = screen.getByRole('checkbox', { name: 'Some' });
    expect(box).toHaveAttribute('aria-checked', 'mixed');
    expect(box.querySelector('svg')).toHaveClass('lucide-minus');
    await user.click(box);
    expect(box).toBeChecked();
    expect(box.querySelector('svg')).toHaveClass('lucide-check');
  });

  it('does not change while disabled', async () => {
    const user = userEvent.setup();
    render(<Checkbox label="Locked" disabled defaultChecked />);
    const box = screen.getByRole('checkbox', { name: 'Locked' });
    await user.click(box);
    expect(box).toBeChecked();
    expect(box).toBeDisabled();
  });
});

describe('Switch', () => {
  it('is a switch named by its label; Space, Enter and a click toggle it', async () => {
    const user = userEvent.setup();
    const onCheckedChange = vi.fn();
    render(<Switch label="Email me" onCheckedChange={onCheckedChange} />);
    const toggle = screen.getByRole('switch', { name: 'Email me' });
    expect(toggle).not.toBeChecked();
    await user.click(toggle);
    expect(toggle).toBeChecked();
    await user.keyboard(' ');
    await user.keyboard('{Enter}');
    expect(onCheckedChange.mock.calls).toEqual([[true], [false], [true]]);
  });

  it('does not change while disabled', async () => {
    const user = userEvent.setup();
    render(<Switch label="Locked" disabled id="locked" />);
    const toggle = screen.getByRole('switch', { name: 'Locked' });
    await user.click(screen.getByText('Locked'));
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAttribute('id', 'locked');
  });
});

describe('RadioGroup', () => {
  const options = [
    { value: 'all', label: 'All lines' },
    { value: 'some', label: 'Chosen lines' },
    { value: 'none', label: 'No lines', disabled: true },
  ];

  it('is a radio group named by its label; arrows move and choose, skipping disabled options', async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    render(
      <RadioGroup
        label="Access"
        options={options}
        defaultValue="all"
        onValueChange={onValueChange}
        name="access"
      />,
    );
    const group = screen.getByRole('radiogroup', { name: 'Access' });
    expect(group).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'All lines' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'No lines' })).toBeDisabled();

    await user.tab();
    expect(screen.getByRole('radio', { name: 'All lines' })).toHaveFocus();
    // Radix moves the focus on the next tick and chooses on focus while the arrow is held, as a
    // person's key is: so the key is held until the choice is made.
    await user.keyboard('{ArrowDown>}');
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Chosen lines' })).toBeChecked();
    });
    await user.keyboard('{/ArrowDown}{ArrowDown>}');
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'All lines' })).toBeChecked();
    });
    await user.keyboard('{/ArrowDown}');
    expect(onValueChange.mock.calls).toEqual([['some'], ['all']]);
  });

  it('lays its options out in a row when asked, and can be disabled as a whole', () => {
    render(<RadioGroup label="Size" options={options} orientation="horizontal" disabled />);
    expect(screen.getByRole('radiogroup', { name: 'Size' })).toHaveAttribute(
      'aria-orientation',
      'horizontal',
    );
    for (const radio of screen.getAllByRole('radio')) expect(radio).toBeDisabled();
  });
});

describe('Badge, Kbd, Card', () => {
  it.each(['neutral', 'accent', 'success', 'warning', 'danger'] as const)(
    'a %s badge says its text',
    (tone) => {
      render(<Badge tone={tone}>Owner</Badge>);
      expect(screen.getByText('Owner')).toBeInTheDocument();
    },
  );

  it('shows a key as a kbd element', () => {
    render(<Kbd>K</Kbd>);
    expect(screen.getByText('K').tagName).toBe('KBD');
  });

  it('wraps its content and passes attributes on', () => {
    render(
      <>
        <Card aria-label="Profile" role="region">
          Hello
        </Card>
        <Card padded={false}>Table</Card>
      </>,
    );
    expect(screen.getByRole('region', { name: 'Profile' })).toHaveTextContent('Hello');
    expect(screen.getByText('Table')).toBeInTheDocument();
  });
});

describe('Spinner', () => {
  it('is a status saying it is loading, in the language', () => {
    renderUi(<Spinner />);
    expect(screen.getByRole('status')).toHaveTextContent('Loading…');
  });

  it('says what is loading when told', () => {
    renderUi(<Spinner label="Loading deals" size={24} />, 'fr');
    expect(screen.getByRole('status')).toHaveTextContent('Loading deals');
  });

  it('as a glyph alone, is hidden from screen readers', () => {
    const { container } = render(<SpinnerGlyph />);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(container.firstElementChild).toHaveAttribute('aria-hidden', 'true');
  });
});
