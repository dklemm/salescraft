// An agent's credentials (docs/proposals/agents.md §3.8, docs/SPEC.md R-3.13.5, R-3.13.14, R-5.1.23):
// its API tokens (name, access, the end of the token that recognises it, whether it works, its expiry,
// when it was last used), a new one shown once with ready snippets, revoking after asking; and the MCP
// clients connected to it over OAuth (the name the client gave, marked as such, where it sends people
// back, its access, who connected it, when it was last used), disconnecting after asking.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { formatDate, formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, FormField, RadioGroup, Select, TextInput, type BadgeTone } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { CopyField } from '../integrations/CopyField';
import { RevokeConfirm, ShownOnce } from '../integrations/ShownOnce';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { Section } from '../settings/parts';
import { useActorName } from '../timeline/labels';
import {
  agentKeys,
  connectSnippets,
  DEFAULT_EXPIRY,
  EXPIRY_DAYS,
  TOKEN_NAME_MAX,
  tokenState,
  useAgentGrants,
  useAgentTokens,
  type AgentDetail,
  type AgentToken,
  type ClientGrant,
  type CreatedAgentToken,
  type CredentialState,
  type ExpiryDays,
  type Scope,
} from './api';
import styles from './Agents.module.css';
import { useAgentErrors } from './AgentsPage';

const stateTone: Record<CredentialState, BadgeTone> = {
  active: 'success',
  expired: 'warning',
  revoked: 'neutral',
};

/** What a set of scopes lets a credential do, in words: read, or read and write. */
function useAccessWords(): (scopes: readonly Scope[]) => string {
  const { t } = useTranslation('agents');
  return (scopes) => (scopes.includes('crm:write') ? t('access.write') : t('access.read'));
}

export function Credentials({ agent }: { agent: AgentDetail }) {
  return (
    <div className={styles['tab']}>
      <Tokens agent={agent} />
      <Clients agent={agent} />
    </div>
  );
}

function Tokens({ agent }: { agent: AgentDetail }) {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const tokens = useAgentTokens(agent.id);
  const access = useAccessWords();
  const create = useDialog<null>();
  const revoke = useDialog<AgentToken>();
  const [created, setCreated] = useState<CreatedAgentToken | null>(null);
  const now = new Date();
  const active = agent.status === 'active';
  const columns: Column<AgentToken>[] = [
    { key: 'name', header: t('tokens.columns.name'), cell: (c) => c.name },
    { key: 'access', header: t('tokens.columns.access'), cell: (c) => access(c.scopes) },
    {
      key: 'token',
      header: t('tokens.columns.token'),
      cell: (c) => <span className={styles['code']}>{t('tokens.hint', { hint: c.tokenHint })}</span>,
    },
    {
      key: 'state',
      header: t('tokens.columns.state'),
      cell: (c) => {
        const state = tokenState(c, now);
        return <Badge tone={stateTone[state]}>{t(`state.${state}`)}</Badge>;
      },
    },
    { key: 'expires', header: t('tokens.columns.expires'), cell: (c) => formatDate(locale, c.expiresAt) },
    {
      key: 'lastUsed',
      header: t('tokens.columns.lastUsed'),
      cell: (c) => (c.lastUsedAt === undefined ? t('neverUsed') : formatDateTime(locale, c.lastUsedAt)),
    },
  ];
  const newButton = (
    <Button
      variant="primary"
      disabled={!active}
      onClick={() => {
        create.show(null);
      }}
    >
      {t('tokens.new')}
    </Button>
  );
  return (
    <Section
      id="agent-tokens"
      title={t('tokens.title')}
      description={active ? t('tokens.description') : t('tokens.deactivated')}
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
        agent={agent}
        open={create.open}
        onOpenChange={create.setOpen}
        onCreated={(token) => {
          create.setOpen(false);
          setCreated(token);
        }}
      />
      {created === null ? null : (
        <ShownToken
          token={created}
          onClose={() => {
            setCreated(null);
          }}
        />
      )}
      {revoke.target ? (
        <RevokeToken
          key={`revoke-${String(revoke.session)}`}
          agent={agent}
          token={revoke.target}
          open={revoke.open}
          onOpenChange={revoke.setOpen}
        />
      ) : null}
    </Section>
  );
}

/** A new token: what it is for, whether it may make changes too, and how long it works (30, 90 or 365 days). */
function NewToken({
  agent,
  open,
  onOpenChange,
  onCreated,
}: {
  agent: AgentDetail;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (token: CreatedAgentToken) => void;
}) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const create = useCommand('/v1/commands/agent_token.create', [agentKeys.tokens(agent.id)]);
  const [name, setName] = useState('');
  const [write, setWrite] = useState('write');
  const [days, setDays] = useState<ExpiryDays>(DEFAULT_EXPIRY);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('tokens.form.title')}
      description={t('tokens.form.description', { agent: agent.name })}
      submitLabel={t('tokens.form.create')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        create.mutate(
          {
            body: {
              agentId: agent.id,
              name: name.trim(),
              scopes: write === 'write' ? ['crm:read', 'crm:write'] : ['crm:read'],
              expiresInDays: days,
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
      <RadioGroup
        label={t('tokens.form.access')}
        value={write}
        onValueChange={setWrite}
        options={[
          { value: 'write', label: t('tokens.form.write') },
          { value: 'read', label: t('tokens.form.read') },
        ]}
      />
      <FormField label={t('tokens.form.expires')} hint={t('tokens.form.expiresHint')}>
        <Select
          value={String(days)}
          options={EXPIRY_DAYS.map((d) => ({ value: String(d), label: t('tokens.form.days', { count: d }) }))}
          onValueChange={(v) => {
            const chosen = EXPIRY_DAYS.find((d) => String(d) === v);
            if (chosen !== undefined) setDays(chosen);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

/**
 * The new token, this once (R-3.13.5): in a copy field, with the MCP client command and a REST call that
 * carry it, and the warning that it will not be shown again.
 */
function ShownToken({ token, onClose }: { token: CreatedAgentToken; onClose: () => void }) {
  const { t } = useTranslation('agents');
  const secret = token.token;
  const snippets = connectSnippets(window.location.origin, secret);
  return (
    <ShownOnce
      title={t('shown.title', { name: token.name })}
      description={t('shown.description')}
      replayed={secret === undefined ? t('shown.replayed') : undefined}
      warning={t('shown.warning')}
      onClose={onClose}
    >
      {secret === undefined ? null : (
        <>
          <CopyField label={t('shown.token')} copyLabel={t('shown.copyToken')} value={secret} />
          <CopyField
            multiline
            label={t('shown.mcp')}
            copyLabel={t('shown.copyMcp')}
            value={snippets.mcpWithToken}
          />
          <CopyField
            multiline
            label={t('shown.rest')}
            copyLabel={t('shown.copyRest')}
            value={snippets.curl}
          />
        </>
      )}
    </ShownOnce>
  );
}

function RevokeToken({
  agent,
  token,
  open,
  onOpenChange,
}: {
  agent: AgentDetail;
  token: AgentToken;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const revoke = useCommand('/v1/commands/agent_token.revoke', [agentKeys.tokens(agent.id)]);
  return (
    <RevokeConfirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('tokens.revokeTitle', { name: token.name })}
      text={t('tokens.revokeText', { agent: agent.name })}
      confirmLabel={t('tokens.revoke')}
      done={t('tokens.revoked', { name: token.name })}
      revoke={() => revoke.mutateAsync({ body: { tokenId: token.id } })}
      error={revoke.error}
      errors={{ ...errors, agent_token_not_found: t('errors.gone') }}
    />
  );
}

/** The MCP clients connected to the agent over OAuth, with "Disconnect". */
function Clients({ agent }: { agent: AgentDetail }) {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const grants = useAgentGrants(agent.id);
  const access = useAccessWords();
  const actorName = useActorName();
  const disconnect = useDialog<ClientGrant>();
  const columns: Column<ClientGrant>[] = [
    {
      key: 'client',
      header: t('clients.columns.client'),
      cell: (g) => (
        <span className={styles['nameCell']}>
          <span>{g.clientName}</span>
          <span className={styles['muted']}>{t('clients.toldByClient')}</span>
        </span>
      ),
    },
    {
      key: 'redirect',
      header: t('clients.columns.redirect'),
      cell: (g) => <span className={styles['code']}>{g.redirectHost}</span>,
    },
    { key: 'access', header: t('clients.columns.access'), cell: (g) => access(g.scopes) },
    {
      key: 'connected',
      header: t('clients.columns.connected'),
      cell: (g) =>
        t('clients.connectedBy', { when: formatDate(locale, g.createdAt), by: actorName(g.createdBy) }),
    },
    {
      key: 'lastUsed',
      header: t('clients.columns.lastUsed'),
      cell: (g) => (g.lastUsedAt === undefined ? t('neverUsed') : formatDateTime(locale, g.lastUsedAt)),
    },
    {
      key: 'state',
      header: t('clients.columns.state'),
      cell: (g) =>
        g.revokedAt === undefined ? (
          <Badge tone="success">{t('clients.connected')}</Badge>
        ) : (
          <Badge tone="neutral">{t('clients.disconnected')}</Badge>
        ),
    },
  ];
  return (
    <Section id="agent-clients" title={t('clients.title')} description={t('clients.description')}>
      {grants.isError ? <ErrorMessage error={grants.error} /> : null}
      <Table
        caption={t('clients.title')}
        columns={columns}
        rows={grants.data ?? []}
        rowKey={(g) => g.id}
        loading={grants.isPending}
        empty={
          <EmptyState headingLevel={3} title={t('clients.emptyTitle')} description={t('clients.emptyText')} />
        }
        rowActions={(g) =>
          g.revokedAt === undefined ? (
            <RowMenu
              name={g.clientName}
              actions={[
                {
                  label: t('clients.disconnect'),
                  onSelect: () => {
                    disconnect.show(g);
                  },
                },
              ]}
            />
          ) : null
        }
      />
      {disconnect.target ? (
        <Disconnect
          key={`disconnect-${String(disconnect.session)}`}
          agent={agent}
          grant={disconnect.target}
          open={disconnect.open}
          onOpenChange={disconnect.setOpen}
        />
      ) : null}
    </Section>
  );
}

function Disconnect({
  agent,
  grant,
  open,
  onOpenChange,
}: {
  agent: AgentDetail;
  grant: ClientGrant;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const revoke = useCommand('/v1/commands/oauth_grant.revoke', [agentKeys.grants(agent.id)]);
  return (
    <RevokeConfirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('clients.disconnectTitle', { name: grant.clientName })}
      text={t('clients.disconnectText', { agent: agent.name })}
      confirmLabel={t('clients.disconnect')}
      done={t('clients.disconnectDone', { name: grant.clientName })}
      revoke={() => revoke.mutateAsync({ body: { grantId: grant.id } })}
      error={revoke.error}
      errors={{ ...errors, oauth_grant_not_found: t('errors.gone') }}
    />
  );
}
