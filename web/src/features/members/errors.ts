import { useTranslation } from 'react-i18next';

import type { Messages } from '../../ui/messages';

/** The refusals of the member and invite commands (§2, R-4.5.10 to R-4.5.12), for a person. */
export function useMemberErrors(): Messages {
  const { t } = useTranslation('members');
  return {
    last_owner: t('errors.lastOwner'),
    access_fixed_for_role: t('access.fixedForRole'),
    business_line_not_found: t('errors.lineNotFound'),
    business_line_forbidden: t('errors.lineNotFound'),
    invalid_input: t('common:errors.invalidInput'),
    membership_not_found: t('errors.memberGone'),
    invite_not_found: t('errors.inviteGone'),
    invite_accepted: t('errors.inviteGone'),
    invite_revoked: t('errors.inviteGone'),
  };
}
