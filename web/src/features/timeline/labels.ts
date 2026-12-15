// How the timeline names things: who did something, when, and the refusals of the
// note and activity commands (docs/SPEC.md §3.7).
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { formatDateTime, formatDay } from '../../i18n/format';
import type { Locale } from '../../i18n/locales';
import type { Messages } from '../../ui/messages';
import { displayName } from '../../ui/people';

/** Who did something, as a sentence names them: a member by name, an agent, an integration, or the CRM itself. */
export function useActorName(): (actor: {
  kind: Schemas['Actor']['kind'];
  id?: string;
  name?: string;
}) => string {
  const { t } = useTranslation('common');
  const members = useMembers();
  return (actor) => {
    if (actor.kind === 'agent') return t('timeline.actor.agent');
    if (actor.kind === 'system') return t('timeline.actor.system');
    if (actor.kind === 'integration') return t('timeline.actor.integration');
    if (actor.name !== undefined && actor.name !== '') return actor.name;
    const member = members.data?.find((m) => m.userId === actor.id);
    return member === undefined ? t('timeline.actor.someone') : displayName(member);
  };
}

/** When an activity is due: its day, or its day and time on the reader's clock. */
export function formatDue(locale: Locale, a: { dueDate?: string; dueAt?: string }): string {
  if (a.dueAt !== undefined) return formatDateTime(locale, a.dueAt);
  if (a.dueDate === undefined) return '';
  return formatDay(locale, a.dueDate);
}

/** The refusals of the note and activity commands, for a person. */
export function useTimelineErrors(): Messages {
  const { t } = useTranslation('common');
  return {
    invalid_input: t('errors.invalidInput'),
    activity_not_found: t('timeline.errors.gone'),
    note_not_found: t('timeline.errors.gone'),
    activity_deleted: t('timeline.errors.gone'),
    note_deleted: t('timeline.errors.gone'),
    activity_type_archived: t('timeline.errors.typeArchived'),
    activity_type_not_found: t('timeline.errors.typeArchived'),
    person_deleted: t('timeline.errors.recordDeleted'),
    organisation_deleted: t('timeline.errors.recordDeleted'),
    deal_deleted: t('timeline.errors.recordDeleted'),
    business_line_archived: t('timeline.errors.lineArchived'),
    owner_not_member: t('timeline.errors.assignee'),
    owner_no_line_access: t('timeline.errors.assignee'),
  };
}
