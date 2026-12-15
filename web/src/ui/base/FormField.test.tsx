import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { FormField } from './FormField';
import { renderUi } from './testing';
import { PasswordInput, Textarea, TextInput } from './TextInput';

describe('FormField', () => {
  it('labels its control', async () => {
    const user = userEvent.setup();
    render(
      <FormField label="Email">
        <TextInput type="email" />
      </FormField>,
    );
    const input = screen.getByRole('textbox', { name: 'Email' });
    expect(input).toHaveAttribute('type', 'email');
    expect(input).not.toHaveAttribute('aria-describedby');
    expect(input).not.toHaveAttribute('aria-invalid');
    await user.click(screen.getByText('Email'));
    expect(input).toHaveFocus();
  });

  it('describes the control by its hint', () => {
    render(
      <FormField label="Name" hint="As your colleagues know you.">
        <TextInput />
      </FormField>,
    );
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveAccessibleDescription(
      'As your colleagues know you.',
    );
  });

  it('marks the control invalid and describes it by the hint and the error', () => {
    render(
      <FormField label="Name" hint="As your colleagues know you." error="Enter a name.">
        <TextInput aria-describedby="extra" />
        <p id="extra">Extra.</p>
      </FormField>,
    );
    const input = screen.getByRole('textbox', { name: 'Name' });
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription('Extra. As your colleagues know you. Enter a name.');
  });

  it('gives the control its own id, so the label always names it', () => {
    render(
      <FormField label="Notes">
        <Textarea id="ignored" />
      </FormField>,
    );
    expect(screen.getByRole('textbox', { name: 'Notes' }).id).not.toBe('ignored');
  });

  it('leaves a control outside a field as the caller made it', () => {
    render(<TextInput aria-label="Search" type="search" aria-invalid="false" id="q" />);
    const input = screen.getByRole('searchbox', { name: 'Search' });
    expect(input).toHaveAttribute('id', 'q');
    expect(input).toHaveAttribute('aria-invalid', 'false');
  });

  it('wires a Textarea like an input', async () => {
    const user = userEvent.setup();
    render(
      <FormField label="Notes" error="Too long.">
        <Textarea />
      </FormField>,
    );
    const area = screen.getByRole('textbox', { name: 'Notes' });
    expect(area.tagName).toBe('TEXTAREA');
    expect(area).toHaveAttribute('aria-invalid', 'true');
    expect(area).toHaveAccessibleDescription('Too long.');
    await user.type(area, 'one{Enter}two');
    expect(area).toHaveValue('one\ntwo');
  });
});

describe('PasswordInput', () => {
  it('is labelled by its field and hidden until shown', async () => {
    const user = userEvent.setup();
    renderUi(
      <FormField label="Password" error="Too short.">
        <PasswordInput autoComplete="current-password" />
      </FormField>,
    );
    const input = screen.getByLabelText('Password');
    expect(input).toHaveAttribute('type', 'password');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription('Too short.');
    await user.type(input, 'secret');

    const toggle = screen.getByRole('button', { name: 'Show password', pressed: false });
    expect(toggle).toHaveAttribute('aria-controls', input.id);
    await user.click(toggle);
    expect(input).toHaveAttribute('type', 'text');
    expect(screen.getByRole('button', { name: 'Show password', pressed: true })).toBe(toggle);
    expect(input).toHaveValue('secret');

    toggle.focus();
    await user.keyboard(' ');
    expect(input).toHaveAttribute('type', 'password');
  });

  it("says it in the reader's language", () => {
    renderUi(<PasswordInput aria-label="Passwort" />, 'de-CH');
    expect(screen.getByRole('button', { name: 'Passwort anzeigen' })).toBeInTheDocument();
  });

  it('cannot be shown while disabled', () => {
    renderUi(<PasswordInput aria-label="Password" disabled />);
    expect(screen.getByRole('button', { name: 'Show password' })).toBeDisabled();
  });
});
