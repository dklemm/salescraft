import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useLocale } from '../../i18n/useLocale';
import { formatDate, formatDateTime } from '../../i18n/format';
import { Badge, Button, FormField, TextInput } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { Section } from '../settings/parts';
import { CopyField } from './CopyField';
import {
  KEY_NAME_MAX,
  keyChanges,
  keyState,
  nodeExample,
  shellExample,
  useIngestKeys,
  type CreatedSigningKey,
  type SigningKey,
} from './ingest';
import styles from './Integrations.module.css';
import { RevokeConfirm, ShownOnce } from './ShownOnce';

type Product = Schemas['Product'];

/** The refusals of the ingest key commands (R-3.10.1, R-3.10.2), for a person. */
function useKeyErrors(): Messages {
  const { t } = useTranslation('integrations');
  return {
    invalid_input: t('common:errors.invalidInput'),
    ingest_key_limit: t('keys.errors.limit'),
    ingest_not_configured: t('keys.errors.notConfigured'),
    product_archived: t('keys.errors.productArchived'),
    product_not_found: t('keys.errors.productGone'),
    ingest_key_not_found: t('keys.errors.gone'),
  };
}

/**
 * A product's ingest keys (docs/SPEC.md R-3.10.1, R-5.1.19): every key, revoked ones too, with the end
 * of its secret that recognises it, whether it signs, when it was last used and created. A new key is
 * shown once, with its id, its secret and ready examples that sign an event; revoking one asks first.
 */
export function IngestKeys({ product }: { product: Product }) {
  const { t } = useTranslation('integrations');
  const { locale } = useLocale();
  const keys = useIngestKeys(product.id);
  const create = useDialog<null>();
  const revoke = useDialog<SigningKey>();
  const [created, setCreated] = useState<CreatedSigningKey | null>(null);
  const columns: Column<SigningKey>[] = [
    { key: 'name', header: t('keys.columns.name'), cell: (k) => k.name },
    {
      key: 'secret',
      header: t('keys.columns.secret'),
      cell: (k) => <span className={styles['mono']}>{t('tokens.hint', { hint: k.secretHint })}</span>,
    },
    {
      key: 'state',
      header: t('keys.columns.state'),
      cell: (k) => {
        const state = keyState(k);
        return <Badge tone={state === 'active' ? 'success' : 'neutral'}>{t(`keys.state.${state}`)}</Badge>;
      },
    },
    {
      key: 'lastUsed',
      header: t('keys.columns.lastUsed'),
      cell: (k) => (k.lastUsedAt === undefined ? t('keys.neverUsed') : formatDateTime(locale, k.lastUsedAt)),
    },
    { key: 'created', header: t('keys.columns.created'), cell: (k) => formatDate(locale, k.createdAt) },
  ];
  const newButton = (
    <Button
      variant="primary"
      onClick={() => {
        create.show(null);
      }}
    >
      {t('keys.new')}
    </Button>
  );
  // An archived product takes no new keys (R-3.10.1, R-3.10.8); its own stay manageable.
  const archived = product.archivedAt !== undefined;
  const title = t('keys.title', { product: product.name });
  return (
    <Section
      id="integrations-ingest-keys"
      title={title}
      description={t('keys.description')}
      action={archived ? undefined : newButton}
    >
      {archived ? <p className={styles['muted']}>{t('keys.archivedNote')}</p> : null}
      {keys.isError ? <ErrorMessage error={keys.error} /> : null}
      <Table
        caption={title}
        columns={columns}
        rows={keys.data ?? []}
        rowKey={(k) => k.id}
        loading={keys.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('keys.emptyTitle')}
            description={archived ? undefined : t('keys.emptyText')}
            action={archived ? undefined : newButton}
          />
        }
        rowActions={(k) =>
          k.revokedAt === undefined ? (
            <RowMenu
              name={k.name}
              actions={[
                {
                  label: t('keys.revokeAction'),
                  onSelect: () => {
                    revoke.show(k);
                  },
                },
              ]}
            />
          ) : null
        }
      />
      <NewKey
        key={create.session}
        open={create.open}
        onOpenChange={create.setOpen}
        product={product}
        onCreated={(key) => {
          create.setOpen(false);
          setCreated(key);
        }}
      />
      {created === null ? null : (
        <ShownKey
          signingKey={created}
          onClose={() => {
            setCreated(null);
          }}
        />
      )}
      {revoke.target ? (
        <RevokeKey
          key={`revoke-${String(revoke.session)}`}
          signingKey={revoke.target}
          open={revoke.open}
          onOpenChange={revoke.setOpen}
        />
      ) : null}
    </Section>
  );
}

/** A new key of the product: its name. */
function NewKey({
  open,
  onOpenChange,
  product,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  product: Product;
  onCreated: (key: CreatedSigningKey) => void;
}) {
  const { t } = useTranslation('integrations');
  const errors = useKeyErrors();
  const create = useCommand('/v1/commands/ingest_key.create', keyChanges);
  const [name, setName] = useState('');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('keys.form.title')}
      description={t('keys.form.description', { product: product.name })}
      submitLabel={t('keys.form.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        create.mutate({ body: { productId: product.id, name: name.trim() } }, { onSuccess: onCreated });
      }}
    >
      <FormField label={t('keys.form.name')} hint={t('keys.form.nameHint')}>
        <TextInput
          required
          maxLength={KEY_NAME_MAX}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

/**
 * The new key, this once (R-3.10.1): its id and its secret in copy fields, how a request is signed, and
 * ready examples in shell and Node that sign and send one event (docs/assumptions/inbound.md#a121).
 */
function ShownKey({ signingKey, onClose }: { signingKey: CreatedSigningKey; onClose: () => void }) {
  const { t } = useTranslation('integrations');
  const secret = signingKey.secret;
  const origin = window.location.origin;
  return (
    <ShownOnce
      title={t('keys.shown.title', { name: signingKey.name })}
      description={t('keys.shown.description')}
      replayed={secret === undefined ? t('keys.shown.replayed') : undefined}
      warning={t('keys.shown.warning')}
      onClose={onClose}
    >
      {secret === undefined ? null : (
        <>
          <CopyField
            label={t('keys.shown.keyId')}
            copyLabel={t('keys.shown.copyKeyId')}
            value={signingKey.id}
          />
          <CopyField label={t('keys.shown.secret')} copyLabel={t('keys.shown.copySecret')} value={secret} />
          <p className={styles['muted']}>{t('keys.shown.scheme')}</p>
          <CopyField
            multiline
            label={t('keys.shown.shell')}
            copyLabel={t('keys.shown.copyShell')}
            value={shellExample(origin, signingKey.id, secret)}
          />
          <CopyField
            multiline
            label={t('keys.shown.node')}
            copyLabel={t('keys.shown.copyNode')}
            value={nodeExample(origin, signingKey.id, secret)}
          />
          <p className={styles['muted']}>{t('keys.shown.exampleText')}</p>
        </>
      )}
    </ShownOnce>
  );
}

/** Revokes a key after asking: for good, so the product's events signed with it are refused. */
function RevokeKey({
  signingKey,
  open,
  onOpenChange,
}: {
  signingKey: SigningKey;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('integrations');
  const errors = useKeyErrors();
  const revoke = useCommand('/v1/commands/ingest_key.revoke', keyChanges);
  return (
    <RevokeConfirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('keys.revoke.title', { name: signingKey.name })}
      text={t('keys.revoke.text')}
      confirmLabel={t('keys.revoke.confirm')}
      done={t('keys.revoke.done', { name: signingKey.name })}
      revoke={() => revoke.mutateAsync({ body: { keyId: signingKey.id } })}
      error={revoke.error}
      errors={errors}
    />
  );
}
