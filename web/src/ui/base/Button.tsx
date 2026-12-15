import type { ComponentPropsWithRef, MouseEvent, ReactNode } from 'react';

import styles from './Button.module.css';
import { cx } from './cx';
import { SpinnerGlyph } from './Spinner';

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
export type ButtonSize = 'sm' | 'md';

export type ButtonProps = ComponentPropsWithRef<'button'> & {
  /** primary: the one main action; secondary (default): the others; ghost: quiet; danger: destroys. */
  variant?: ButtonVariant;
  size?: ButtonSize;
  /**
   * Busy: a spinner over the label, which keeps the button's width; aria-busy, and clicks do nothing.
   * The button stays focusable (a disabled button would drop the focus).
   */
  loading?: boolean;
  /** An icon before the label. */
  icon?: ReactNode;
  fullWidth?: boolean;
};

/**
 * Button's look as a class name, for an element that is not a button but acts like one: a link that
 * reads as an action (`<Link className={buttonClass({ variant: 'primary' })}>`). Button uses it too,
 * so the two never drift apart.
 */
export function buttonClass({
  variant = 'secondary',
  size = 'md',
  fullWidth = false,
}: { variant?: ButtonVariant; size?: ButtonSize; fullWidth?: boolean } = {}): string {
  return cx(
    styles['button'],
    styles[variant],
    size === 'sm' && styles['sm'],
    fullWidth && styles['fullWidth'],
  );
}

/** A button, in one of four variants. `type` is "button" unless given ("submit" for forms). */
export function Button({
  variant = 'secondary',
  size = 'md',
  loading = false,
  icon,
  fullWidth = false,
  className,
  children,
  onClick,
  type = 'button',
  ...props
}: ButtonProps) {
  const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
    if (loading) {
      // A busy button neither submits its form again nor runs its action twice.
      event.preventDefault();
      return;
    }
    onClick?.(event);
  };
  return (
    <button
      {...props}
      type={type}
      className={cx(buttonClass({ variant, size, fullWidth }), loading && styles['loading'], className)}
      aria-busy={loading || undefined}
      aria-disabled={loading ? true : props['aria-disabled']}
      onClick={handleClick}
    >
      <span className={styles['content']}>
        {icon}
        {children}
      </span>
      {loading ? <SpinnerGlyph className={styles['spinner']} /> : null}
    </button>
  );
}

export type IconButtonProps = Omit<ButtonProps, 'icon' | 'children' | 'fullWidth' | 'aria-label'> & {
  /** What the button does, for screen readers (and later the tooltip): required. */
  label: string;
  /** The icon, from ./Icon. */
  icon: ReactNode;
};

/** A square button showing only an icon; its label names it for screen readers. */
export function IconButton({ label, icon, variant = 'ghost', className, ...props }: IconButtonProps) {
  return (
    <Button variant={variant} aria-label={label} className={cx(styles['icon'], className)} {...props}>
      {icon}
    </Button>
  );
}
