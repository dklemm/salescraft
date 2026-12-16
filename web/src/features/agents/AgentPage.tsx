// One agent (`/settings/agents/:id`; docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.23): its name and
// status, "Connect an agent", and four tabs (`?tab=`): Overview (what it does, its lines, edit, deactivate
// or reactivate), Policy (the grid), Credentials (API tokens and connected clients) and Activity (what it
// did, from the history query).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { ApiError, type Schemas } from '../../api/client';
import { sameAccess, useAllBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { formatDateTime } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button } from '../../ui/base';
import { DescriptionList, EmptyState, Skeleton, Tab, TabList, TabPanel, Tabs } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { useActorName } from '../timeline/labels';
import { AgentActivity } from './AgentActivity';
import { AgentFields, lacksLines, type AgentDraft } from './AgentFields';
import { AgentLines, useAgentErrors } from './AgentsPage';
import {
  AGENT_TABS,
  agentChanges,
  AGENTS_PATH,
  tabOf,
  useAgent,
  type AgentDetail,
  type AgentTab,
} from './api';
import styles from './Agents.module.css';
import { ConnectGuide } from './ConnectGuide';
import { Credentials } from './Credentials';
import { PolicyGrid } from './PolicyGrid';

export function AgentPage({ id }: { id: string }) {
  const { t } = useTranslation('agents');
  const agent = useAgent(id);
  const [params, setParams] = useSearchParams();
  const tab = tabOf(params.get('tab'));
  const [connecting, setConnecting] = useState(false);
  const back = (
    <Link to={AGENTS_PATH} className={styles['link']}>
      {t('page.back')}
    </Link>
  );
  if (agent.isPending) {
    return (
      <div aria-busy="true" className={styles['loading']}>
        {back}
        <Skeleton shape="text" width="half" />
        <Skeleton shape="text" width="full" />
      </div>
    );
  }
  if (agent.isError) {
    const missing = agent.error instanceof ApiError && agent.error.code === 'agent_not_found';
    return (
      <div className={styles['page']}>
        {back}
        {missing ? (
          <EmptyState headingLevel={2} title={t('page.notFound')} description={t('page.notFoundText')} />
        ) : (
          <ErrorMessage error={agent.error} />
        )}
      </div>
    );
  }
  const a = agent.data;
  return (
    <div className={styles['page']}>
      {back}
      <div className={styles['head']}>
        <div className={styles['title']}>
          <h2 className={styles['heading']}>{a.name}</h2>
          <Badge tone={a.status === 'active' ? 'success' : 'neutral'}>{t(`status.${a.status}`)}</Badge>
        </div>
        <Button
          onClick={() => {
            setConnecting(true);
          }}
        >
          {t('connect.open')}
        </Button>
      </div>
      <Tabs
        value={tab}
        onValueChange={(next) => {
          setParams({ tab: next === 'overview' ? undefined : next });
        }}
      >
        <TabList label={t('page.tabs')}>
          {AGENT_TABS.map((name) => (
            <Tab key={name} value={name}>
              {t(`tabs.${name}`)}
            </Tab>
          ))}
        </TabList>
        <TabPanel value={'overview' satisfies AgentTab}>
          <Overview agent={a} />
        </TabPanel>
        <TabPanel value={'policy' satisfies AgentTab}>
          <PolicyGrid agent={a} />
        </TabPanel>
        <TabPanel value={'credentials' satisfies AgentTab}>
          <Credentials agent={a} />
        </TabPanel>
        <TabPanel value={'activity' satisfies AgentTab}>
          <AgentActivity agent={a} />
        </TabPanel>
      </Tabs>
      <ConnectGuide open={connecting} onOpenChange={setConnecting} />
    </div>
  );
}

/** What the agent is: its description, its lines, who made it and when; edit it, or (de)activate it. */
function Overview({ agent }: { agent: AgentDetail }) {
  const { t } = useTranslation('agents');
  const { locale } = useLocale();
  const lines = useAllBusinessLines();
  const actorName = useActorName();
  const [editing, setEditing] = useState({ open: false, session: 0 });
  const [switching, setSwitching] = useState({ open: false, session: 0 });
  const active = agent.status === 'active';
  return (
    <div className={styles['tab']}>
      <p className={styles['muted']}>{active ? t('overview.active') : t('overview.deactivated')}</p>
      <DescriptionList
        items={[
          {
            key: 'description',
            term: t('form.description'),
            details:
              agent.description === '' ? (
                <span className={styles['muted']}>{t('overview.noDescription')}</span>
              ) : (
                <span className={styles['prewrap']}>{agent.description}</span>
              ),
          },
          {
            key: 'lines',
            term: t('list.lines'),
            details: <AgentLines agent={agent} lines={lines.data ?? []} />,
          },
          {
            key: 'created',
            term: t('list.created'),
            details: t('overview.created', {
              when: formatDateTime(locale, agent.createdAt),
              by: actorName(agent.createdBy),
            }),
          },
        ]}
      />
      <div className={styles['buttons']}>
        <Button
          onClick={() => {
            setEditing((e) => ({ open: true, session: e.session + 1 }));
          }}
        >
          {t('overview.edit')}
        </Button>
        <Button
          variant={active ? 'danger' : 'secondary'}
          onClick={() => {
            setSwitching((s) => ({ open: true, session: s.session + 1 }));
          }}
        >
          {active ? t('overview.deactivate') : t('overview.reactivate')}
        </Button>
      </div>
      <EditAgent
        key={`edit-${String(editing.session)}`}
        agent={agent}
        open={editing.open}
        onOpenChange={(open) => {
          setEditing((e) => ({ ...e, open }));
        }}
      />
      <SwitchAgent
        key={`switch-${String(switching.session)}`}
        agent={agent}
        open={switching.open}
        onOpenChange={(open) => {
          setSwitching((s) => ({ ...s, open }));
        }}
      />
    </div>
  );
}

/**
 * The agent's name, description and lines, sent with the version read when the dialog opened (If-Match);
 * only what changed is sent, and nothing when nothing did.
 */
function EditAgent({
  agent,
  open,
  onOpenChange,
}: {
  agent: AgentDetail;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const toast = useToast();
  const update = useCommand('/v1/commands/agent.update', agentChanges);
  const [read] = useState(agent);
  const [draft, setDraft] = useState<AgentDraft>({
    name: read.name,
    description: read.description,
    access: { allLines: read.allLines, businessLines: read.businessLines },
  });
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('edit.title', { name: read.name })}
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        if (lacksLines(draft)) return;
        const { name, description, access } = draft;
        const body: Schemas['UpdateAgentInput'] = { agentId: read.id };
        if (name.trim() !== read.name) body.name = name.trim();
        if (description.trim() !== read.description) body.description = description.trim();
        if (!sameAccess(access, { allLines: read.allLines, businessLines: read.businessLines })) {
          if (access.allLines) body.allLines = true;
          else body.businessLines = access.businessLines;
        }
        if (Object.keys(body).length === 1) {
          onOpenChange(false);
          return;
        }
        update.mutate(
          { body, version: read.version },
          {
            onSuccess: (updated) => {
              toast.success(t('edit.done', { name: updated.name }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <AgentFields value={draft} onChange={setDraft} />
    </FormDialog>
  );
}

/**
 * Deactivates the agent (its tokens and connected clients stop working at once, its proposals can no
 * longer be approved) or reactivates it, after asking; sent with the version read.
 */
function SwitchAgent({
  agent,
  open,
  onOpenChange,
}: {
  agent: AgentDetail;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('agents');
  const errors = useAgentErrors();
  const toast = useToast();
  const active = agent.status === 'active';
  const deactivate = useCommand('/v1/commands/agent.deactivate', agentChanges);
  const reactivate = useCommand('/v1/commands/agent.reactivate', agentChanges);
  const run = active ? deactivate : reactivate;
  const [read] = useState(agent);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      tone={active ? 'danger' : 'primary'}
      title={t(active ? 'switch.deactivateTitle' : 'switch.reactivateTitle', { name: read.name })}
      description={t(active ? 'switch.deactivateText' : 'switch.reactivateText')}
      confirmLabel={active ? t('overview.deactivate') : t('overview.reactivate')}
      onConfirm={() =>
        run.mutateAsync({ body: { agentId: read.id }, version: read.version }).then(() => {
          toast.success(t(active ? 'switch.deactivated' : 'switch.reactivated', { name: read.name }));
        })
      }
    >
      {run.isError ? <ErrorMessage error={run.error} messages={errors} /> : null}
    </Confirm>
  );
}
