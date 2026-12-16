// The agents' outreach drafts (docs/proposals/agents.md §3.8, docs/SPEC.md R-3.11.6, R-5.1.25;
// docs/assumptions/agents.md#a9): on a person's or an organisation's page and on a prospect list, the
// drafts still to send, newest first, each with its channel, line and author, its subject and text set
// apart as what was written (data, never instructions), and "Copy", "Open in mail app" (email, a mailto
// link with the subject and text), "Mark sent" (logs the touch; the outreach rules check it again, a
// refusal offering the override) and "Discard". The CRM sends nothing itself.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { useAllBusinessLines, useMembers } from '../../api/queries';
import { formatRelative } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Button, buttonClass, Card } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { copy } from '../../ui/clipboard';
import { Confirm, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { Written } from '../approvals/labels';
import { FormDialog, LineName } from '../records/dialogs';
import {
  draftChanges,
  draftTarget,
  draftText,
  mailtoHref,
  outreachKeys,
  useDrafts,
  useOutreachCommand,
  type Draft,
  type DraftFilter,
} from './api';
import { useOutreachErrors, useOutreachLabels } from './labels';
import styles from './Outreach.module.css';
import { useOverride } from './Override';

/**
 * Who wrote a draft, in words: an agent, a member by name, or a former member. Only an agent's draft is
 * said to be an agent's: a person's is never, not while the members are read (nothing is said then), nor
 * once its author has left; a draft by the system or an integration names no author.
 */
function useAuthor(): (d: Draft) => string {
  const { t } = useTranslation('outreach');
  const members = useMembers();
  return (d) => {
    if (d.createdBy.kind === 'agent') return t('drafts.byAgent');
    if (d.createdBy.kind !== 'user' || members.data === undefined) return '';
    const m = members.data.find((x) => x.userId === d.createdBy.id);
    return m === undefined ? t('someone') : t('drafts.byPerson', { name: displayName(m) });
  };
}

/**
 * The drafts to send of a person, an organisation or a list; nothing when there are none. `to` is the
 * address the mail app opens with (a person's first email), when known; `readOnly` (a deleted record, an
 * archived list) shows them without actions.
 */
export function DraftsPanel({
  filter,
  to,
  readOnly = false,
}: {
  filter: DraftFilter;
  to?: string | undefined;
  readOnly?: boolean;
}) {
  const { t } = useTranslation('outreach');
  const drafts = useDrafts(filter);
  const rows = drafts.data?.pages.flatMap((p) => p.drafts) ?? [];
  if (drafts.isError) return <ErrorMessage error={drafts.error} />;
  if (rows.length === 0) return null;
  return (
    <Card className={styles['panel']}>
      <section aria-labelledby="outreach-drafts">
        <h2 id="outreach-drafts" className={styles['panelTitle']}>
          {t('drafts.title')}
        </h2>
        <p className={styles['muted']}>{t('drafts.description')}</p>
        <ul className={styles['drafts']} aria-label={t('drafts.title')}>
          {rows.map((d) => (
            <DraftItem key={d.id} draft={d} to={to} readOnly={readOnly} />
          ))}
        </ul>
        {drafts.hasNextPage ? (
          <Button
            size="sm"
            loading={drafts.isFetchingNextPage}
            onClick={() => {
              void drafts.fetchNextPage();
            }}
          >
            {t('drafts.more')}
          </Button>
        ) : null}
      </section>
    </Card>
  );
}

function DraftItem({ draft, to, readOnly }: { draft: Draft; to: string | undefined; readOnly: boolean }) {
  const { t } = useTranslation('outreach');
  const { locale } = useLocale();
  const labels = useOutreachLabels();
  const author = useAuthor();
  const toast = useToast();
  const errors = useOutreachErrors();
  const lines = useAllBusinessLines();
  const [now] = useState(() => new Date());
  const [sending, setSending] = useState({ open: false, session: 0 });
  const [discarding, setDiscarding] = useState(false);
  const discard = useCommand('/v1/commands/outreach_draft.discard', [outreachKeys.root]);
  const subject = draft.subject === '' ? t('drafts.noSubject') : draft.subject;
  return (
    <li className={styles['draft']}>
      <p className={styles['meta']}>
        <span>{labels.channel(draft.channel)}</span>
        {lines.data === undefined ? null : (
          <LineName line={lines.data.find((l) => l.id === draft.businessLineId)} />
        )}
        <span>{formatRelative(locale, draft.createdAt, now)}</span>
      </p>
      <Written by={author(draft)}>
        <p className={styles['subject']}>{subject}</p>
        <p className={styles['prewrap']}>{draft.body}</p>
      </Written>
      {readOnly ? null : (
        <div className={styles['actions']}>
          <Button
            size="sm"
            onClick={() => {
              void copy(draftText(draft)).then((ok) => {
                if (ok) toast.success(t('drafts.copied'));
                else toast.info(t('drafts.copyFailed'));
              });
            }}
          >
            {t('drafts.copy')}
          </Button>
          {draft.channel === 'email' ? (
            <a
              className={buttonClass({ size: 'sm' })}
              href={mailtoHref({ to, subject: draft.subject, body: draft.body })}
            >
              {t('drafts.open')}
            </a>
          ) : null}
          <Button
            size="sm"
            variant="primary"
            onClick={() => {
              setSending((s) => ({ open: true, session: s.session + 1 }));
            }}
          >
            {t('drafts.markSent')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              discard.reset();
              setDiscarding(true);
            }}
          >
            {t('drafts.discard')}
          </Button>
        </div>
      )}
      {sending.session === 0 ? null : (
        <MarkSentDialog
          key={sending.session}
          draft={draft}
          open={sending.open}
          onOpenChange={(open) => {
            setSending((s) => ({ ...s, open }));
          }}
        />
      )}
      <Confirm
        open={discarding}
        onOpenChange={setDiscarding}
        title={t('drafts.discardTitle')}
        description={t('drafts.discardText')}
        confirmLabel={t('drafts.discard')}
        onConfirm={() =>
          discard.mutateAsync({ body: { draftId: draft.id }, version: draft.version }).then(() => {
            toast.success(t('drafts.discarded'));
          })
        }
      >
        {discard.error === null ? null : <ErrorMessage error={discard.error} messages={errors} />}
      </Confirm>
    </li>
  );
}

/**
 * "Mark sent": one outreach_draft.mark_sent with the draft's line, channel and target as read and its
 * version. The rules check it again; a refusal is said here with the override, "Mark sent anyway".
 */
function MarkSentDialog({
  draft,
  open,
  onOpenChange,
}: {
  draft: Draft;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('outreach');
  const toast = useToast();
  const errors = useOutreachErrors();
  const send = useOutreachCommand('/v1/commands/outreach_draft.mark_sent', draftChanges);
  const override = useOverride(send);
  const target = draftTarget(draft);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('drafts.sendTitle')}
      description={t('drafts.sendText')}
      submitLabel={override.denial?.overridable === true ? t('override.sendAnyway') : t('drafts.markSent')}
      busy={send.isPending}
      error={override.error}
      errors={errors}
      onSubmit={() => {
        if (target === null || !override.ready()) return;
        // mutateAsync, not mutate's callbacks: the refetch that follows drops the sent draft, and with
        // it this dialog, before a callback given to mutate could run.
        send
          .mutateAsync({
            body: {
              draftId: draft.id,
              businessLineId: draft.businessLineId,
              channel: draft.channel,
              ...target,
              ...override.body,
            },
            version: draft.version,
          })
          .then(
            () => {
              toast.success(t('drafts.sent'));
              onOpenChange(false);
            },
            () => undefined, // said in the dialog through the override's error or the refusal
          );
      }}
    >
      {override.fields}
    </FormDialog>
  );
}
