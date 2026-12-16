// How the timeline names things: who did something, when, and the refusals of the
// note and activity commands (docs/SPEC.md §3.7).
import { createContext, useContext } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { formatDateTime, formatDay } from '../../i18n/format';
import type { Locale } from '../../i18n/locales';
import type { Messages } from '../../ui/messages';
import { displayName } from '../../ui/people';

/**
 * The agents' names by id, where the reader may read them (the timeline provides them for owners and
 * admins); empty elsewhere, where an agent is named as one.
 */
export const AgentNames = createContext<ReadonlyMap<string, string>>(new Map());

interface ActorRef {
  kind: Schemas['Actor']['kind'];
  id?: string;
  name?: string;
}

/** An actor's own name where the reader may know it: a member's, or an agent's (AgentNames); else none. */
function useKnownName(): (actor: ActorRef) => string | undefined {
  const members = useMembers();
  const agents = useContext(AgentNames);
  return (actor) => {
    if (actor.kind === 'agent') {
      const name = actor.id === undefined ? undefined : agents.get(actor.id);
      return name === '' ? undefined : name;
    }
    if (actor.kind !== 'user') return undefined;
    if (actor.name !== undefined && actor.name !== '') return actor.name;
    const member = members.data?.find((m) => m.userId === actor.id);
    return member === undefined ? undefined : displayName(member);
  };
}

/**
 * Who did something, as a sentence names them: a member by name, an agent by its name where the reader
 * may read it (else as an agent), an integration, or the CRM itself.
 */
export function useActorName(): (actor: ActorRef) => string {
  const { t } = useTranslation('common');
  const known = useKnownName();
  return (actor) => known(actor) ?? t(`timeline.actor.${actor.kind === 'user' ? 'someone' : actor.kind}`);
}

/** Who did something, as "by …" names them ("By Triage", "By an agent"), in the reader's language. */
export function useActorBy(): (actor: ActorRef) => string {
  const { t } = useTranslation('common');
  const known = useKnownName();
  return (actor) => known(actor) ?? t(`timeline.audit.who.${actor.kind === 'user' ? 'someone' : actor.kind}`);
}

/**
 * The person who approved an agent's proposal, by name; one no longer listed as "a former member". While
 * the member list is still loading, or could not be read, it is not known who that is: undefined, and the
 * approver is left unnamed rather than called a former member.
 */
export function useApproverName(): (userId: string) => string | undefined {
  const { t } = useTranslation('common');
  const members = useMembers();
  return (userId) => {
    if (members.data === undefined) return undefined;
    const member = members.data.find((m) => m.userId === userId);
    return member === undefined ? t('timeline.approval.someone') : displayName(member);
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
