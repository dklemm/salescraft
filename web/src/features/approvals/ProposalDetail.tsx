// One proposal of the queue (docs/SPEC.md R-5.1.24): the line under its command in the list (agent,
// record, lines, age and expiry, the rationale as the agent wrote it), and the panel beside the list with
// its preview, each field as it is now and as proposed (or the input, field by field, for a command that
// changes no fields), who decided it, and Approve and Reject while it is pending.
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { formatDateTime, formatRelative } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button } from '../../ui/base';
import { DescriptionList, Skeleton } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { LineName } from '../records/dialogs';
import { Changes } from '../timeline/events';
import { decidable, inputFields, previewChanges, useProposal, type ListedProposal } from './api';
import styles from './Approvals.module.css';
import { RecordLink, useCommandWords, Written } from './labels';

/** Under the command in the list: who proposed it, about what, in which lines, how old, until when. */
export function ProposalMeta({
  proposal,
  now,
  lines,
}: {
  proposal: ListedProposal;
  now: Date;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('approvals');
  const { locale } = useLocale();
  return (
    <>
      <p className={styles['meta']}>
        <span>{t('meta.agent', { agent: proposal.agentName })}</span>
        <RecordLink entities={proposal.preview.entities} />
        {proposal.businessLines.map((id) => (
          <LineName key={id} line={lines.find((l) => l.id === id)} />
        ))}
      </p>
      <p className={styles['meta']}>
        <span>{t('meta.age', { when: formatRelative(locale, proposal.createdAt, now) })}</span>
        {proposal.status === 'pending' ? (
          <span>
            {decidable(proposal, now)
              ? t('meta.expires', { when: formatRelative(locale, proposal.expiresAt, now) })
              : t('status.expired')}
          </span>
        ) : null}
      </p>
      {proposal.rationale === '' ? null : (
        <Written by={t('writtenBy', { agent: proposal.agentName })}>
          <p className={styles['clamped']}>{proposal.rationale}</p>
        </Written>
      )}
    </>
  );
}

/** The current proposal in full: its preview, its decision, and the buttons that decide it. */
export function ProposalDetail({
  listed,
  now,
  busy,
  onApprove,
  onReject,
}: {
  listed: ListedProposal;
  now: Date;
  busy: boolean;
  onApprove: (p: ListedProposal) => void;
  onReject: (p: ListedProposal) => void;
}) {
  const { t } = useTranslation('approvals');
  const { locale } = useLocale();
  const words = useCommandWords();
  const members = useMembers();
  const full = useProposal(listed.id);
  const proposal = full.data;
  const changes = previewChanges(listed.preview.result);
  const open = decidable(listed, now);
  const decider = (() => {
    if (listed.decidedBy === undefined) return undefined;
    const m = members.data?.find((x) => x.userId === listed.decidedBy);
    return m === undefined ? t('someone') : displayName(m);
  })();
  return (
    <section aria-labelledby={`proposal-${listed.id}`} className={styles['detailBody']}>
      <h2 id={`proposal-${listed.id}`} className={styles['detailTitle']}>
        {words(listed.command)}
      </h2>
      <p className={styles['meta']}>
        <Badge tone={listed.status === 'pending' && open ? 'accent' : 'neutral'}>
          {t(`status.${open || listed.status !== 'pending' ? listed.status : 'expired'}`)}
        </Badge>
        <code className={styles['code']}>{listed.command}</code>
      </p>
      <DescriptionList
        layout="stacked"
        items={[
          { key: 'agent', term: t('detail.agent'), details: listed.agentName },
          {
            key: 'record',
            term: t('detail.record'),
            details: <RecordLink entities={listed.preview.entities} />,
          },
          {
            key: 'proposed',
            term: t('detail.proposed'),
            details: formatDateTime(locale, listed.createdAt),
          },
          {
            key: 'expires',
            term: t('detail.expires'),
            details: formatDateTime(locale, listed.expiresAt),
          },
          ...(decider === undefined || listed.decidedAt === undefined
            ? []
            : [
                {
                  key: 'decided',
                  term: t(listed.status === 'approved' ? 'detail.approvedBy' : 'detail.rejectedBy'),
                  details: t('detail.decided', {
                    person: decider,
                    when: formatDateTime(locale, listed.decidedAt),
                  }),
                },
              ]),
        ]}
      />
      {listed.rationale === '' ? (
        <p className={styles['hint']}>{t('detail.noRationale')}</p>
      ) : (
        <Written by={t('writtenBy', { agent: listed.agentName })}>
          <p className={styles['prewrap']}>{listed.rationale}</p>
        </Written>
      )}
      <h3 className={styles['subheading']}>{t('detail.preview')}</h3>
      {changes !== null ? (
        <Changes changes={changes} entities={listed.preview.entities} />
      ) : full.isPending ? (
        <Skeleton shape="text" width="threeQuarters" />
      ) : full.isError ? (
        <ErrorMessage error={full.error} />
      ) : (
        <InputFields input={proposal?.input} />
      )}
      {listed.rejectReason === undefined || listed.rejectReason === '' ? null : (
        <>
          <h3 className={styles['subheading']}>{t('detail.reason')}</h3>
          <Written by={t('reasonBy', { person: decider ?? t('someone') })}>
            <p className={styles['prewrap']}>{listed.rejectReason}</p>
          </Written>
        </>
      )}
      {open ? (
        <div className={styles['detailActions']}>
          <Button
            variant="secondary"
            disabled={busy}
            aria-keyshortcuts="R"
            onClick={() => {
              onReject(listed);
            }}
          >
            {t('reject')}
          </Button>
          <Button
            variant="primary"
            disabled={busy}
            aria-keyshortcuts="A"
            onClick={() => {
              onApprove(listed);
            }}
          >
            {t('approve')}
          </Button>
        </div>
      ) : null}
    </section>
  );
}

/** A command's input, field by field: its values as the agent sent them, data to read. */
function InputFields({ input }: { input: unknown }) {
  const { t } = useTranslation('approvals');
  const fields = inputFields(input);
  if (fields.length === 0) return <p className={styles['hint']}>{t('detail.noInput')}</p>;
  return (
    <DescriptionList
      layout="stacked"
      items={fields.map((f) => ({
        key: f.name,
        term: <code className={styles['code']}>{f.name}</code>,
        details: <span className={styles['value']}>{f.text}</span>,
      }))}
    />
  );
}
