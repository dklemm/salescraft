import styles from './Avatar.module.css';
import { cx } from './cx';
import { User } from './Icon';
import { initials } from './initials';

export type AvatarSize = 'sm' | 'md' | 'lg';

const iconSize: Record<AvatarSize, number> = { sm: 12, md: 16, lg: 22 };

interface AvatarProps {
  /** The person's display name: its initials are shown, and it names the avatar. */
  name: string;
  size?: AvatarSize;
  /**
   * Hidden from screen readers, where the name is written beside it (a list row) and would otherwise
   * be read twice. Without it the avatar is an image named by the name.
   */
  decorative?: boolean;
  className?: string | undefined;
}

/** A person's initials in a circle; a person icon when the name has none. */
export function Avatar({ name, size = 'md', decorative = false, className }: AvatarProps) {
  const text = initials(name);
  // A blank name names nothing: then the avatar is decoration too.
  const hidden = decorative || name.trim() === '';
  const a11y = hidden ? { 'aria-hidden': true } : { role: 'img', 'aria-label': name };
  return (
    <span className={cx(styles['avatar'], styles[size], className)} {...a11y}>
      {text === '' ? <User size={iconSize[size]} /> : <span aria-hidden="true">{text}</span>}
    </span>
  );
}
