// docs/SPEC.md R-5.1.26 (docs/proposals/agents.md §3.8, §5 "Web"): the Insights feed shows the agents'
// insights of the switcher's line, new ones by default, each a card with its severity, title, agent, age,
// scope (linked to the record), its Markdown body rendered safely and set apart as the agent's words, and
// what it suggests. Accept turns the suggestions into proposals (R-3.13.8, docs/assumptions/agents.md#a7)
// and opens Approvals on the agent's proposals; Dismiss marks it dismissed; refusals are said in words.
// The body's Markdown can never yield a script, an event handler or a javascript: link (fast-check).
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';
import { renderToStaticMarkup } from 'react-dom/server';

import { fakeServer, json, LINE_A, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ANNA_ID } from '../contacts/fixtures';
import { NAV } from '../shell/nav';
import { SelectedLineContext } from '../shell/selectedLine';
import { INSIGHTS_PATH, scopePath, type Insight } from './api';
import { InsightMarkdown, linkHost } from './InsightMarkdown';
import { filtersOf, InsightsPage } from './InsightsPage';
import { routes } from './routes';

const AGENT_ID = '01900000-0000-7000-8000-0000000000a9';
const DEAL_ID = '01900000-0000-7000-8000-0000000000d9';

/** An insight about the whole workspace: no scopeId at all. */
function workspaceWide(over: Partial<Insight>): Insight {
  const whole = insight({ ...over, scopeType: 'workspace' });
  delete whole.scopeId;
  return whole;
}

function insight(over: Partial<Insight> = {}): Insight {
  return {
    id: '01900000-0000-7000-8000-0000000000e1',
    agentId: AGENT_ID,
    agentName: 'Triage',
    title: 'Anna has gone quiet',
    body: 'No reply since **May**. See [the thread](https://mail.example.com/t/1).\n\n<script>alert(1)</script>',
    businessLines: [LINE_A.id],
    scopeType: 'person',
    scopeId: ANNA_ID,
    severity: 'warning',
    status: 'new',
    suggestions: [
      {
        command: 'deal.move',
        input: { dealId: DEAL_ID, stageId: 's-2' },
        rationale: 'She asked for a call.',
      },
      { command: 'note.create', input: { body: 'x' } },
    ],
    proposalIds: [],
    createdAt: new Date(Date.now() - 2 * 3_600_000).toISOString(),
    version: 3,
    ...over,
  };
}

function server(insights: Insight[] = [insight()]): FakeServer {
  return fakeServer({
    'GET /v1/insights': json(200, { insights }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    'GET /v1/members': json(200, { members: [member('Olive', 'owner', undefined, 'user-olive')] }),
    [`GET /v1/people/${ANNA_ID}`]: json(200, { id: ANNA_ID, name: 'Anna Berg' }),
    'POST /v1/commands/insight.accept': json(200, {
      insight: { ...insight(), status: 'accepted' },
      proposals: [{ id: 'p1' }, { id: 'p2' }],
    }),
    'POST /v1/commands/insight.dismiss': json(200, { ...insight(), status: 'dismissed' }),
  });
}

function show(s: FakeServer = server(), { who = me(), path = '/insights', line = 'all' } = {}) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <InsightsPage me={who} />
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path },
  );
  return { s, user };
}

const card = async (title = 'Anna has gone quiet') => screen.findByRole('article', { name: title });

describe('Insights feed', () => {
  it('shows each insight as a card: severity, title, agent, age, scope, safe body and suggestions', async () => {
    const { s } = show(server(), { line: LINE_A.id });
    const c = await card();
    expect(within(c).getByText('Warning')).toBeInTheDocument();
    expect(within(c).getByText('By Triage, 2 hours ago')).toBeInTheDocument();
    // The scope links to the person's page, by name.
    expect(await within(c).findByRole('link', { name: 'Anna Berg' })).toHaveAttribute(
      'href',
      `/people/${ANNA_ID}`,
    );
    // The body: Markdown, the agent's words; the link opens apart and shows its host; HTML is text.
    expect(within(c).getByText('Written by Triage')).toBeInTheDocument();
    expect(within(c).getByText('May').tagName).toBe('STRONG');
    const link = within(c).getByRole('link', { name: 'the thread' });
    expect(link).toHaveAttribute('rel', 'noopener noreferrer nofollow');
    expect(link).toHaveAttribute('target', '_blank');
    expect(within(c).getByText('(mail.example.com)')).toBeInTheDocument();
    expect(c.querySelector('script')).toBeNull();
    expect(within(c).getByText('Suggests 2 changes')).toBeInTheDocument();
    expect(within(c).getByText('Move a deal to another stage')).toBeInTheDocument();
    expect(within(c).getByText('She asked for a call.')).toBeInTheDocument();
    // New ones of the switcher's line, by default.
    const query = s.to('GET /v1/insights')[0]?.query;
    expect(query?.get('status')).toBe('new');
    expect(query?.get('businessLine')).toBe(LINE_A.id);
    expect(query?.has('severity')).toBe(false);
  });

  it('accepts an insight with its version, then opens Approvals on the agent’s proposals', async () => {
    const { s, user } = show();
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Accept: Anna has gone quiet' }));
    expect(
      await screen.findByText('Insight accepted. Its 2 suggestions wait in Approvals.'),
    ).toBeInTheDocument();
    const sent = s.to('POST /v1/commands/insight.accept')[0];
    expect(sent?.body).toEqual({ insightId: insight().id });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
    await waitFor(() => {
      expect(window.location.pathname + window.location.search).toBe(`/approvals?agent=${AGENT_ID}`);
    });
  });

  // Regression (agents/12 e2e): in the browser the refetch after an accept drops the card from the New
  // feed before the mutation's callbacks ran, and a callback given to mutate never runs once its card has
  // unmounted, so neither the toast nor Approvals followed. Here the card unmounts (another status) while
  // the answer is still on its way.
  it('says the insight was accepted and opens Approvals although its card is gone by then', async () => {
    let answer: (r: Response) => void = () => undefined;
    const s = server();
    s.on('GET /v1/insights', (sent) =>
      json(200, { insights: sent.query.get('status') === 'dismissed' ? [] : [insight()] }),
    );
    s.on('POST /v1/commands/insight.accept', () => new Promise<Response>((resolve) => (answer = resolve)));
    const { user } = show(s);
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Accept: Anna has gone quiet' }));
    await user.click(screen.getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Dismissed' }));
    expect(await screen.findByRole('heading', { name: 'No insights match' })).toBeInTheDocument();
    answer(json(200, { insight: { ...insight(), status: 'accepted' }, proposals: [{ id: 'p1' }] }));
    expect(
      await screen.findByText('Insight accepted. Its suggestion waits in Approvals.'),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(window.location.pathname + window.location.search).toBe(`/approvals?agent=${AGENT_ID}`);
    });
  });

  // Regression: a slow accept pulled the person off the page they had gone to since.
  it('says the insight was accepted but stays on the page the person went to before the answer', async () => {
    let answer: (r: Response) => void = () => undefined;
    const s = server();
    s.on('POST /v1/commands/insight.accept', () => new Promise<Response>((resolve) => (answer = resolve)));
    const { user } = show(s);
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Accept: Anna has gone quiet' }));
    act(() => {
      window.history.pushState(null, '', '/deals/42');
    });
    answer(json(200, { insight: { ...insight(), status: 'accepted' }, proposals: [{ id: 'p1' }] }));
    expect(
      await screen.findByText('Insight accepted. Its suggestion waits in Approvals.'),
    ).toBeInTheDocument();
    expect(window.location.pathname).toBe('/deals/42');
  });

  it('says the insight was dismissed although its card is gone by then', async () => {
    let answer: (r: Response) => void = () => undefined;
    const s = server();
    s.on('GET /v1/insights', (sent) =>
      json(200, { insights: sent.query.get('status') === 'accepted' ? [] : [insight()] }),
    );
    s.on('POST /v1/commands/insight.dismiss', () => new Promise<Response>((resolve) => (answer = resolve)));
    const { user } = show(s);
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Dismiss: Anna has gone quiet' }));
    await user.click(screen.getByRole('combobox', { name: 'Status' }));
    await user.click(await screen.findByRole('option', { name: 'Accepted' }));
    expect(await screen.findByRole('heading', { name: 'No insights match' })).toBeInTheDocument();
    answer(json(200, { ...insight(), status: 'dismissed' }));
    expect(await screen.findByText('Insight dismissed')).toBeInTheDocument();
  });

  it('accepts an insight without suggestions as read, staying on the feed', async () => {
    const s = server([insight({ suggestions: [] })]);
    s.on(
      'POST /v1/commands/insight.accept',
      json(200, { insight: { ...insight(), status: 'accepted' }, proposals: [] }),
    );
    const { user } = show(s);
    const c = await card();
    expect(within(c).queryByText(/^Suggests/)).not.toBeInTheDocument();
    await user.click(within(c).getByRole('button', { name: 'Accept: Anna has gone quiet' }));
    expect(await screen.findByText('Insight accepted')).toBeInTheDocument();
    expect(window.location.pathname).toBe('/insights');
  });

  it('dismisses an insight with its version', async () => {
    const { s, user } = show();
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Dismiss: Anna has gone quiet' }));
    expect(await screen.findByText('Insight dismissed')).toBeInTheDocument();
    const sent = s.to('POST /v1/commands/insight.dismiss')[0];
    expect(sent?.body).toEqual({ insightId: insight().id });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
  });

  it.each([
    ['insight_not_new', 409, 'Someone has accepted or dismissed that insight in the meantime.'],
    [
      'agent_deactivated',
      409,
      "The agent that posted it has been deactivated, so its suggestions can't become proposals.",
    ],
    ['invalid_suggestion', 422, 'One of its suggestions would no longer run, so nothing was proposed.'],
    ['version_conflict', 409, 'That insight changed in the meantime. Look at it again.'],
  ])('says a refusal (%s) on the card', async (code, status, text) => {
    const s = server();
    s.on('POST /v1/commands/insight.accept', problem(status, code));
    const { user } = show(s);
    const c = await card();
    await user.click(within(c).getByRole('button', { name: 'Accept: Anna has gone quiet' }));
    expect(await within(c).findByRole('alert')).toHaveTextContent(text);
    expect(window.location.pathname).toBe('/insights');
  });

  it('says who decided an insight and when, and links an accepted one’s proposals', async () => {
    const decided = insight({
      status: 'accepted',
      decidedBy: 'user-olive',
      decidedAt: '2026-12-10T10:00:00Z',
      proposalIds: ['p1'],
    });
    show(server([decided]), { path: '/insights?status=any' });
    const c = await card();
    expect(await within(c).findByText('Accepted by Olive on Dec 10, 2026')).toBeInTheDocument();
    expect(within(c).getByRole('link', { name: 'See its proposals in Approvals' })).toHaveAttribute(
      'href',
      `/approvals?agent=${AGENT_ID}`,
    );
    expect(within(c).queryByRole('button', { name: /^Accept/ })).not.toBeInTheDocument();
  });

  it('links a deal scope to the deal and names a workspace scope without a link', async () => {
    show(
      server([
        insight({ id: 'i-deal', title: 'Stuck deal', scopeType: 'deal', scopeId: DEAL_ID }),
        workspaceWide({ id: 'i-ws', title: 'Pipeline health' }),
      ]),
    );
    const deal = await card('Stuck deal');
    expect(within(deal).getByRole('link', { name: 'Deal' })).toHaveAttribute('href', `/deals/${DEAL_ID}`);
    const ws = await card('Pipeline health');
    expect(within(ws).getByText('Whole workspace')).toBeInTheDocument();
  });

  it('keeps its filters in the address and asks for what they say', async () => {
    const { s, user } = show(server([]), { path: '/insights?status=any&severity=critical' });
    expect(await screen.findByRole('heading', { name: 'No insights match' })).toBeInTheDocument();
    const query = s.to('GET /v1/insights')[0]?.query;
    expect(query?.has('status')).toBe(false);
    expect(query?.get('severity')).toBe('critical');
    await user.click(screen.getByRole('combobox', { name: 'Severity' }));
    await user.click(await screen.findByRole('option', { name: 'Any severity' }));
    await waitFor(() => {
      expect(window.location.search).toBe('?status=any');
    });
  });

  it('explains what agents post, linking owners and admins to connecting one', async () => {
    show(server([]));
    expect(await screen.findByRole('heading', { name: 'No new insights' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Connect an agent' })).toHaveAttribute(
      'href',
      '/settings/agents',
    );
  });

  it('offers members no link to connect an agent', async () => {
    show(server([]), { who: me('member') });
    expect(await screen.findByRole('heading', { name: 'No new insights' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Connect an agent' })).not.toBeInTheDocument();
  });

  it('says why the feed could not be read', async () => {
    const s = server();
    s.on('GET /v1/insights', problem(500, 'internal', { traceId: 'trace-1' }));
    show(s);
    expect(await screen.findByRole('alert')).toHaveTextContent('trace-1');
  });
});

describe('filtersOf', () => {
  it.each([
    ['', { status: 'new', severity: undefined }],
    ['?status=any', { status: undefined, severity: undefined }],
    ['?status=dismissed&severity=info', { status: 'dismissed', severity: 'info' }],
    ['?status=bogus&severity=bogus', { status: 'new', severity: undefined }],
  ])('%s', (search, want) => {
    expect(filtersOf(new URLSearchParams(search))).toEqual(want);
  });
});

describe('paths', () => {
  it('the route, the navigation and the links agree on /insights', () => {
    expect(routes.map((r) => r.path)).toEqual([INSIGHTS_PATH]);
    expect(NAV.map((p) => p.to)).toContain(INSIGHTS_PATH);
  });

  it('links only scopes that have a page', () => {
    expect(scopePath({ scopeType: 'organisation', scopeId: 'o1' })).toBe('/organisations/o1');
    expect(scopePath({ scopeType: 'lead', scopeId: 'l1' })).toBeNull();
    expect(scopePath({ scopeType: 'pipeline', scopeId: 'p1' })).toBeNull();
    expect(scopePath({ scopeType: 'workspace' })).toBeNull();
  });

  it('names a link’s host, or a mail link’s address', () => {
    expect(linkHost('https://evil.example.org/x?y=1')).toBe('evil.example.org');
    expect(linkHost('mailto:anna%40example.com?subject=hi')).toBe('anna@example.com');
    expect(linkHost('not a url')).toBe('');
  });
});

// R-5.1.26: whatever an agent writes, the body renders no script, no event handler and no link that runs
// code; only http(s) and mailto links survive, each opening apart without the opener.
describe('InsightMarkdown', () => {
  const pieces = fc.constantFrom(
    '<script>alert(1)</script>',
    '<img src=x onerror=alert(1)>',
    '<a href="javascript:alert(1)">x</a>',
    '[x](javascript:alert(1))',
    '[x](JaVaScRiPt:alert(1))',
    '[x](  javascript:alert(1))',
    '[x](data:text/html;base64,PHNjcmlwdD4=)',
    '[x](vbscript:msgbox(1))',
    '![i](https://example.com/i.png)',
    '<div onclick="alert(1)">x</div>',
    '<svg onload=alert(1)>',
    '<iframe src="https://example.com"></iframe>',
    '[ok](https://example.com/a)',
    '[mail](mailto:a@example.com)',
    '<https://example.com>',
    '**bold** _it_ `code`',
    '\n\n',
    '> quote',
    '- item',
  );
  const text = fc.array(fc.oneof(pieces, fc.string()), { maxLength: 12 }).map((parts) => parts.join(' '));

  it('never yields a script, an event handler attribute or a javascript: link', () => {
    fc.assert(
      fc.property(text, (md) => {
        const html = renderToStaticMarkup(<InsightMarkdown text={md} />);
        expect(html).not.toMatch(/<script/i);
        expect(html).not.toMatch(/<(img|iframe|svg|object|embed)\b/i);
        expect(html).not.toMatch(/<[a-z][^>]*\son[a-z]+\s*=/i);
        for (const [, href] of html.matchAll(/href="([^"]*)"/g)) {
          expect(href).toMatch(/^(https?:|mailto:)/i);
        }
        for (const anchor of html.match(/<a\b[^>]*>/g) ?? []) {
          expect(anchor).toContain('rel="noopener noreferrer nofollow"');
        }
      }),
    );
  });
});
