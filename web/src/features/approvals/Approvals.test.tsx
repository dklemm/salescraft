// docs/SPEC.md R-5.1.24 (docs/proposals/agents.md §3.8, §5 "Web"): the Approvals queue lists the agents'
// proposals pending first, each with its agent, the command in words, its record, its rationale quoted
// as the agent's, its age and expiry; the panel beside it previews the change field by field (or the
// input, for a command without changes); `j`/`k` move, `a` approves, `r` rejects with an optional reason,
// `x` selects and `Shift+A` approves the selection one command at a time, each refusal said on its row.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import type { Me } from '../../api/client';
import approvalsWords from '../../i18n/locales/en-US/approvals.json';
import { fakeServer, json, LINE_A, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import { ToastProvider } from '../../ui/overlay';
import {
  APPROVALS_PATH,
  approvalsPath,
  approveEach,
  decidable,
  inputFields,
  previewChanges,
  recordOf,
  type ListedProposal,
} from './api';
import { filtersOf, ApprovalsPage } from './ApprovalsPage';
import { AGENT_ID, DEAL_ID, full, listed } from './fixtures';

// The API contract, read from disk: a `?raw` import of a file outside web/ goes through Vite's
// dev-server access check, which refused it once the contract changed.
const openapi = readFileSync(join(process.cwd(), '../api/openapi.yaml'), 'utf8');

const MOVE = listed({ id: 'p-move' });
const WIN = listed({
  id: 'p-win',
  command: 'deal.win',
  rationale: '',
  createdAt: new Date(Date.now() - 30 * 60_000).toISOString(),
  preview: { entities: [{ type: 'deal', id: DEAL_ID }], result: { id: DEAL_ID } },
  inputSummary: { dealId: DEAL_ID },
});
const MERGE = listed({
  id: 'p-merge',
  command: 'person.merge',
  rationale: 'Same email address.',
  preview: {
    entities: [{ type: 'person', id: 'person-1', name: 'Ada Lovelace' }],
    result: { id: 'person-1' },
  },
  inputSummary: { personId: 'person-1', duplicateId: 'person-2' },
});

function server(proposals: ListedProposal[] = [MOVE, WIN, MERGE]): FakeServer {
  const s = fakeServer({
    'GET /v1/proposals': json(200, { proposals }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    'GET /v1/members': json(200, { members: [member('Olive', 'owner', undefined, 'user-olive')] }),
    'POST /v1/commands/proposal.approve': json(200, {
      proposal: { ...full(MOVE), status: 'approved' },
      result: {},
    }),
    'POST /v1/commands/proposal.reject': json(200, { ...full(MOVE), status: 'rejected' }),
  });
  for (const p of proposals) s.on(`GET /v1/proposals/${p.id}`, json(200, full(p)));
  return s;
}

function show(
  s: FakeServer = server(),
  { who = me(), path = '/approvals' }: { who?: Me; path?: string } = {},
) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <ToastProvider>
      <CommandProvider apple={false}>
        <ApprovalsPage me={who} />
      </CommandProvider>
    </ToastProvider>,
    s.api,
    { path },
  );
  return { s, user };
}

async function rows() {
  const list = await screen.findByRole('list', { name: 'Proposals' });
  return within(list).getAllByRole('listitem');
}

const row = async (index: number) => {
  const all = await rows();
  const found = all[index];
  if (found === undefined) throw new Error(`no row ${String(index)}`);
  return found;
};

function toasts() {
  return within(screen.getByRole('region', { name: 'Notifications (F8)' }))
    .queryAllByRole('listitem')
    .map((t) => t.textContent);
}

describe('the Approvals queue', () => {
  it('lists the pending proposals with their agent, command, record, rationale, age and expiry', async () => {
    const { s } = show();
    expect(await screen.findByRole('heading', { level: 1, name: 'Approvals' })).toBeInTheDocument();
    const first = await row(0);
    expect(within(first).getByRole('button', { name: 'Move a deal to another stage' })).toBeInTheDocument();
    expect(first).toHaveTextContent('By Triage');
    expect(within(first).getByRole('link', { name: 'Deal' })).toHaveAttribute('href', `/deals/${DEAL_ID}`);
    expect(first).toHaveTextContent('Proposed 2 hours ago');
    expect(first).toHaveTextContent('Expires in 6 days');
    // The rationale is the agent's own text, quoted and marked as such.
    const quote = within(first).getByRole('figure');
    expect(quote).toHaveTextContent('The customer signed the proposal yesterday.');
    expect(quote).toHaveTextContent('Written by Triage (agent)');
    // A person's record is named, linked to their page.
    expect(within(await row(2)).getByRole('link', { name: 'Person: Ada Lovelace' })).toHaveAttribute(
      'href',
      '/people/person-1',
    );
    // The queue opens on the pending ones (the server puts them oldest first).
    expect(s.to('GET /v1/proposals')[0]?.query.get('status')).toBe('pending');
  });

  it('previews the current proposal field by field, or its input when it changes no fields', async () => {
    const { user } = show();
    await user.click(within(await row(0)).getByRole('button', { name: 'Move a deal to another stage' }));
    const panel = screen.getByRole('complementary', { name: 'Proposal' });
    expect(within(panel).getByRole('heading', { name: 'Move a deal to another stage' })).toBeInTheDocument();
    const changes = within(panel).getByRole('list', { name: /change/i });
    expect(changes).toHaveTextContent('Old title');
    expect(changes).toHaveTextContent('New title');
    await user.click(within(await row(2)).getByRole('button', { name: 'Merge two people' }));
    const merge = screen.getByRole('complementary', { name: 'Proposal' });
    expect(await within(merge).findByText('duplicateId')).toBeInTheDocument();
    expect(within(merge).getByText('person-2')).toBeInTheDocument();
    // A proposal without a rationale says so.
    await user.click(within(await row(1)).getByRole('button', { name: 'Mark a deal as won' }));
    expect(screen.getByRole('complementary', { name: 'Proposal' })).toHaveTextContent(
      'The agent gave no reason.',
    );
  });

  it('triages with the keyboard: j and k move, a approves, r rejects with a reason', async () => {
    const { s, user } = show();
    await rows();
    await user.keyboard('j');
    expect(screen.getByRole('button', { name: 'Move a deal to another stage' })).toHaveFocus();
    await user.keyboard('jj');
    expect(screen.getByRole('button', { name: 'Merge two people' })).toHaveFocus();
    await user.keyboard('k');
    expect(screen.getByRole('button', { name: 'Mark a deal as won' })).toHaveFocus();
    await user.keyboard('a');
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.approve').map((r) => r.body)).toEqual([
        { proposalId: 'p-win' },
      ]);
    });
    expect(await screen.findByText('Approved: Mark a deal as won')).toBeInTheDocument();
    await user.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Reject: Mark a deal as won' });
    expect(dialog).toHaveTextContent('Triage can read the reason you give.');
    await user.type(within(dialog).getByRole('textbox', { name: 'Reason' }), 'Not signed yet');
    await user.click(within(dialog).getByRole('button', { name: 'Reject proposal' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.reject').map((r) => r.body)).toEqual([
        { proposalId: 'p-win', reason: 'Not signed yet' },
      ]);
    });
    await waitFor(() => {
      expect(toasts()).toContain('Rejected: Mark a deal as won');
    });
  });

  it('rejects without a reason when none is given', async () => {
    const { s, user } = show();
    await user.click(
      within(await row(0)).getByRole('button', { name: 'Reject: Move a deal to another stage' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'Reject: Move a deal to another stage' });
    await user.click(within(dialog).getByRole('button', { name: 'Reject proposal' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.reject').map((r) => r.body)).toEqual([
        { proposalId: 'p-move' },
      ]);
    });
  });

  it('approves a selection one command at a time and says each refusal on its row', async () => {
    const s = server();
    s.on('POST /v1/commands/proposal.approve', (sent) =>
      (sent.body as { proposalId: string }).proposalId === 'p-win'
        ? problem(409, 'version_conflict')
        : json(200, { proposal: full(MOVE), result: {} }),
    );
    const { user } = show(s);
    await rows();
    await user.keyboard('jx');
    await user.click(within(await row(1)).getByRole('checkbox'));
    await user.click(within(await row(2)).getByRole('checkbox'));
    expect(screen.getByRole('region', { name: 'Selected proposals' })).toHaveTextContent('3 selected');
    await user.keyboard('{Shift>}A{/Shift}');
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.approve').map((r) => r.body)).toEqual([
        { proposalId: 'p-move' },
        { proposalId: 'p-win' },
        { proposalId: 'p-merge' },
      ]);
    });
    expect(
      await within(await row(1)).findByText(
        'Changed since proposed: the record was edited after the agent proposed this.',
      ),
    ).toBeInTheDocument();
    expect(within(await row(0)).getByText('Approved')).toBeInTheDocument();
    await waitFor(() => {
      expect(toasts()).toContain('2 of 3 approved. The others say why on their rows.');
    });
    // The refused one stays selected, to try again.
    expect(screen.getByRole('region', { name: 'Selected proposals' })).toHaveTextContent('1 selected');
  });

  // Review finding web-agents#1: the pending list read again after each approval drops the decided
  // proposals, the refused one included; its refusal is still said, and the bar counts what is listed.
  it('says a refusal whose proposal left the list, and counts only the listed ones as selected', async () => {
    const s = server();
    s.on('POST /v1/commands/proposal.approve', (sent) => {
      const id = (sent.body as { proposalId: string }).proposalId;
      // Someone else decided p-win first; once decided, neither is pending any more.
      s.on('GET /v1/proposals', json(200, { proposals: [MERGE] }));
      return id === 'p-win'
        ? problem(409, 'proposal_not_pending')
        : json(200, { proposal: { ...full(MOVE), status: 'approved' }, result: {} });
    });
    const { user } = show(s);
    await rows();
    await user.click(within(await row(0)).getByRole('checkbox'));
    await user.click(within(await row(1)).getByRole('checkbox'));
    await user.keyboard('{Shift>}A{/Shift}');
    await waitFor(() => {
      expect(toasts()).toContain('1 of 2 approved. The others say why on their rows.');
    });
    await waitFor(async () => {
      expect(await rows()).toHaveLength(1);
    });
    const bulk = screen.getByRole('region', { name: 'Selected proposals' });
    expect(within(bulk).getByRole('alert')).toHaveTextContent('Someone already decided this proposal.');
    expect(bulk).toHaveTextContent('Mark a deal as won');
    expect(bulk).not.toHaveTextContent('selected');
    expect(within(bulk).queryByRole('button', { name: /^Approve/ })).toBeNull();
    await user.click(within(bulk).getByRole('button', { name: 'Clear selection' }));
    expect(screen.queryByRole('region', { name: 'Selected proposals' })).toBeNull();
  });

  it('no longer counts a selected proposal once it is approved on its own', async () => {
    const s = server();
    s.on('POST /v1/commands/proposal.approve', () => {
      s.on('GET /v1/proposals', json(200, { proposals: [WIN, MERGE] }));
      return json(200, { proposal: { ...full(MOVE), status: 'approved' }, result: {} });
    });
    const { user } = show(s);
    await rows();
    await user.click(within(await row(0)).getByRole('checkbox'));
    expect(screen.getByRole('region', { name: 'Selected proposals' })).toHaveTextContent('1 selected');
    await user.click(
      within(await row(0)).getByRole('button', { name: 'Approve: Move a deal to another stage' }),
    );
    await waitFor(async () => {
      expect(await rows()).toHaveLength(2);
    });
    expect(screen.queryByRole('region', { name: 'Selected proposals' })).toBeNull();
  });

  it('says a refused rejection in the dialog, which stays open', async () => {
    const s = server();
    s.on('POST /v1/commands/proposal.reject', problem(409, 'proposal_not_pending'));
    const { user } = show(s);
    await user.click(
      within(await row(0)).getByRole('button', { name: 'Reject: Move a deal to another stage' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'Reject: Move a deal to another stage' });
    await user.click(within(dialog).getByRole('button', { name: 'Reject proposal' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Someone already decided this proposal.',
    );
    expect(screen.getByRole('dialog', { name: 'Reject: Move a deal to another stage' })).toBeVisible();
    expect(toasts().some((t) => t.startsWith('Rejected:'))).toBe(false);
  });

  it('says a refusal to approve in its own words', async () => {
    const s = server();
    s.on('POST /v1/commands/proposal.approve', problem(409, 'proposal_expired'));
    const { user } = show(s);
    await user.click(
      within(await row(0)).getByRole('button', { name: 'Approve: Move a deal to another stage' }),
    );
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This proposal has expired. The agent has to propose it again.',
    );
  });

  it('says a refused single approval even after a selection was approved in full', async () => {
    const s = server();
    const { user } = show(s);
    await rows();
    await user.click(within(await row(0)).getByRole('checkbox'));
    await user.click(within(await row(1)).getByRole('checkbox'));
    await user.keyboard('{Shift>}A{/Shift}');
    await waitFor(() => {
      expect(toasts()).toContain('2 proposals approved');
    });
    expect(screen.queryByRole('region', { name: 'Selected proposals' })).toBeNull();
    s.on('POST /v1/commands/proposal.approve', problem(409, 'proposal_expired'));
    await user.click(within(await row(2)).getByRole('button', { name: 'Approve: Merge two people' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This proposal has expired. The agent has to propose it again.',
    );
  });

  it('sends one approval when a is pressed again before the answer, and says it was approved', async () => {
    const s = server();
    let answer: (r: Response) => void = () => undefined;
    s.on(
      'POST /v1/commands/proposal.approve',
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    const { user } = show(s);
    await rows();
    await user.keyboard('j');
    await user.keyboard('a');
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.approve')).toHaveLength(1);
    });
    await user.keyboard('a');
    // Nor may x select, or r reject, the proposal being approved meanwhile.
    await user.keyboard('x');
    expect(screen.queryByRole('region', { name: 'Selected proposals' })).toBeNull();
    answer(json(200, { proposal: { ...full(MOVE), status: 'approved' }, result: {} }));
    await waitFor(() => {
      expect(toasts()).toContain('Approved: Move a deal to another stage');
    });
    expect(s.to('POST /v1/commands/proposal.approve')).toHaveLength(1);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('approves only the selected proposals that may still be decided, as its button counts', async () => {
    const s = server();
    const { user } = show(s, { path: '/approvals?status=any' });
    await rows();
    await user.click(within(await row(0)).getByRole('checkbox'));
    await user.click(within(await row(1)).getByRole('checkbox'));
    // While they are selected, the second expires (the list is read again after approving the third).
    s.on('GET /v1/proposals', json(200, { proposals: [MOVE, { ...WIN, status: 'expired' }, MERGE] }));
    await user.click(within(await row(2)).getByRole('button', { name: 'Approve: Merge two people' }));
    const bulk = screen.getByRole('region', { name: 'Selected proposals' });
    expect(await within(bulk).findByRole('button', { name: 'Approve 1 proposal' })).toBeInTheDocument();
    await user.keyboard('{Shift>}A{/Shift}');
    await waitFor(() => {
      expect(toasts()).toContain('1 proposal approved');
    });
    expect(s.to('POST /v1/commands/proposal.approve').map((r) => r.body)).toEqual([
      { proposalId: 'p-merge' },
      { proposalId: 'p-move' },
    ]);
  });

  it('keeps the proposals read when the next page cannot be read', async () => {
    const s = server();
    s.on('GET /v1/proposals', (sent) =>
      sent.query.get('cursor') === null
        ? json(200, { proposals: [MOVE, WIN], nextCursor: 'c2' })
        : problem(500, 'internal'),
    );
    const { user } = show(s);
    expect(await rows()).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: 'Show more' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(s.to('GET /v1/proposals').at(-1)?.query.get('cursor')).toBe('c2');
    expect(await rows()).toHaveLength(2);
  });

  it('filters by status, agent, line and action, kept in the address', async () => {
    const { s, user } = show(server(), { path: `/approvals?status=any&agent=${AGENT_ID}&line=${LINE_A.id}` });
    await rows();
    const query = s.to('GET /v1/proposals')[0]?.query;
    expect(query?.get('status')).toBeNull();
    expect(query?.get('agent')).toBe(AGENT_ID);
    expect(query?.get('businessLine')).toBe(LINE_A.id);
    await user.click(screen.getByRole('combobox', { name: 'Action' }));
    await user.click(await screen.findByRole('option', { name: 'Merge two people' }));
    await waitFor(() => {
      expect(s.to('GET /v1/proposals').at(-1)?.query.get('command')).toBe('person.merge');
    });
    expect(window.location.search).toContain('command=person.merge');
  });

  it('shows decided proposals with their status and offers nothing to decide', async () => {
    const approved = listed({
      id: 'p-done',
      status: 'approved',
      decidedBy: 'user-olive',
      decidedAt: new Date().toISOString(),
    });
    const { user } = show(server([approved]), { path: '/approvals?status=approved' });
    const only = await row(0);
    expect(within(only).getByText('Approved')).toBeInTheDocument();
    expect(within(only).queryByRole('button', { name: /^Approve/ })).toBeNull();
    expect(within(only).queryByRole('checkbox')).toBeNull();
    await user.click(within(only).getByRole('button', { name: 'Move a deal to another stage' }));
    const panel = screen.getByRole('complementary', { name: 'Proposal' });
    expect(await within(panel).findByText(/^Olive, /)).toBeInTheDocument();
  });

  it('says nothing is waiting, and offers owners and admins the way to connect an agent', async () => {
    show(server([]));
    expect(await screen.findByRole('heading', { name: 'Nothing waiting' })).toBeInTheDocument();
    expect(screen.getByText("Agents' proposals appear here.")).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Connect an agent' })).toHaveAttribute(
      'href',
      '/settings/agents',
    );
  });

  it('does not offer members the agent settings', async () => {
    show(server([]), { who: me('member') });
    expect(await screen.findByRole('heading', { name: 'Nothing waiting' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Connect an agent' })).toBeNull();
  });

  it('is written in the reader’s language', async () => {
    const s = server();
    const user = userEvent.setup({ delay: null });
    renderWith(
      <ToastProvider>
        <CommandProvider apple={false}>
          <ApprovalsPage me={me()} />
        </CommandProvider>
      </ToastProvider>,
      s.api,
      { path: '/approvals', locale: 'de-DE' },
    );
    expect(await screen.findByRole('heading', { level: 1, name: 'Freigaben' })).toBeInTheDocument();
    expect(
      await screen.findByRole('button', { name: 'Verkaufschance in eine andere Phase verschieben' }),
    ).toBeInTheDocument();
    await user.keyboard('j');
    expect(screen.getByRole('complementary', { name: 'Vorschlag' })).toBeInTheDocument();
  });
});

describe('the queue’s pure pieces', () => {
  it('reads the filters from the address, pending unless another status is chosen', () => {
    expect(filtersOf(new URLSearchParams(''))).toEqual({
      status: 'pending',
      agent: undefined,
      businessLine: undefined,
      command: undefined,
    });
    expect(filtersOf(new URLSearchParams('status=any')).status).toBeUndefined();
    expect(filtersOf(new URLSearchParams('status=rejected&line=l1&command=deal.move&agent=a'))).toEqual({
      status: 'rejected',
      agent: 'a',
      businessLine: 'l1',
      command: 'deal.move',
    });
    fc.assert(
      fc.property(fc.string(), (status) => {
        const got = filtersOf(new URLSearchParams({ status })).status;
        expect([undefined, 'pending', 'approved', 'rejected', 'expired']).toContain(got);
      }),
    );
  });

  it('links to the queue filtered as the queue reads its filters', () => {
    expect(approvalsPath()).toBe('/approvals');
    fc.assert(
      fc.property(
        fc.option(fc.string({ minLength: 1 }), { nil: undefined }),
        fc.option(fc.string({ minLength: 1 }), { nil: undefined }),
        (agent, line) => {
          const url = new URL(approvalsPath({ agent, line }), 'https://crm.example');
          expect(url.pathname).toBe(APPROVALS_PATH);
          const filters = filtersOf(url.searchParams);
          expect(filters.agent).toBe(agent);
          expect(filters.businessLine).toBe(line);
        },
      ),
    );
  });

  it('decides only pending proposals before their expiry', () => {
    const now = new Date('2026-12-16T12:00:00Z');
    expect(decidable({ status: 'pending', expiresAt: '2026-12-16T12:00:01Z' }, now)).toBe(true);
    expect(decidable({ status: 'pending', expiresAt: '2026-12-16T12:00:00Z' }, now)).toBe(false);
    expect(decidable({ status: 'approved', expiresAt: '2027-01-01T00:00:00Z' }, now)).toBe(false);
  });

  it('finds the changes of a preview, and none in anything else', () => {
    expect(previewChanges({ changes: [{ field: 'stageId', from: 'a', to: 'b' }] })).toEqual([
      { field: 'stageId', from: 'a', to: 'b' },
    ]);
    fc.assert(
      fc.property(fc.anything(), (result) => {
        const got = previewChanges(result);
        if (got !== null) {
          expect(got.length).toBeGreaterThan(0);
          for (const c of got) expect(typeof c.field).toBe('string');
        }
      }),
    );
    expect(previewChanges({ changes: [] })).toBeNull();
    expect(previewChanges({ changes: [{ field: 1 }] })).toBeNull();
  });

  it('links a proposal to its deal first, then its person, organisation or lead', () => {
    expect(
      recordOf([
        { type: 'person', id: 'p' },
        { type: 'deal', id: 'd' },
      ])?.id,
    ).toBe('d');
    expect(recordOf([{ type: 'stage', id: 's' }])).toBeNull();
    expect(recordOf([{ type: 'lead', id: 'l' }])?.type).toBe('lead');
  });

  it('shows an input’s fields as text, strings as they are', () => {
    expect(inputFields({ dealId: 'd', amount: 5, tags: ['a'] })).toEqual([
      { name: 'dealId', text: 'd' },
      { name: 'amount', text: '5' },
      { name: 'tags', text: '["a"]' },
    ]);
    fc.assert(
      fc.property(fc.anything(), (input) => {
        for (const f of inputFields(input)) expect(typeof f.text).toBe('string');
      }),
    );
  });

  it('approves each proposal of a selection once, in order, whatever the others answer', async () => {
    await fc.assert(
      fc.asyncProperty(
        fc.uniqueArray(fc.string(), { maxLength: 8 }),
        fc.array(fc.boolean()),
        async (ids, fails) => {
          const called: string[] = [];
          const seen: number[] = [];
          const outcomes = await approveEach(
            ids,
            (id) => {
              called.push(id);
              return fails[called.length - 1] === true ? Promise.reject(new Error(id)) : Promise.resolve();
            },
            (done) => {
              seen.push(done);
            },
          );
          expect(called).toEqual(ids);
          expect(seen).toEqual(ids.map((_, i) => i + 1));
          expect([...outcomes.keys()]).toEqual(ids);
          ids.forEach((id, i) => {
            expect(outcomes.get(id)?.kind).toBe(fails[i] === true ? 'failed' : 'approved');
          });
        },
      ),
    );
  });

  it('has words for every command a proposal or a record’s audit trail can show (R-3.13.1, R-5.1.11, R-5.1.24)', () => {
    // The API's `/v1/commands/<name>` operations with `x-permission: data` (the policy table's commands,
    // which an agent may be made to propose) or `x-permission: review` (accepting an insight, approving a
    // proposal), as api/openapi.yaml, generated from the server's commands, marks them; and
    // proposal.create, which an agent's proposal records without a route of its own. The commands that
    // change only the workspace's settings, members or agents name no record, so neither the approvals
    // queue nor an audit trail shows them.
    const data = new Set<string>(['proposal.create']);
    let command: string | null = null;
    for (const line of openapi.split('\n')) {
      const path = /^ {2}(\/\S+):$/.exec(line);
      if (path !== null) command = /^\/v1\/commands\/(.+)$/.exec(path[1] ?? '')?.[1] ?? null;
      else if (command !== null && /^x-permission: (data|review)$/.test(line.trim())) data.add(command);
    }
    expect(data.has('deal.move')).toBe(true);
    expect(data.has('proposal.approve')).toBe(true);
    expect(data.has('agent.create')).toBe(false);
    const words: { commands: Partial<Record<string, Partial<Record<string, string>>>> } = approvalsWords;
    const missing = [...data].filter((c) => {
      const [kind = '', verb = ''] = c.split('.');
      return typeof words.commands[kind]?.[verb] !== 'string';
    });
    expect(missing).toEqual([]);
  });
});
