import type { Me } from '../api/client';

/** How a person is named on screen: their name, or their email when they gave none. */
export function displayName({ name, email }: { name: string; email: string }): string {
  return name === '' ? email : name;
}

/**
 * Whether the person may change the workspace's settings and its members: owners and admins (docs/SPEC.md
 * §2, the `settings` permission). The one place the UI decides it; the commands refuse anyone else.
 */
export const mayConfigure = (me: Pick<Me, 'role'>): boolean => me.role === 'owner' || me.role === 'admin';
