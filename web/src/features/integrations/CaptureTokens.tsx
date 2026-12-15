import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines } from '../../api/queries';
import { useLocale } from '../../i18n/useLocale';
import { formatDate, formatDateTime, formatDay, localDay } from '../../i18n/format';
import { Badge, Button, Checkbox, FormField, Icon, Select, TextInput, type BadgeTone } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { Confirm, Dialog, DialogClose, useToast } from '../../ui/overlay';
import { FormDialog, LineName, RowMenu, useDialog } from '../records/dialogs';
import { Section } from '../settings/parts';
import {
  curlExample,
  dayProblem,
  expiryOf,
  lastDayOf,
  TOKEN_NAME_MAX,
  tokenChanges,
  tokenState,
  useCaptureTokens,
  type CaptureToken,
  type CreatedCaptureToken,
  type TokenState,
} from './api';
import { CopyField } from './CopyField';
import styles from './Integrations.module.css';

const stateTone: Record<TokenState, BadgeTone> = {
  active: 'success',
  expired: 'warning',
  revoked: 'neutral',
};

/** The refusals of the capture token commands (R-3.9.1), for a person. */
function useTokenErrors(): Messages {
  const { t } = useTranslation('integrations');
  return {
    invalid_input: t('common:errors.invalidInput'),
    business_line_archived: t('errors.lineArchived'),
    business_line_not_found: t('errors.lineGone'),
    capture_token_not_found: t('errors.gone'),
  };
}

/**
 * Capture tokens (docs/SPEC.md R-3.9.1, R-5.1.19): the workspace's tokens, revoked and expired ones too,
 * each with its line, the end of it that recognises it, whether it works, its expiry and when it was last
 * used. A new token is shown once, with a ready `curl` example; revoking one asks first.
 */
export function CaptureTokens() {
  const { t } = useTranslation('integrations');
  const { locale } = useLocale();
  const tokens = useCaptureTokens();
  // Archived lines too, to name the line of a token whose line was archived since (R-3.2.1).
  const lines = useAllBusinessLines();
  const known = lines.data ?? [];
  const inUse = known.filter((l) => l.archivedAt === undefined);
  const create = useDialog<null>();
  const revoke = useDialog<CaptureToken>();
  const [created, setCreated] = useState<CreatedCaptureToken | null>(null);
  const now = new Date();
  const columns: Column<CaptureToken>[] = [
    { key: 'name', header: t('tokens.columns.name'), cell: (c) => c.name },
    {
      key: 'line',
      header: t('tokens.columns.line'),
      cell: (c) => <LineName line={known.find((l) => l.id === c.businessLineId)} variant="badge" />,
    },
    {
      key: 'token',
      header: t('tokens.columns.token'),
      cell: (c) => <span className={styles['mono']}>{t('tokens.hint', { hint: c.tokenHint })}</span>,
    },
    {
      key: 'state',
      header: t('tokens.columns.state'),
      cell: (c) => {
        const state = tokenState(c, now);
        return <Badge tone={stateTone[state]}>{t(`tokens.state.${state}`)}</Badge>;
      },
    },
    {
      key: 'expires',
      header: t('tokens.columns.expires'),
      cell: (c) =>
        c.expiresAt === undefined ? t('tokens.never') : formatDay(locale, lastDayOf(c.expiresAt)),
    },
    {
      key: 'lastUsed',
      header: t('tokens.columns.lastUsed'),
      cell: (c) =>
        c.lastUsedAt === undefined ? t('tokens.neverUsed') : formatDateTime(locale, c.lastUsedAt),
    },
    { key: 'created', header: t('tokens.columns.created'), cell: (c) => formatDate(locale, c.createdAt) },
  ];
  const newButton = (
    <Button
      variant="primary"
      disabled={inUse.length === 0}
      onClick={() => {
        create.show(null);
      }}
    >
      {t('tokens.new')}
    </Button>
  );
  return (
    <Section
      id="integrations-capture-tokens"
      title={t('tokens.title')}
      description={t('tokens.description')}
      action={newButton}
    >
      {tokens.isError ? <ErrorMessage error={tokens.error} /> : null}
      <Table
        caption={t('tokens.title')}
        columns={columns}
        rows={tokens.data ?? []}
        rowKey={(c) => c.id}
        loading={tokens.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('tokens.emptyTitle')}
            description={t('tokens.emptyText')}
            action={newButton}
          />
        }
        rowActions={(c) =>
          c.revokedAt === undefined ? (
            <RowMenu
              name={c.name}
              actions={[
                {
                  label: t('tokens.revoke'),
                  onSelect: () => {
                    revoke.show(c);
                  },
                },
              ]}
            />
          ) : null
        }
      />
      <NewToken
        key={create.session}
        open={create.open}
        onOpenChange={create.setOpen}
        lines={inUse}
        onCreated={(token) => {
          create.setOpen(false);
          setCreated(token);
        }}
      />
      {created === null ? null : (
        <ShownOnce
          token={created}
          onClose={() => {
            setCreated(null);
          }}
        />
      )}
      {revoke.target ? (
        <RevokeToken
          key={`revoke-${String(revoke.session)}`}
          token={revoke.target}
          open={revoke.open}
          onOpenChange={revoke.setOpen}
        />
      ) : null}
    </Section>
  );
}

/** A new token: its name, its line, whether it may open deals, and the last day it works, if any. */
function NewToken({
  open,
  onOpenChange,
  lines,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  lines: readonly Schemas['BusinessLine'][];
  onCreated: (token: CreatedCaptureToken) => void;
}) {
  const { t } = useTranslation('integrations');
  const errors = useTokenErrors();
  const create = useCommand('/v1/commands/capture_token.create', tokenChanges);
  const [name, setName] = useState('');
  const [line, setLine] = useState(lines.length === 1 ? (lines[0]?.id ?? '') : '');
  const [allowDeals, setAllowDeals] = useState(false);
  const [day, setDay] = useState('');
  const typed = day.trim();
  const dayError = {
    none: undefined,
    invalid: t('common:records.date.invalid'),
    past: t('tokens.form.expiresPast'),
  }[dayProblem(typed, localDay(new Date()))];
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('tokens.form.title')}
      description={t('tokens.form.description')}
      submitLabel={t('tokens.form.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        if (line === '' || dayError !== undefined) return;
        create.mutate(
          {
            body: {
              name: name.trim(),
              businessLineId: line,
              allowDeals,
              ...(typed !== '' && { expiresAt: expiryOf(typed) }),
            },
          },
          { onSuccess: onCreated },
        );
      }}
    >
      <FormField label={t('tokens.form.name')} hint={t('tokens.form.nameHint')}>
        <TextInput
          required
          maxLength={TOKEN_NAME_MAX}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <FormField label={t('tokens.form.line')} hint={t('tokens.form.lineHint')}>
        <Select
          required
          value={line}
          placeholder={t('tokens.form.lineChoose')}
          options={lines.map((l) => ({ value: l.id, label: l.name }))}
          onValueChange={setLine}
        />
      </FormField>
      <Checkbox
        label={t('tokens.form.allowDeals')}
        checked={allowDeals}
        onCheckedChange={(next) => {
          setAllowDeals(next === true);
        }}
      />
      <FormField
        label={t('tokens.form.expires')}
        hint={`${t('tokens.form.expiresHint')} ${t('common:records.date.hint')}`}
        error={dayError}
      >
        <TextInput
          autoComplete="off"
          placeholder={t('common:records.date.placeholder')}
          value={day}
          onChange={(e) => {
            setDay(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

/**
 * The new token, this once (R-3.9.1): in a copy field with a ready `curl` example, and the warning that
 * it will not be shown again (docs/assumptions/inbound.md#a82). Closed, it is gone from the page, so a
 * stray press outside leaves it open; Esc, the close button and "Done" close it (assumed, inbound.md#a82).
 */
function ShownOnce({ token, onClose }: { token: CreatedCaptureToken; onClose: () => void }) {
  const { t } = useTranslation('integrations');
  const secret = token.token;
  return (
    <Dialog
      open
      size="lg"
      keepOnPressOutside
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('shown.title', { name: token.name })}
      description={secret === undefined ? t('shown.replayed') : t('shown.description')}
      footer={
        <DialogClose>
          <Button variant="primary">{t('shown.done')}</Button>
        </DialogClose>
      }
    >
      {secret === undefined ? null : (
        <div className={styles['shown']}>
          <p className={styles['warning']}>
            <Icon.CircleAlert size={16} />
            <span>{t('shown.warning')}</span>
          </p>
          <CopyField label={t('shown.token')} copyLabel={t('shown.copyToken')} value={secret} />
          <CopyField
            multiline
            label={t('shown.example')}
            copyLabel={t('shown.copyExample')}
            value={curlExample(window.location.origin, secret, token.businessLineId)}
          />
          <p className={styles['muted']}>{t('shown.exampleText')}</p>
        </div>
      )}
    </Dialog>
  );
}

/** Revokes a token after asking: for good, so the apps using it can no longer capture. */
function RevokeToken({
  token,
  open,
  onOpenChange,
}: {
  token: CaptureToken;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('integrations');
  const errors = useTokenErrors();
  const toast = useToast();
  const revoke = useCommand('/v1/commands/capture_token.revoke', tokenChanges);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('revoke.title', { name: token.name })}
      description={t('revoke.text')}
      confirmLabel={t('revoke.confirm')}
      onConfirm={() =>
        revoke.mutateAsync({ body: { tokenId: token.id } }).then(() => {
          toast.success(t('revoke.done', { name: token.name }));
        })
      }
    >
      {revoke.isError ? <ErrorMessage error={revoke.error} messages={errors} /> : null}
    </Confirm>
  );
}
