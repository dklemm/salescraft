// The lists' names for member statuses and channels in the reader's language, the badge tone of a status,
// and the refusals of the list and touch commands (docs/SPEC.md R-3.11.1 to R-3.11.4) as messages.
import { useTranslation } from 'react-i18next';

import type { BadgeTone } from '../../ui/base';
import type { Messages } from '../../ui/messages';
import type { Channel, MemberStatus } from './api';
import registeredTypes from './registeredTypes.json';

/** A status's badge tone: replied and converted are good news, excluded is set aside. */
export const memberTone: Record<MemberStatus, BadgeTone> = {
  to_contact: 'accent',
  contacted: 'neutral',
  replied: 'success',
  converted: 'success',
  excluded: 'warning',
};

/** An activity type the server registers for a channel's touches: its key and its label. */
export interface RegisteredType {
  key: string;
  label: string;
}

/**
 * The activity types the server registers for a channel's touches (R-3.11.4), with the labels it gives
 * them: fixed, in no language, so a clash is named as the server names it. The server's tests pin this
 * file to its own table (server/internal/prospect RegisteredTypes).
 */
export const REGISTERED_TYPES: Partial<Record<Channel, RegisteredType>> = registeredTypes;

export function useListLabels() {
  const { t } = useTranslation('lists');
  return {
    status: (status: MemberStatus) => t(`status.${status}`),
    channel: (channel: Channel) => t(`channel.${channel}`),
  };
}

/** The refusals of the list and touch commands the screens can meet, by code. */
export function useListErrors(): Messages {
  const { t } = useTranslation('lists');
  return {
    invalid_input: t('common:errors.invalidInput'),
    prospect_list_not_found: t('errors.listGone'),
    prospect_list_name_taken: t('errors.nameTaken'),
    prospect_list_archived: t('errors.archived'),
    prospect_list_member_not_found: t('errors.notMember'),
    prospect_list_other_line: t('errors.otherLine'),
    prospect_list_channel_mismatch: t('errors.channelChanged'),
    business_line_archived: t('errors.lineArchived'),
    business_line_not_found: t('errors.lineGone'),
    person_not_found: t('errors.contactGone'),
    organisation_not_found: t('errors.contactGone'),
    person_deleted: t('errors.contactDeleted'),
    organisation_deleted: t('errors.contactDeleted'),
    excluded_reason_required: t('bulk.reasonRequired'),
    version_conflict: t('errors.conflict'),
  };
}
