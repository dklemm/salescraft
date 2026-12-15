import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef } from 'react';

import { Button, buttonClass, IconButton } from './Button';
import { Check } from './Icon';
import buttonCss from './Button.module.css?raw';

describe('Button', () => {
  it.each(['primary', 'secondary', 'ghost', 'danger'] as const)(
    'is a button named by its label (%s)',
    (variant) => {
      render(<Button variant={variant}>Save</Button>);
      expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    },
  );

  it('runs its action on click, Enter and Space', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<Button onClick={onClick}>Save</Button>);
    await user.click(screen.getByRole('button', { name: 'Save' }));
    await user.tab();
    await user.tab({ shift: true });
    expect(screen.getByRole('button', { name: 'Save' })).toHaveFocus();
    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    expect(onClick).toHaveBeenCalledTimes(3);
  });

  it('does not submit its form unless it is a submit button', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn((e: { preventDefault: () => void }) => {
      e.preventDefault();
    });
    render(
      <form aria-label="f" onSubmit={onSubmit}>
        <Button>Other</Button>
        <Button type="submit" variant="primary">
          Send
        </Button>
      </form>,
    );
    await user.click(screen.getByRole('button', { name: 'Other' }));
    expect(onSubmit).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Send' }));
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it('while loading is busy, keeps its label and focus, and neither acts nor submits', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    const onSubmit = vi.fn((e: { preventDefault: () => void }) => {
      e.preventDefault();
    });
    render(
      <form aria-label="f" onSubmit={onSubmit}>
        <Button type="submit" loading onClick={onClick}>
          Send
        </Button>
      </form>,
    );
    // The label stays in the button (out of sight, so the width holds) and still names it.
    const button = screen.getByRole('button', { name: 'Send' });
    expect(button).toHaveAttribute('aria-busy', 'true');
    expect(button).toHaveAttribute('aria-disabled', 'true');
    expect(button).not.toBeDisabled();
    await user.click(button);
    button.focus();
    await user.keyboard('{Enter}');
    expect(button).toHaveFocus();
    expect(onClick).not.toHaveBeenCalled();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('hides the label while loading without taking it out of the accessible name', () => {
    // Browsers leave visibility:hidden and display:none text out of a button's name; jsdom does not
    // apply CSS, so the rule is pinned on the stylesheet itself.
    const rule = /\.loading \.content\s*\{([^}]*)\}/.exec(buttonCss)?.[1] ?? '';
    expect(rule).toMatch(/opacity:\s*0/);
    expect(rule.replace(/\/\*[\s\S]*?\*\//g, '')).not.toMatch(/visibility|display/);
  });

  // Found by web/e2e (the sidebar's search button): in a full-width button the content kept the width
  // of its text, so the Ctrl K keys after a shrinking label ran past the button's right edge. jsdom
  // does not lay out, so the rule is pinned on the stylesheet.
  it("lets a full-width button's content fill it and shrink, keeping its alignment", () => {
    const rule = (/\.fullWidth \.content\s*\{([^}]*)\}/.exec(buttonCss)?.[1] ?? '').replace(
      /\/\*[\s\S]*?\*\//g,
      '',
    );
    expect(rule).toMatch(/(^|;)\s*flex:\s*1\s*;/);
    expect(rule).toMatch(/min-width:\s*0\s*;/);
    expect(rule).toMatch(/justify-content:\s*inherit\s*;/);
    render(<Button fullWidth>Search</Button>);
    const content = screen.getByRole('button', { name: 'Search' }).firstElementChild;
    expect(content?.className).toMatch(/content/);
  });

  it('is not busy when not loading, and honours disabled', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(
      <Button disabled onClick={onClick}>
        Save
      </Button>,
    );
    const button = screen.getByRole('button', { name: 'Save' });
    expect(button).not.toHaveAttribute('aria-busy');
    expect(button).not.toHaveAttribute('aria-disabled');
    expect(button).toBeDisabled();
    await user.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it('shows an icon before the label without changing its name, and forwards its ref', () => {
    const ref = createRef<HTMLButtonElement>();
    render(
      <Button ref={ref} icon={<Check data-testid="icon" />} size="sm" fullWidth>
        Done
      </Button>,
    );
    expect(screen.getByRole('button', { name: 'Done' })).toBe(ref.current);
    expect(screen.getByTestId('icon')).toHaveAttribute('aria-hidden', 'true');
  });
});

describe('IconButton', () => {
  it('is named by its label, its icon hidden', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<IconButton label="Close" icon={<Check data-testid="icon" />} onClick={onClick} />);
    const button = screen.getByRole('button', { name: 'Close' });
    expect(screen.getByTestId('icon')).toHaveAttribute('aria-hidden', 'true');
    await user.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it('can be a toggle and be busy', () => {
    render(<IconButton label="Bold" icon={<Check />} aria-pressed loading />);
    const button = screen.getByRole('button', { name: 'Bold', pressed: true });
    expect(button).toHaveAttribute('aria-busy', 'true');
  });
});

describe('buttonClass', () => {
  it.each(['primary', 'secondary', 'ghost', 'danger'] as const)(
    'gives a link the same classes as a button (%s)',
    (variant) => {
      render(
        <>
          <Button variant={variant} size="sm">
            Save
          </Button>
          <a href="/x" className={buttonClass({ variant, size: 'sm' })}>
            Go
          </a>
        </>,
      );
      expect(screen.getByRole('link', { name: 'Go' }).className).toBe(
        screen.getByRole('button', { name: 'Save' }).className,
      );
    },
  );

  it('is the secondary, medium look by default', () => {
    expect(buttonClass()).toBe(buttonClass({ variant: 'secondary', size: 'md' }));
    expect(buttonClass()).not.toBe(buttonClass({ variant: 'primary' }));
  });
});
