import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { setNonce } from 'get-nonce';
import { useState } from 'react';

import { FormField } from './FormField';
import { Select, type SelectOption } from './Select';

const roles: SelectOption[] = [
  { value: 'owner', label: 'Owner', disabled: true },
  { value: 'admin', label: 'Admin' },
  { value: 'member', label: 'Member' },
];

function Controlled({ onChange }: { onChange: (v: string) => void }) {
  const [value, setValue] = useState('');
  return (
    <FormField label="Role" hint="What they may do." error={value === '' ? 'Choose a role.' : undefined}>
      <Select
        options={roles}
        value={value}
        placeholder="Choose…"
        onValueChange={(v) => {
          setValue(v);
          onChange(v);
        }}
      />
    </FormField>
  );
}

describe('Select', () => {
  it('is a combobox labelled, described and validated by its field, showing the placeholder', () => {
    render(<Controlled onChange={vi.fn()} />);
    const trigger = screen.getByRole('combobox', { name: 'Role' });
    expect(trigger).toHaveTextContent('Choose…');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(trigger).toHaveAttribute('aria-invalid', 'true');
    expect(trigger).toHaveAccessibleDescription('What they may do. Choose a role.');
  });

  it('opens from the keyboard, skips disabled options, chooses with Enter and returns focus', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Controlled onChange={onChange} />);
    const trigger = screen.getByRole('combobox', { name: 'Role' });
    trigger.focus();
    await user.keyboard('{Enter}');

    const listbox = await screen.findByRole('listbox');
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    const options = screen.getAllByRole('option');
    expect(options.map((o) => o.textContent)).toEqual(['Owner', 'Admin', 'Member']);
    expect(screen.getByRole('option', { name: 'Owner' })).toHaveAttribute('aria-disabled', 'true');
    expect(listbox).toBeInTheDocument();

    await waitFor(() => {
      expect(screen.getByRole('option', { name: 'Admin' })).toHaveFocus();
    });
    await user.keyboard('{ArrowDown}{Enter}');
    expect(onChange).toHaveBeenCalledWith('member');
    await waitFor(() => {
      expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
    });
    expect(trigger).toHaveTextContent('Member');
    expect(trigger).toHaveFocus();
    expect(trigger).not.toHaveAttribute('aria-invalid');
  });

  it('closes on Esc without choosing', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Controlled onChange={onChange} />);
    const trigger = screen.getByRole('combobox', { name: 'Role' });
    trigger.focus();
    await user.keyboard('{ArrowDown}');
    await screen.findByRole('listbox');
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
    });
    expect(onChange).not.toHaveBeenCalled();
    expect(trigger).toHaveTextContent('Choose…');
    expect(trigger).toHaveFocus();
  });

  it('carries its value in a form under its name', () => {
    render(
      <form aria-label="Invite">
        <Select aria-label="Role" name="role" options={roles} defaultValue="admin" />
      </form>,
    );
    expect(screen.getByRole('combobox', { name: 'Role' })).toHaveTextContent('Admin');
    const data = new FormData(screen.getByRole<HTMLFormElement>('form', { name: 'Invite' }));
    expect(data.get('role')).toBe('admin');
  });

  it('does not open while disabled', async () => {
    const user = userEvent.setup();
    render(<Select aria-label="Role" options={roles} disabled />);
    const trigger = screen.getByRole('combobox', { name: 'Role' });
    expect(trigger).toBeDisabled();
    await user.click(trigger);
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  });

  it('can be opened and closed by its owner', async () => {
    const onOpenChange = vi.fn();
    const { rerender } = render(
      <Select aria-label="Role" options={roles} open onOpenChange={onOpenChange} />,
    );
    expect(await screen.findByRole('listbox')).toBeInTheDocument();
    rerender(<Select aria-label="Role" options={roles} open={false} onOpenChange={onOpenChange} />);
    await waitFor(() => {
      expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
    });
  });

  // The viewport hides its scrollbar with a <style> element of its own; the page's CSP allows it only
  // with the nonce app/csp.ts hands to get-nonce (docs/SPEC.md R-4.2.3).
  it('gives its viewport style element the page’s CSP nonce', async () => {
    setNonce('select_nonce_0123456789');
    onTestFinished(() => {
      setNonce('');
    });
    render(<Select aria-label="Role" options={roles} open onOpenChange={vi.fn()} />);
    const listbox = await screen.findByRole('listbox');
    const style = listbox.parentElement?.querySelector('style');
    expect(style).not.toBeNull();
    expect(style?.nonce).toBe('select_nonce_0123456789');
  });

  it('leaves the nonce off when the page has none', async () => {
    render(<Select aria-label="Role" options={roles} open onOpenChange={vi.fn()} />);
    const listbox = await screen.findByRole('listbox');
    expect(listbox.parentElement?.querySelector('style')?.hasAttribute('nonce')).toBe(false);
  });
});
