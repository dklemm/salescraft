// Activity types by name, for every screen that shows them (docs/SPEC.md R-3.7.1): the five built in
// are code, not rows, named by the web app in the reader's language; the workspace's own by label.
import { useTranslation } from 'react-i18next';

import { useAllActivityTypes } from '../../api/catalogue';

/** The five built-in activity types (R-3.7.1). */
export const BUILT_IN_TYPES = ['call', 'meeting', 'email', 'task', 'deadline'] as const;

export const isBuiltInType = (key: string): key is (typeof BUILT_IN_TYPES)[number] =>
  (BUILT_IN_TYPES as readonly string[]).includes(key);

/** An activity type's name: a built-in one's in the reader's language, the workspace's own by label. */
export function useTypeName(): (key: string) => string {
  const { t } = useTranslation('common');
  const types = useAllActivityTypes();
  return (key) =>
    isBuiltInType(key) ? t(`timeline.types.${key}`) : (types.data?.find((x) => x.key === key)?.label ?? key);
}
