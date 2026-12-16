// docs/SPEC.md R-5.1.15 (docs/proposals/crm-core.md §3.5): Today is the home page: a welcome, the
// first-run checklist while the workspace has no pipeline, person or deal the reader can see (each step
// with the button that does it; inviting the team and the palette, carried over from the earlier
// getting-started page), and the reader's day for the line the switcher shows (R-3.7.8): overdue and
// today's activities, ticked off in place through "Schedule the next one?" (R-3.7.4), deals without a
// next activity and rotting deals.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Me, Schemas } from '../../api/client';
import type { Locale } from '../../i18n/locales';
import { fakeServer, json, LINE_A, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import { ToastProvider } from '../../ui/overlay';
import { ANNA_ID, MEMBERS, person, withOverrides, type Overrides } from '../contacts/fixtures';
import { ACME, ACME_DEAL, GLOBEX, pipeline } from '../deals/fixtures';
import { QuickAddProvider } from '../search/QuickAdd';
import { SelectedLineContext } from '../shell/selectedLine';
import { listed } from '../approvals/fixtures';
import { Today } from './Today';

function activity(extra: Overrides<Schemas['Activity']> = {}): Schemas['Activity'] {
  return withOverrides(
    {
      id: 'act-1',
      type: 'call',
      subject: 'Call Anna back',
      body: '',
      dueDate: '2026-12-10',
      due: 'overdue',
      done: false,
      assigneeId: 'user-olive',
      personId: ANNA_ID,
      version: 3,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: { kind: 'user', id: 'user-olive' },
    } satisfies Schemas['Activity'],
    extra,
  );
}

const OVERDUE = activity();
const DUE = activity({
  id: 'act-2',
  type: 'meeting',
  subject: 'Acme workshop',
  due: 'today',
  dueDate: undefined,
  dueAt: '2026-12-15T15:00:00Z',
  personId: undefined,
  dealId: ACME_DEAL,
  businessLineId: LINE_A.id,
});
const IDLE = { ...GLOBEX, rotting: true, idleDays: 21 };
const NO_NEXT = withOverrides(ACME, { nextActivity: undefined, nextActivityMissing: true });

const DAY = { overdue: [OVERDUE], today: [DUE], dealsWithoutNextActivity: [NO_NEXT], rottingDeals: [IDLE] };
const EMPTY_DAY = { overdue: [], today: [], dealsWithoutNextActivity: [], rottingDeals: [] };

interface Workspace {
  day?: unknown;
  pipelines?: unknown[];
  people?: unknown[];
  deals?: unknown[];
  members?: unknown[];
  invites?: unknown[];
}

/** A workspace with a pipeline, a person and a deal (no checklist) unless told otherwise. */
function server({
  day = DAY,
  pipelines = [pipeline()],
  people = [person()],
  deals = [ACME],
  members = MEMBERS,
  invites = [],
}: Workspace = {}): FakeServer {
  return fakeServer({
    'GET /v1/today': json(200, day),
    'GET /v1/pipelines': json(200, { pipelines }),
    'GET /v1/people': json(200, { people }),
    'GET /v1/deals': json(200, { deals }),
    'GET /v1/members': json(200, { members }),
    'GET /v1/invites': json(200, { invites }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A] }),
    'GET /v1/activity-types': json(200, { activityTypes: [{ key: 'call', builtIn: true }] }),
    'GET /v1/currencies': json(200, { currencies: [{ code: 'EUR', exponent: 2 }] }),
    'GET /v1/custom-fields': json(200, { customFields: [] }),
    'POST /v1/commands/activity.complete': json(200, { ...OVERDUE, done: true, due: 'done' }),
    // The agent panels (R-5.1.15): nothing waiting, nothing new, unless a test says otherwise.
    'GET /v1/proposals': json(200, { proposals: [] }),
    'GET /v1/insights': json(200, { insights: [] }),
  });
}

interface Shown {
  who?: Me;
  line?: string;
  locale?: Locale;
}

function show(s: FakeServer, { who = me(), line = 'all', locale = 'en-US' }: Shown = {}) {
  const user = userEvent.setup();
  const result = renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <CommandProvider apple={false}>
          <QuickAddProvider me={who}>
            <Today me={who} />
          </QuickAddProvider>
        </CommandProvider>
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { locale },
  );
  return { user, ...result };
}

const section = (name: string) => screen.getByRole('region', { name: new RegExp(`^${name}`) });
const checklist = () => screen.queryByRole('heading', { level: 2, name: 'Getting started' });

function stepTitles(): string[] {
  const card = checklist()?.parentElement;
  if (card === null || card === undefined) throw new Error('no checklist');
  return within(within(card).getByRole('list'))
    .getAllByRole('listitem')
    .map((s) => within(s).getByRole('heading', { level: 3 }).textContent);
}

describe('Today', () => {
  it('welcomes the reader and lists their day', async () => {
    const s = server();
    show(s);
    expect(screen.getByRole('heading', { level: 1, name: 'Welcome, Olive Owner' })).toBeInTheDocument();
    const overdue = await screen.findByRole('link', { name: 'Call Anna back' });
    expect(overdue).toHaveAttribute('href', `/people/${ANNA_ID}`);
    expect(section('Overdue')).toHaveTextContent('Call Anna back');
    expect(within(section('Overdue')).getByText('Overdue', { selector: 'span' })).toBeInTheDocument();
    // An activity of a deal leads to the deal.
    expect(within(section('Due today')).getByRole('link', { name: 'Acme workshop' })).toHaveAttribute(
      'href',
      `/deals/${ACME_DEAL}`,
    );
    const noNext = section('Deals without a next activity');
    expect(within(noNext).getByRole('link', { name: 'Acme rollout' })).toHaveAttribute(
      'href',
      `/deals/${ACME_DEAL}`,
    );
    expect(noNext).toHaveTextContent('No next activity');
    expect(await within(noNext).findByText(/€12,000\.00/)).toBeInTheDocument();
    expect(section('Rotting deals')).toHaveTextContent('Rotting: 21 days idle');
    // Every line the reader sees, in their time zone.
    const [asked] = s.to('GET /v1/today');
    expect(asked?.query.get('tz')).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
    expect(asked?.query.has('businessLine')).toBe(false);
    // A workspace with a pipeline, a person and a deal has no checklist.
    await waitFor(() => {
      expect(s.to('GET /v1/deals')).toHaveLength(1);
    });
    expect(checklist()).not.toBeInTheDocument();
  });

  it('follows the line the switcher shows', async () => {
    const s = server();
    show(s, { line: LINE_A.id });
    await screen.findByRole('link', { name: 'Call Anna back' });
    expect(s.to('GET /v1/today')[0]?.query.get('businessLine')).toBe(LINE_A.id);
  });

  it('says so for each list that is empty', async () => {
    show(server({ day: EMPTY_DAY }));
    expect(await screen.findByText('Nothing is overdue.')).toBeInTheDocument();
    expect(screen.getByText('Nothing more is due today.')).toBeInTheDocument();
    expect(screen.getByText('Each of your open deals has its next activity planned.')).toBeInTheDocument();
    expect(screen.getByText('None of your open deals is rotting.')).toBeInTheDocument();
  });

  // Regression (review web-crm#4): a day that failed to load says why, and no list claims to be loading.
  it('shows only why when the day cannot be loaded', async () => {
    const s = server();
    s.on('GET /v1/today', problem(500, 'internal'));
    show(s);
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong. Please try again.');
    expect(screen.queryByText('Loading…')).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: /^Overdue/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: /^Rotting deals/ })).not.toBeInTheDocument();
  });

  it('checks an activity off in place: complete alone, with its version', async () => {
    const s = server();
    const { user } = show(s);
    await user.click(await screen.findByRole('checkbox', { name: 'Mark “Call Anna back” as done' }));
    const dialog = await screen.findByRole('dialog', { name: 'Schedule the next one?' });
    await user.click(within(dialog).getByRole('button', { name: 'Just complete' }));
    expect(await screen.findByText('Activity completed')).toBeInTheDocument();
    const [sent] = s.to('POST /v1/commands/activity.complete');
    expect(sent?.body).toEqual({ activityId: OVERDUE.id });
    expect(sent?.headers.get('If-Match')).toBe('"3"');
    // The day is read again.
    await waitFor(() => {
      expect(s.to('GET /v1/today').length).toBeGreaterThan(1);
    });
  });

  it('opens a new activity from its header', async () => {
    const { user } = show(server());
    await user.click(screen.getByRole('button', { name: 'New activity' }));
    expect(await screen.findByRole('dialog', { name: 'New activity' })).toBeInTheDocument();
  });

  describe('first run', () => {
    const fresh = { day: EMPTY_DAY, pipelines: [], people: [], deals: [] };

    it('lists the first steps of an empty workspace, each with its button', async () => {
      const { user } = show(server(fresh));
      await waitFor(() => {
        expect(checklist()).toBeInTheDocument();
      });
      expect(stepTitles()).toEqual([
        'Create a business line and its pipeline',
        'Add a person',
        'Add a deal',
        'Invite your team',
        'Get around with the keyboard',
      ]);
      expect(screen.getByRole('link', { name: 'Create a business line' })).toHaveAttribute(
        'href',
        '/settings/lines',
      );
      // A deal needs a pipeline first.
      expect(screen.getByRole('button', { name: 'Add a deal' })).toBeDisabled();
      expect(
        screen.getByText('A deal goes into a pipeline, so a business line with its pipeline comes first.'),
      ).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Add a person' }));
      expect(await screen.findByRole('dialog', { name: 'New person' })).toBeInTheDocument();
    });

    it('marks the steps done and offers a deal once there is a pipeline', async () => {
      const { user } = show(server({ ...fresh, pipelines: [pipeline()], people: [person()] }));
      await waitFor(() => {
        expect(checklist()).toBeInTheDocument();
      });
      expect(screen.getByText('A pipeline is ready for your deals.')).toBeInTheDocument();
      expect(screen.getByText('People are in the CRM.')).toBeInTheDocument();
      expect(screen.getAllByText('Done')).toHaveLength(2);
      expect(screen.queryByRole('link', { name: 'Create a business line' })).not.toBeInTheDocument();
      const add = screen.getByRole('button', { name: 'Add a deal' });
      expect(add).toBeEnabled();
      await user.click(add);
      expect(await screen.findByRole('dialog', { name: /^New deal/ })).toBeInTheDocument();
    });

    it('tells a member who sets up business lines, and asks nothing about invitations', async () => {
      const s = server(fresh);
      show(s, { who: me('member') });
      await waitFor(() => {
        expect(checklist()).toBeInTheDocument();
      });
      expect(stepTitles()).not.toContain('Invite your team');
      expect(
        screen.getByText(
          'Business lines and their pipelines are set up by an owner or admin of the workspace.',
        ),
      ).toBeInTheDocument();
      expect(screen.queryByRole('link', { name: 'Create a business line' })).not.toBeInTheDocument();
      expect(s.to('GET /v1/invites')).toEqual([]);
    });

    it('marks inviting the team done once there is another member', async () => {
      show(server({ ...fresh, members: [MEMBERS[0], member('Ada', 'member')] }));
      expect(await screen.findByText('Someone besides you has joined or been invited.')).toBeInTheDocument();
      expect(screen.getByRole('link', { name: 'See members' })).toHaveAttribute('href', '/members');
    });

    // Assumed 2026-12-15, not confirmed (docs/assumptions/design-system.md#a52): an expired invitation
    // lets nobody in, so it does not count as "invited".
    it('keeps inviting the team to do when the only invitation has expired', async () => {
      const expired = {
        id: 'inv-1',
        email: 'ivy@example.com',
        role: 'member',
        access: { allLines: true, businessLines: [] },
        createdAt: '2026-12-01T10:00:00Z',
        expiresAt: '2026-12-02T10:00:00Z',
      };
      show(server({ ...fresh, members: [MEMBERS[0]], invites: [expired] }));
      expect(await screen.findByRole('link', { name: 'Invite people' })).toHaveAttribute('href', '/members');
    });

    it('points at the palette with its keys, and opens it and the shortcut list', async () => {
      const { user } = show(server(fresh));
      await waitFor(() => {
        expect(checklist()).toBeInTheDocument();
      });
      const step = screen
        .getByRole('heading', { level: 3, name: 'Get around with the keyboard' })
        .closest('li');
      if (step === null) throw new Error('no palette step');
      expect(step).toHaveTextContent('Press these keys anywhere to search or jump to a page: CtrlK');
      await user.click(within(step).getByRole('button', { name: 'Open search' }));
      expect(await screen.findByRole('dialog', { name: 'Search or jump to' })).toBeInTheDocument();
      await user.keyboard('{Escape}');
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      });
      await user.click(within(step).getByRole('button', { name: 'All shortcuts' }));
      expect(await screen.findByRole('dialog', { name: 'Keyboard shortcuts' })).toBeInTheDocument();
    });
  });

  it('speaks the reader’s language', async () => {
    show(server({ day: EMPTY_DAY, pipelines: [], people: [], deals: [] }), { locale: 'fr' });
    expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue, Olive Owner' })).toBeInTheDocument();
    expect(await screen.findByRole('heading', { level: 2, name: 'En retard' })).toBeInTheDocument();
    expect(await screen.findByRole('heading', { level: 2, name: 'Pour bien démarrer' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Ajouter une affaire' })).toBeDisabled();
  });
});

// R-5.1.15 (agents/11, docs/proposals/agents.md §3.8): the proposals waiting for a person, approved in
// place, and the agents' new insights, both of the line the switcher shows.
describe('Today’s agent panels', () => {
  const insight: Schemas['Insight'] = {
    id: 'i-1',
    agentId: 'agent-1',
    agentName: 'Pipeline review',
    title: 'Three deals have stalled in Proposal',
    body: '',
    businessLines: [LINE_A.id],
    createdAt: new Date(Date.now() - 3 * 3_600_000).toISOString(),
    proposalIds: [],
    scopeType: 'business_line',
    severity: 'warning',
    status: 'new',
    suggestions: [],
    version: 1,
  };

  it('lists the proposals waiting in the chosen line and approves one in place', async () => {
    const s = server();
    s.on('GET /v1/proposals', json(200, { proposals: [listed({ id: 'p-1' })] }));
    s.on('POST /v1/commands/proposal.approve', json(200, { proposal: {}, result: {} }));
    const { user } = show(s, { line: LINE_A.id });
    const panel = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    expect(await within(panel).findByText('Move a deal to another stage')).toBeInTheDocument();
    expect(panel).toHaveTextContent('Triage · 2 hours ago');
    const query = s.to('GET /v1/proposals')[0]?.query;
    expect(query?.get('status')).toBe('pending');
    expect(query?.get('businessLine')).toBe(LINE_A.id);
    // The command's words after a colon, the agent in brackets: a whole phrase never sits inside a
    // sentence (CLAUDE.md "Translations are written for the market"; review finding web-i18n#2).
    await user.click(
      within(panel).getByRole('button', { name: 'Approve: Move a deal to another stage (Triage)' }),
    );
    await waitFor(() => {
      expect(s.to('POST /v1/commands/proposal.approve').map((r) => r.body)).toEqual([{ proposalId: 'p-1' }]);
    });
    expect(await screen.findByText('Approved: Move a deal to another stage')).toBeInTheDocument();
  });

  it('shows at most five, and says there are more', async () => {
    const s = server();
    const six = Array.from({ length: 6 }, (_, i) => listed({ id: `p-${String(i)}` }));
    s.on('GET /v1/proposals', json(200, { proposals: six }));
    show(s);
    const panel = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    await waitFor(() => {
      expect(within(panel).getAllByRole('listitem')).toHaveLength(5);
    });
    expect(within(panel).getByText('5+')).toBeInTheDocument();
  });

  it('says a refusal to approve in its own words', async () => {
    const s = server();
    s.on('GET /v1/proposals', json(200, { proposals: [listed({ id: 'p-1' })] }));
    s.on('POST /v1/commands/proposal.approve', problem(409, 'proposal_not_pending'));
    const { user } = show(s);
    const panel = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    await user.click(await within(panel).findByRole('button', { name: /^Approve/ }));
    expect(await within(panel).findByRole('alert')).toHaveTextContent(
      'Someone already decided this proposal.',
    );
  });

  it('lists the agents’ new insights with their severity', async () => {
    const s = server();
    s.on('GET /v1/insights', json(200, { insights: [insight] }));
    show(s, { line: LINE_A.id });
    const panel = await screen.findByRole('region', { name: /^New insights/ });
    expect(await within(panel).findByText('Three deals have stalled in Proposal')).toBeInTheDocument();
    expect(within(panel).getByText('Warning')).toBeInTheDocument();
    expect(panel).toHaveTextContent('Pipeline review · 3 hours ago');
    const query = s.to('GET /v1/insights')[0]?.query;
    expect(query?.get('status')).toBe('new');
    expect(query?.get('businessLine')).toBe(LINE_A.id);
  });

  it('says why the proposals or the insights could not be read, and no longer says it is loading', async () => {
    const s = server();
    s.on('GET /v1/proposals', problem(500, 'internal'));
    s.on('GET /v1/insights', problem(500, 'internal'));
    show(s);
    for (const name of [/^Waiting for your approval/, /^New insights/]) {
      const panel = await screen.findByRole('region', { name });
      expect(await within(panel).findByRole('alert')).toBeInTheDocument();
      expect(panel).not.toHaveTextContent('Loading');
    }
  });

  it('opens Approvals on the chosen line', async () => {
    show(server(), { line: LINE_A.id });
    const panel = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    expect(within(panel).getByRole('link', { name: 'Open Approvals' })).toHaveAttribute(
      'href',
      `/approvals?line=${LINE_A.id}`,
    );
  });

  it('opens Approvals on every line under All lines', async () => {
    show(server());
    const panel = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    expect(within(panel).getByRole('link', { name: 'Open Approvals' })).toHaveAttribute('href', '/approvals');
  });

  it('says there are more proposals when the server has another page, and more insights too', async () => {
    const s = server();
    const five = Array.from({ length: 5 }, (_, i) => listed({ id: `p-${String(i)}` }));
    s.on('GET /v1/proposals', json(200, { proposals: five, nextCursor: 'next' }));
    s.on('GET /v1/insights', json(200, { insights: [insight], nextCursor: 'next' }));
    show(s);
    const proposals = await screen.findByRole('region', { name: /^Waiting for your approval/ });
    await waitFor(() => {
      expect(within(proposals).getAllByRole('listitem')).toHaveLength(5);
    });
    expect(within(proposals).getByText('5+')).toBeInTheDocument();
    const insights = await screen.findByRole('region', { name: /^New insights/ });
    expect(await within(insights).findByText('1+')).toBeInTheDocument();
  });

  it('says when nothing waits and nothing is new', async () => {
    show(server());
    expect(await screen.findByText('No agent proposals are waiting.')).toBeInTheDocument();
    expect(await screen.findByText('Your agents have posted no new insights.')).toBeInTheDocument();
  });
});
