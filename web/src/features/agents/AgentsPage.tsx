// Settings › Agents (docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.23): the workspace's agents in a
// table (name, status, business lines, proposals waiting, created), each leading to its page; "Create
// agent" in a drawer (name, description, line access as in invitations); "Connect an agent", the guide.
// Without agents, "Bring your own agent" says the two ways to connect one.
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { useAllBusinessLines } from '../../api/queries';
import { Link, useRouter } from '../../app/router';
import { formatDate, formatInteger } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage, type Messages } from '../../ui/messages';
import { DialogClose, Drawer, useToast } from '../../ui/overlay';
import { approvalsPath, useAgentPending } from '../approvals/api';
import { LineName } from '../records/dialogs';
import { Section } from '../settings/parts';
import { agentChanges, agentPath, useAgents, type Agent } from './api';
import styles from './Agents.module.css';
import { AgentFields, lacksLines, type AgentDraft } from './AgentFields';
import { ConnectGuide } from './ConnectGuide';

/** The refusals of creating or editing an agent (R-3.13.3), for a person. */
export function useAgentErrors(): Messages {
  const { t } = useTranslation('agents');
  return {
    invalid_input: t('common:errors.invalidInput'),
    agent_name_taken: t('errors.agent_name_taken'),
    agent_not_found: t('errors.agent_not_found'),
    business_line_not_found: t('errors.business_line_not_found'),
    business_line_archived: t('errors.business_line_not_found'),
    agent_deactivated: t('errors.agent_deactivated'),
  };
}

/** An agent's business lines: "All lines", or each chosen line by name. */
export function AgentLines({
  agent,
  lines,
}: {
  agent: Pick<Agent, 'allLines' | 'businessLines'>;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('agents');
  if (agent.allLines) return <>{t('lines.all')}</>;
  return (
    <span className={styles['lines']}>
      {agent.businessLines.map((id) => (
        <LineName key={id} line={lines.find((l) => l.id === id)} variant="badge" />
      ))}
    </span>
  );
}

/**
 * How many proposals of the agent wait for approval, linking to them in Approvals: read for the agent
 * alone, so others' proposals never crowd its count out; past what it reads, "100+".
 */
function PendingCount({ agent }: { agent: string }) {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const pending = useAgentPending(agent);
  if (pending.data === undefined) return null;
  const { count, more } = pending.data;
  if (count === 0) return <span className={styles['muted']}>{formatInteger(locale, 0)}</span>;
  const shown = formatInteger(locale, count);
  return (
    <Link to={approvalsPath({ agent })} className={styles['link']}>
      {t('list.pendingCount', { count, shown: more ? t('list.atLeast', { count: shown }) : shown })}
    </Link>
  );
}

export function AgentsPage() {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const agents = useAgents();
  const lines = useAllBusinessLines();
  const [creating, setCreating] = useState({ open: false, session: 0 });
  const [connecting, setConnecting] = useState(false);
  const known = lines.data ?? [];
  const columns: Column<Agent>[] = [
    {
      key: 'name',
      header: t('list.name'),
      cell: (a) => (
        <span className={styles['nameCell']}>
          <Link to={agentPath(a.id)} className={styles['link']}>
            {a.name}
          </Link>
          {a.description === '' ? null : <span className={styles['muted']}>{a.description}</span>}
        </span>
      ),
    },
    {
      key: 'status',
      header: t('list.status'),
      cell: (a) => (
        <Badge tone={a.status === 'active' ? 'success' : 'neutral'}>{t(`status.${a.status}`)}</Badge>
      ),
    },
    { key: 'lines', header: t('list.lines'), cell: (a) => <AgentLines agent={a} lines={known} /> },
    {
      key: 'pending',
      header: t('list.pending'),
      numeric: true,
      cell: (a) => <PendingCount agent={a.id} />,
    },
    { key: 'created', header: t('list.created'), cell: (a) => formatDate(locale, a.createdAt) },
  ];
  const create = (
    <Button
      variant="primary"
      onClick={() => {
        setCreating((c) => ({ open: true, session: c.session + 1 }));
      }}
    >
      {t('create')}
    </Button>
  );
  const connect = (
    <Button
      onClick={() => {
        setConnecting(true);
      }}
    >
      {t('connect.open')}
    </Button>
  );
  return (
    <Section
      id="settings-agents"
      title={t('title')}
      description={t('description')}
      action={
        <span className={styles['actions']}>
          {connect}
          {create}
        </span>
      }
    >
      {agents.isError ? <ErrorMessage error={agents.error} /> : null}
      <Table
        caption={t('title')}
        columns={columns}
        rows={agents.data ?? []}
        rowKey={(a) => a.id}
        loading={agents.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('empty.title')}
            description={
              <span className={styles['emptyText']}>
                <span>{t('empty.text')}</span>
                <span>{t('empty.mcp')}</span>
                <span>{t('empty.rest')}</span>
              </span>
            }
            action={
              <span className={styles['actions']}>
                {connect}
                {create}
              </span>
            }
          />
        }
      />
      <NewAgent
        key={creating.session}
        open={creating.open}
        onOpenChange={(open) => {
          setCreating((c) => ({ ...c, open }));
        }}
      />
      <ConnectGuide open={connecting} onOpenChange={setConnecting} />
    </Section>
  );
}

/**
 * A new agent, in a drawer: its name, what it does, and its business lines (all, or chosen ones). Created,
 * it opens on its credentials, where its first token is made.
 */
function NewAgent({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const toast = useToast();
  const { navigate } = useRouter();
  const create = useCommand('/v1/commands/agent.create', agentChanges);
  const [draft, setDraft] = useState<AgentDraft>({
    name: '',
    description: '',
    access: { allLines: true, businessLines: [] },
  });
  const formId = useId();
  return (
    <Drawer
      open={open}
      onOpenChange={(next) => {
        if (!create.isPending) onOpenChange(next);
      }}
      title={t('new.title')}
      description={t('new.description')}
      footer={
        <>
          <DialogClose>
            <Button disabled={create.isPending}>{t('common:cancel')}</Button>
          </DialogClose>
          <Button type="submit" form={formId} variant="primary" loading={create.isPending}>
            {t('create')}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        className={styles['form']}
        onSubmit={(e) => {
          e.preventDefault();
          if (lacksLines(draft)) return;
          const { name, description, access } = draft;
          create.mutate(
            {
              body: {
                name: name.trim(),
                description: description.trim(),
                ...(access.allLines ? { allLines: true } : { businessLines: access.businessLines }),
              },
            },
            {
              onSuccess: (agent) => {
                toast.success(t('new.done', { name: agent.name }));
                onOpenChange(false);
                navigate(agentPath(agent.id, 'credentials'));
              },
            },
          );
        }}
      >
        <AgentFields value={draft} onChange={setDraft} />
        {create.isError ? <ErrorMessage error={create.error} messages={errors} /> : null}
      </form>
    </Drawer>
  );
}
