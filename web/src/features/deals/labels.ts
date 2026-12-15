// The deal screens' names for statuses and roles in the reader's language, and the refusals of the deal
// commands (docs/SPEC.md R-3.6.1 to R-3.6.7) as messages.
import { useTranslation } from 'react-i18next';

import type { BadgeTone } from '../../ui/base';
import type { Messages } from '../../ui/messages';
import type { DealStatus, Role } from './api';

/** A status's badge tone: won is good news, lost bad, open neither. */
export const statusTone: Record<DealStatus, BadgeTone> = {
  open: 'neutral',
  won: 'success',
  lost: 'danger',
};

export function useDealLabels() {
  const { t } = useTranslation('deals');
  return {
    status: (status: DealStatus) => t(`status.${status}`),
    role: (role: Role) => t(`common:timeline.values.role.${role}`),
  };
}

/** The refusals of the deal commands. */
export function useDealErrors(): Messages {
  const { t } = useTranslation('deals');
  return {
    invalid_input: t('common:errors.invalidInput'),
    deal_not_found: t('errors.gone'),
    stage_not_found: t('errors.stageGone'),
    pipeline_not_found: t('errors.stageGone'),
    deal_deleted: t('errors.deleted'),
    deal_closed: t('errors.closed'),
    version_conflict: t('errors.conflict'),
    pipeline_motion_mismatch: t('errors.motionMismatch'),
    pipeline_archived: t('errors.pipelineArchived'),
    business_line_archived: t('errors.lineArchived'),
    lost_reason_not_found: t('errors.reasonGone'),
    lost_reason_archived: t('errors.reasonGone'),
    owner_not_member: t('errors.owner'),
    owner_no_line_access: t('errors.owner'),
    unknown_currency: t('errors.currency'),
    amount_out_of_range: t('errors.amount'),
    person_not_found: t('errors.recordGone'),
    person_deleted: t('errors.recordGone'),
    organisation_not_found: t('errors.recordGone'),
    organisation_deleted: t('errors.recordGone'),
    product_not_found: t('errors.productGone'),
    product_archived: t('errors.productGone'),
  };
}
