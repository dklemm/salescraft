// The inbox's names for statuses, sources and disqualification reasons in the reader's language, and the
// refusals of the lead commands (docs/SPEC.md R-3.5.1 to R-3.5.5) as messages.
import { useTranslation } from 'react-i18next';

import type { BadgeTone } from '../../ui/base';
import type { Messages } from '../../ui/messages';
import { useDealErrors } from '../deals/labels';
import type { DisqualifyReason, LeadSource, LeadStatus, Tab } from './api';

/** A status's badge tone: qualified and converted are good news, disqualified is not. */
export const statusTone: Record<LeadStatus, BadgeTone> = {
  new: 'accent',
  qualified: 'success',
  disqualified: 'neutral',
  converted: 'success',
};

export function useLeadLabels() {
  const { t } = useTranslation('leads');
  return {
    status: (status: LeadStatus) => t(`status.${status}`),
    tab: (tab: Tab) => t(`tabs.${tab}`),
    source: (source: LeadSource) => t(`source.${source}`),
    reason: (reason: DisqualifyReason) => t(`reason.${reason}`),
  };
}

/** The refusals of the lead commands; a conversion's also those of deal creation (R-3.5.4). */
export function useLeadErrors(): Messages {
  const { t } = useTranslation('leads');
  const deal = useDealErrors();
  return {
    ...deal,
    invalid_input: t('common:errors.invalidInput'),
    lead_not_found: t('errors.gone'),
    lead_deleted: t('errors.deleted'),
    lead_status_conflict: t('errors.status'),
    version_conflict: t('errors.conflict'),
    lead_pipeline_other_line: t('errors.pipeline'),
    lead_no_pipeline: t('errors.noPipeline'),
    pipeline_archived: t('errors.pipeline'),
    lead_exists: t('errors.exists'),
  };
}
