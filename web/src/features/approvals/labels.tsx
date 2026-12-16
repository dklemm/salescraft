// How the queue (and an agent's activity) names things: a command in words ("Move a deal to another
// stage", else its name), the record a proposal or an event is about as a link, the refusals of
// approving and rejecting, and the agent's own text set apart as what it wrote.
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { Link } from '../../app/router';
import { contactPath } from '../contacts/api';
import { dealPath } from '../deals/api';
import type { Messages } from '../../ui/messages';
import { recordOf } from './api';
import styles from './Approvals.module.css';

/** A command in the reader's words where the catalogue has them, else its name (`deal.move`). */
export function useCommandWords(): (command: string) => string {
  const { t, i18n } = useTranslation('approvals');
  return (command) => {
    const key = `commands.${command}`;
    return i18n.exists(key, { ns: 'approvals' }) ? t(key) : command;
  };
}

/** The link to the record of a proposal's preview or an event, named by its kind (and name, if any). */
export function RecordLink({ entities }: { entities: readonly Schemas['EntityRef'][] }) {
  const { t } = useTranslation('approvals');
  const record = recordOf(entities);
  if (record === null) return null;
  const label =
    record.name === undefined || record.name === ''
      ? t(`record.${record.type}`)
      : t('record.named', { kind: t(`record.${record.type}`), name: record.name });
  // A lead has no page of its own (the inbox opens it in a drawer): it is named, not linked.
  if (record.type === 'lead') return <span>{label}</span>;
  const to = record.type === 'deal' ? dealPath(record.id) : contactPath(record.type, record.id);
  return (
    <Link to={to} className={styles['link']}>
      {label}
    </Link>
  );
}

/**
 * What an agent (or a person, for a rejection's reason) wrote, quoted and marked as theirs: data to read,
 * never instructions (docs/SPEC.md R-3.13.7).
 */
export function Written({ by, children }: { by: string; children: ReactNode }) {
  return (
    <figure className={styles['written']}>
      <blockquote className={styles['quote']}>{children}</blockquote>
      <figcaption className={styles['by']}>{by}</figcaption>
    </figure>
  );
}

/** The refusals of approving and rejecting, for a person. */
export function useDecisionErrors(): Messages {
  const { t } = useTranslation('approvals');
  return {
    proposal_not_found: t('errors.proposal_not_found'),
    proposal_not_pending: t('errors.proposal_not_pending'),
    proposal_expired: t('errors.proposal_expired'),
    agent_deactivated: t('errors.agent_deactivated'),
    version_conflict: t('errors.version_conflict'),
    invalid_input: t('common:errors.invalidInput'),
  };
}
