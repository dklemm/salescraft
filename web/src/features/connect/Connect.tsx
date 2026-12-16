// The consent page (docs/SPEC.md R-5.1.22, R-3.13.14): an MCP client asks to connect to the workspace
// over OAuth; an owner or admin sees which client (its name as the client told it, never verified),
// where the browser goes back to and what it asks for, binds it to an agent (one of the workspace's or a
// new one) and approves, or denies. Either answer sends the browser back to the client. Members see
// that an owner or admin must connect it.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ApiError, call, sendCommand, type Me, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { Badge, Button, Card, FormField, RadioGroup, TextInput } from '../../ui/base';
import { DescriptionList, PageHeader, Skeleton } from '../../ui/data';
import { ErrorMessage, Notice } from '../../ui/messages';
import { AGENT_NAME_MAX, defaultAgentName, readFragment, type Fragment } from './consent';
import styles from './Connect.module.css';

type ConnectRequest = Schemas['ConnectRequest'];
type Agent = Schemas['Agent'];

/** The choice of "a new agent" in the agent picker; every other value is an agent's id. */
const NEW_AGENT = 'new';

/** Opens a URL outside the app: the client's redirect URI. */
function leave(url: string) {
  window.location.assign(url);
}

export function Connect({ me, go = leave }: { me: Me; go?: (url: string) => void }) {
  const { t } = useTranslation('connect');
  // Read once: the fragment is the request this page answers, whatever the page does afterwards.
  const [fragment] = useState<Fragment>(() => readFragment(window.location.hash));
  return (
    <div className={styles['page']}>
      <PageHeader title={t('title')} />
      {fragment.kind === 'request' ? (
        <Consent id={fragment.id} me={me} go={go} />
      ) : (
        <Card>
          <p role="alert" className={styles['problem']}>
            {fragment.kind === 'error' ? t(`errors.${fragment.code}`) : t('errors.noRequest')}
          </p>
          <p className={styles['hint']}>{t('errors.retry')}</p>
        </Card>
      )}
    </div>
  );
}

function useConnectRequest(id: string) {
  const api = useApi();
  return useQuery({
    queryKey: ['oauth-request', id],
    queryFn: () => call(api.GET('/v1/oauth/requests/{id}', { params: { path: { id } } })),
    retry: false,
  });
}

/** The agents query: the workspace's agents, as the picker offers them. */
const AGENTS_KEY = ['agents'] as const;

function useAgents(enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: AGENTS_KEY,
    queryFn: async () => (await call(api.GET('/v1/agents'))).agents,
    enabled,
  });
}

function Consent({ id, me, go }: { id: string; me: Me; go: (url: string) => void }) {
  const { t } = useTranslation('connect');
  const request = useConnectRequest(id);
  const agents = useAgents(request.isSuccess);

  if (request.isPending) {
    return (
      <Card aria-busy="true">
        <Skeleton shape="text" width="half" />
        <Skeleton shape="text" width="full" />
      </Card>
    );
  }
  if (request.isError) {
    const error = request.error;
    const forbidden = error instanceof ApiError && error.status === 403;
    return (
      <Card>
        {forbidden ? (
          <p role="alert" className={styles['problem']}>
            {t('forbidden')}
          </p>
        ) : (
          <ErrorMessage
            error={error}
            messages={{ oauth_request_not_found: t('errors.oauth_request_not_found') }}
          />
        )}
        <p className={styles['hint']}>{forbidden ? t('forbiddenHint') : t('errors.retry')}</p>
      </Card>
    );
  }
  return <Decide request={request.data} agents={agents} me={me} go={go} />;
}

function Decide({
  request,
  agents,
  me,
  go,
}: {
  request: ConnectRequest;
  agents: ReturnType<typeof useAgents>;
  me: Me;
  go: (url: string) => void;
}) {
  const { t } = useTranslation('connect');
  const api = useApi();
  const queryClient = useQueryClient();
  const active = (agents.data ?? []).filter((a: Agent) => a.status === 'active');
  const [picked, setPicked] = useState<string | undefined>(undefined);
  const choice = picked ?? NEW_AGENT;
  const [name, setName] = useState(() => defaultAgentName(request.clientName, me.user.name));

  const approve = useMutation({
    mutationFn: async () => {
      let agentId = choice;
      if (choice === NEW_AGENT) {
        const made = await sendCommand(api, '/v1/commands/agent.create', {
          body: { name: name.trim(), allLines: true },
        });
        agentId = made.id;
        // A second attempt binds the agent this one made, rather than making another (R-5.1.22): the
        // picker offers it, chosen, so the person sees which agent Approve binds.
        queryClient.setQueryData<Agent[]>(AGENTS_KEY, (list = []) =>
          list.some((a) => a.id === made.id) ? list : [...list, made],
        );
        setPicked(agentId);
      }
      return sendCommand(api, '/v1/commands/oauth.authorize', { body: { requestId: request.id, agentId } });
    },
    onSuccess: (out) => {
      if (out.redirectUrl !== undefined) go(out.redirectUrl);
    },
  });
  const deny = useMutation({
    mutationFn: () => sendCommand(api, '/v1/commands/oauth.deny', { body: { requestId: request.id } }),
    onSuccess: (out) => {
      if (out.redirectUrl !== undefined) go(out.redirectUrl);
    },
  });
  const busy = approve.isPending || deny.isPending || approve.isSuccess || deny.isSuccess;
  const writes = request.scopes.includes('crm:write');
  const options = [
    ...active.map((a) => ({ value: a.id, label: a.name })),
    { value: NEW_AGENT, label: t('agent.new') },
  ];
  const nameProblem = choice === NEW_AGENT && name.trim() === '';

  return (
    <Card className={styles['card']}>
      <p className={styles['lead']}>{t('asks', { workspace: me.workspace.name })}</p>
      <DescriptionList
        layout="stacked"
        items={[
          {
            key: 'client',
            term: t('client'),
            details: (
              <span className={styles['client']}>
                <strong>{request.clientName}</strong> <Badge tone="neutral">{t('toldByClient')}</Badge>
              </span>
            ),
          },
          { key: 'redirect', term: t('redirect'), details: <code>{request.redirectHost}</code> },
          {
            key: 'scopes',
            term: t('scopes.title'),
            details: (
              <ul className={styles['scopes']}>
                <li>{t('scopes.read')}</li>
                {writes && <li>{t('scopes.write')}</li>}
              </ul>
            ),
          },
        ]}
      />
      <p className={styles['hint']}>{t('toldByClientHint')}</p>
      <form
        className={styles['form']}
        onSubmit={(e) => {
          e.preventDefault();
          if (!nameProblem) approve.mutate();
        }}
      >
        {agents.isPending ? (
          <Skeleton shape="text" width="half" />
        ) : (
          <RadioGroup
            label={t('agent.label')}
            options={options}
            value={choice}
            onValueChange={setPicked}
            disabled={busy}
          />
        )}
        {agents.isError && <ErrorMessage error={agents.error} />}
        {choice === NEW_AGENT && (
          <FormField
            label={t('agent.name')}
            hint={t('agent.nameHint')}
            error={nameProblem ? t('agent.nameMissing') : undefined}
          >
            <TextInput
              name="agentName"
              maxLength={AGENT_NAME_MAX}
              value={name}
              disabled={busy}
              onChange={(e) => {
                setName(e.target.value);
              }}
            />
          </FormField>
        )}
        {approve.isError && (
          <ErrorMessage
            error={approve.error}
            messages={{
              agent_name_taken: t('errors.agent_name_taken'),
              agent_deactivated: t('errors.agent_deactivated'),
              oauth_request_not_found: t('errors.oauth_request_not_found'),
            }}
          />
        )}
        {deny.isError && (
          <ErrorMessage
            error={deny.error}
            messages={{ oauth_request_not_found: t('errors.oauth_request_not_found') }}
          />
        )}
        {(approve.isSuccess || deny.isSuccess) && <Notice>{t('returning')}</Notice>}
        <div className={styles['actions']}>
          <Button
            type="button"
            variant="secondary"
            disabled={busy}
            loading={deny.isPending}
            onClick={() => {
              deny.mutate();
            }}
          >
            {t('deny')}
          </Button>
          <Button type="submit" variant="primary" disabled={busy || nameProblem} loading={approve.isPending}>
            {t('approve')}
          </Button>
        </div>
      </form>
    </Card>
  );
}
