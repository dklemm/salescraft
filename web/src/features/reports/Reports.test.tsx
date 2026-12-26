// docs/SPEC.md R-5.1.27 (docs/proposals/reports.md §3.5, §5 "Web"): the Reports page. Its tabs are paths
// of their own and Reports is in the sidebar; the filters live in the address and are what the reports
// are asked for; the charts show one currency and kind, by default the line's currency, with a picker
// when there are several, and the tables every one; every figure opens the deals behind it in a drawer,
// a stage's also the board; empty states lead to a pipeline or a first deal; nothing closed in the period
// offers the last 12 months; loading shows placeholders and errors say what went wrong.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import type { Me, Schemas } from '../../api/client';
import { hasRoute } from '../../app/routes';
import { localDay } from '../../i18n/format';
import type { Locale } from '../../i18n/locales';
import { fakeServer, json, LINE_A, LINE_B, me, member, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { CommandProvider } from '../../ui/command';
import { ToastProvider } from '../../ui/overlay';
import { ACME, LEAD, NEGOTIATION, pipeline, PIPELINE_ID, PROPOSAL } from '../deals/fixtures';
import { QuickAddProvider } from '../search/QuickAdd';
import { NAV } from '../shell/nav';
import { SelectedLineContext } from '../shell/selectedLine';
import { presetRange, REPORTS_PATH, TABS, type Tab } from './filters';
import { ReportsPage } from './ReportsPage';
import { routes } from './routes';

const ASOF = '2027-02-14T10:00:00Z';
const OTHER_PIPELINE = '01900000-0000-7000-8000-0000000000e9';
const OWNER = '01900000-0000-7000-8000-0000000000a7';
const REASON = '01900000-0000-7000-8000-0000000000b1';

const eur = (totalMinor: number, weightedMinor: number) => ({
  currency: 'EUR',
  kind: 'contract' as const,
  totalMinor,
  weightedMinor,
});
const chf = (totalMinor: number, weightedMinor: number) => ({
  currency: 'CHF',
  kind: 'arr' as const,
  totalMinor,
  weightedMinor,
});

/** By stage: EUR contract values and a larger CHF ARR one; the line's currency (EUR) is the default. */
function pipelineReport(groupBy = 'stage'): Schemas['PipelineReport'] {
  const stageKey = (id: string, name: string, position: number) => ({
    id,
    name,
    position,
    winProbability: 10,
  });
  return {
    asOf: ASOF,
    filters: {},
    groupBy: groupBy as Schemas['PipelineReport']['groupBy'],
    rows:
      groupBy === 'stage'
        ? [
            {
              key: stageKey(LEAD, 'Lead', 1),
              count: 2,
              unpriced: 1,
              values: [eur(2_000_000, 200_000), chf(5_000_000, 500_000)],
            },
            {
              key: stageKey(PROPOSAL, 'Proposal', 2),
              count: 1,
              unpriced: 0,
              values: [eur(500_000, 250_000)],
            },
            { key: stageKey(NEGOTIATION, 'Negotiation', 3), count: 0, unpriced: 0, values: [] },
          ]
        : [
            {
              key: { id: PIPELINE_ID, name: 'Consulting projects' },
              count: 3,
              unpriced: 1,
              values: [eur(2_500_000, 450_000)],
            },
          ],
    total: { count: 3, unpriced: 1, values: [eur(2_500_000, 450_000), chf(5_000_000, 500_000)] },
  };
}

const period = (from: string, to: string) => ({
  from,
  to,
  tz: 'UTC',
  start: `${from}T00:00:00Z`,
  end: `${to}T00:00:00Z`,
});

const amount = (amountMinor: number) => ({ currency: 'EUR', kind: 'contract' as const, amountMinor });
const figures = (count: number, values: ReturnType<typeof eur>[] = []) => ({ count, unpriced: 0, values });

function forecastReport(): Schemas['ForecastReport'] {
  const bucket = (from: string, to: string, won: number, open: number): Schemas['ForecastBucket'] => ({
    from,
    to,
    start: `${from}T00:00:00Z`,
    end: `${to}T00:00:00Z`,
    partial: false,
    rows: [],
    won: { count: won === 0 ? 0 : 1, unpriced: 0, values: won === 0 ? [] : [amount(won)] },
    open: figures(open === 0 ? 0 : 1, open === 0 ? [] : [eur(open * 2, open)]),
  });
  return {
    asOf: ASOF,
    filters: {},
    groupBy: 'none',
    interval: 'month',
    period: period('2027-01-01', '2027-03-31'),
    today: '2027-02-14',
    buckets: [
      bucket('2027-01-01', '2027-01-31', 300_000, 0),
      bucket('2027-02-01', '2027-02-28', 0, 150_000),
      bucket('2027-03-01', '2027-03-31', 0, 0),
    ],
    total: {
      won: { count: 1, unpriced: 0, values: [amount(300_000)] },
      open: figures(1, [eur(300_000, 150_000)]),
    },
    overdue: { count: 4, unpriced: 0, rows: [], values: [eur(800_000, 400_000)] },
    undated: { count: 2, unpriced: 0, rows: [], values: [eur(100_000, 10_000)] },
  };
}

const rate = (numerator: number, denominator: number) => ({
  numerator,
  denominator,
  value: denominator === 0 ? null : (numerator / denominator).toFixed(4),
});

function winLossReport(won = 3, lost = 1): Schemas['WinLossReport'] {
  const money = {
    currency: 'EUR',
    kind: 'contract' as const,
    won,
    lost,
    wonMinor: won * 100_000,
    lostMinor: lost * 50_000,
    winRateByValue: rate(won * 100_000, won * 100_000 + lost * 50_000),
    averageWonMinor: won === 0 ? null : 100_000,
  };
  return {
    asOf: ASOF,
    filters: {},
    groupBy: 'none',
    interval: 'month',
    period: period('2027-01-01', '2027-03-31'),
    rows: [],
    series: [
      {
        from: '2027-01-01',
        to: '2027-01-31',
        start: '2027-01-01T00:00:00Z',
        end: '2027-02-01T00:00:00Z',
        partial: false,
        rows: [],
        won,
        lost,
        unpriced: 0,
        values: won + lost === 0 ? [] : [money],
        winRate: rate(won, won + lost),
        salesCycleDays: { deals: won, median: won === 0 ? null : '12.5', mean: won === 0 ? null : '14.0' },
      },
    ],
    lostReasons:
      lost === 0
        ? []
        : [
            {
              key: { id: REASON, name: 'Price', position: 1 },
              archived: false,
              count: lost,
              unpriced: 0,
              values: [amount(lost * 50_000)],
            },
          ],
    total: {
      won,
      lost,
      unpriced: 0,
      values: won + lost === 0 ? [] : [money],
      winRate: rate(won, won + lost),
      salesCycleDays: { deals: won, median: won === 0 ? null : '12.5', mean: won === 0 ? null : '14.0' },
    },
  };
}

function conversionReport(withFunnel: boolean): Schemas['ConversionReport'] {
  const stage = (id: string, name: string, position: number, reached: number, conv: [number, number]) => ({
    key: { id, name, position, winProbability: 10 },
    reached,
    conversion: rate(conv[0], conv[1]),
  });
  return {
    asOf: ASOF,
    filters: {},
    period: period('2027-01-01', '2027-03-31'),
    ...(withFunnel && {
      funnel: {
        cohort: 4,
        won: 1,
        lost: 1,
        open: 2,
        winRate: rate(1, 4),
        stages: [
          stage(LEAD, 'Lead', 1, 4, [2, 4]),
          stage(PROPOSAL, 'Proposal', 2, 2, [1, 2]),
          stage(NEGOTIATION, 'Negotiation', 3, 1, [1, 1]),
        ],
      },
    }),
    leads: {
      sources: [
        {
          source: 'manual',
          created: 5,
          converted: 2,
          disqualified: 1,
          open: 2,
          conversionRate: rate(2, 5),
        },
      ],
      total: { created: 5, converted: 2, disqualified: 1, open: 2, conversionRate: rate(2, 5) },
    },
  };
}

function server(): FakeServer {
  return fakeServer({
    'GET /v1/pipelines': json(200, {
      pipelines: [pipeline(), pipeline({ id: OTHER_PIPELINE, businessLineId: LINE_B.id, name: 'SaaS' })],
    }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/members': json(200, { members: [member('Olive', 'owner', undefined, OWNER)] }),
    'GET /v1/currencies': json(200, {
      currencies: [
        { code: 'EUR', exponent: 2 },
        { code: 'CHF', exponent: 2 },
      ],
    }),
    'GET /v1/reports/pipeline': (sent) => json(200, pipelineReport(sent.query.get('groupBy') ?? 'stage')),
    'GET /v1/reports/forecast': json(200, forecastReport()),
    'GET /v1/reports/win-loss': json(200, winLossReport()),
    'GET /v1/reports/conversion': (sent) => json(200, conversionReport(sent.query.has('pipeline'))),
    'GET /v1/analysis/stage-durations': json(200, {
      pipelineId: PIPELINE_ID,
      period: period('2027-01-01', '2027-03-31'),
      stages: [
        { stageId: LEAD, name: 'Lead', position: 1, stays: 3, medianDays: '4.5', p75Days: '7.0' },
        { stageId: PROPOSAL, name: 'Proposal', position: 2, stays: 0, medianDays: null, p75Days: null },
      ],
    }),
    'GET /v1/reports/deals': json(200, {
      asOf: ASOF,
      filters: {},
      today: '2027-02-14',
      truncated: false,
      deals: [{ ...ACME, expectedCloseDate: '2027-03-01' }],
    }),
  });
}

function show(
  s: FakeServer = server(),
  {
    tab = 'pipeline',
    search = '',
    line = LINE_A.id,
    who = me(),
    locale = 'en-US',
  }: { tab?: Tab; search?: string; line?: string; who?: Me; locale?: Locale } = {},
) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <CommandProvider apple={false}>
          <QuickAddProvider me={who}>
            <ReportsPage me={who} tab={tab} />
          </QuickAddProvider>
        </CommandProvider>
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path: `${REPORTS_PATH}/${tab}${search}`, locale },
  );
  return { s, user };
}

const tile = (name: RegExp) => screen.findByRole('button', { name });
const lastQuery = (s: FakeServer, route: string) => s.to(route).at(-1)?.query;
const today = () => localDay(new Date());

describe('Reports page: routes and navigation', () => {
  it('has a path per tab, and Reports in the sidebar after Insights', () => {
    expect(routes.map((r) => r.path)).toEqual([REPORTS_PATH, ...TABS.map((t) => `${REPORTS_PATH}/${t}`)]);
    const at = NAV.findIndex((p) => p.to === REPORTS_PATH);
    expect(NAV[at - 1]?.to).toBe('/insights');
    expect(NAV[at]?.label).toBe('nav.reports');
    expect(hasRoute(REPORTS_PATH)).toBe(true);
  });

  it('opens the pipeline tab from /reports, keeping the filters', async () => {
    const page = routes[0]?.page({ me: me(), params: {} });
    renderWith(<>{page}</>, server().api, { path: `/reports?owner=${OWNER}` });
    await waitFor(() => {
      expect(window.location.pathname + window.location.search).toBe(`/reports/pipeline?owner=${OWNER}`);
    });
  });

  it('switches tabs by path, keeping the filters', async () => {
    const { user } = show(server(), { search: `?owner=${OWNER}` });
    await user.click(screen.getByRole('tab', { name: 'Forecast' }));
    expect(window.location.pathname + window.location.search).toBe(`/reports/forecast?owner=${OWNER}`);
  });
});

describe('Pipeline tab', () => {
  it('asks for the switcher’s line and the address’s pipeline, by stage', async () => {
    const { s } = show(server(), { search: `?pipeline=${PIPELINE_ID}&owner=${OWNER}` });
    await tile(/^Open deals/);
    const q = lastQuery(s, 'GET /v1/reports/pipeline');
    expect(q?.get('businessLine')).toBe(LINE_A.id);
    expect(q?.get('pipeline')).toBe(PIPELINE_ID);
    expect(q?.get('owner')).toBe(OWNER);
    expect(q?.get('groupBy')).toBe('stage');
  });

  it('ignores a pipeline of another line, and groups by pipeline without one', async () => {
    const { s } = show(server(), { search: `?pipeline=${OTHER_PIPELINE}` });
    await tile(/^Open deals/);
    const q = lastQuery(s, 'GET /v1/reports/pipeline');
    expect(q?.has('pipeline')).toBe(false);
    expect(q?.get('groupBy')).toBe('pipeline');
  });

  it('shows the line’s currency by default, the others by the picker, and every one in the table', async () => {
    const { user } = show(server(), { search: `?pipeline=${PIPELINE_ID}` });
    expect(await tile(/^Open deals/)).toHaveTextContent('3');
    expect(await tile(/^Value \(Contract value\)/)).toHaveTextContent('€25,000.00');
    expect(screen.getByRole('button', { name: /^Weighted value/ })).toHaveTextContent('€4,500.00');
    expect(screen.getByText('1 deal has no value yet and counts as zero.')).toBeInTheDocument();
    // The bar of a stage is named by the values it shows in the chosen key, and described by them with
    // their series alone (docs/SPEC.md R-5.1.17: a button is named by its text, WCAG 2.5.3 Label in
    // Name, and described by its values with their series, so the label is not read twice).
    expect(
      screen.getByRole('button', { name: /^Lead €2,000\.00 ?\/ €20,000\.00$/ }),
    ).toHaveAccessibleDescription('Weighted value: €2,000.00, Value: €20,000.00');
    // The table lists every key of a row.
    const table = screen.getByRole('table', { name: 'Open deals in every currency' });
    expect(within(table).getByText('€20,000.00 · CHF 50,000.00 ARR')).toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: 'CHF · ARR' }));
    expect(new URLSearchParams(window.location.search).get('currency')).toBe('CHF');
    expect(new URLSearchParams(window.location.search).get('kind')).toBe('arr');
    expect(await tile(/^Value \(ARR\)/)).toHaveTextContent('CHF 50,000.00');
  });

  it('opens the deals behind a stage, each linking to its page, and the board', async () => {
    const { s, user } = show(server(), { search: `?pipeline=${PIPELINE_ID}` });
    await user.click(await screen.findByRole('button', { name: /^Lead €/ }));
    const drawer = await screen.findByRole('dialog', { name: 'Lead' });
    expect(await within(drawer).findByRole('link', { name: 'Acme rollout' })).toHaveAttribute(
      'href',
      `/deals/${ACME.id}`,
    );
    expect(within(drawer).getByRole('link', { name: 'Open on the board' })).toHaveAttribute(
      'href',
      `/deals?pipeline=${PIPELINE_ID}`,
    );
    const q = lastQuery(s, 'GET /v1/reports/deals');
    expect(q?.get('status')).toBe('open');
    expect(q?.get('stage')).toBe(LEAD);
    expect(q?.get('pipeline')).toBe(PIPELINE_ID);
    expect(q?.get('businessLine')).toBe(LINE_A.id);
    expect(q?.has('tz')).toBe(true);
  });

  it('opens the deals of a value tile in its currency and kind', async () => {
    const { s, user } = show(server(), { search: `?pipeline=${PIPELINE_ID}` });
    await user.click(await tile(/^Value \(Contract value\)/));
    await screen.findByRole('dialog', { name: 'Value' });
    const q = lastQuery(s, 'GET /v1/reports/deals');
    expect(q?.get('currency')).toBe('EUR');
    expect(q?.get('kind')).toBe('contract');
  });

  it('changes the grouping in the address', async () => {
    const { s, user } = show(server(), { search: `?pipeline=${PIPELINE_ID}` });
    await tile(/^Open deals/);
    await user.click(screen.getByRole('combobox', { name: 'Group by' }));
    await user.click(await screen.findByRole('option', { name: 'Owner' }));
    expect(new URLSearchParams(window.location.search).get('groupBy')).toBe('owner');
    await waitFor(() => {
      expect(lastQuery(s, 'GET /v1/reports/pipeline')?.get('groupBy')).toBe('owner');
    });
  });

  it('leads to a first deal when there are no open deals', async () => {
    const s = server();
    s.on(
      'GET /v1/reports/pipeline',
      json(200, { ...pipelineReport('pipeline'), rows: [], total: figures(0) }),
    );
    const { user } = show(s);
    await user.click(await screen.findByRole('button', { name: 'Add your first deal' }));
    expect(
      await screen.findByRole('dialog', { name: 'New deal in Consulting projects' }),
    ).toBeInTheDocument();
  });

  it('shows placeholders while the report is read', async () => {
    const s = server();
    s.on('GET /v1/reports/pipeline', () => new Promise<Response>(() => undefined));
    show(s);
    expect(await screen.findByRole('status', { name: 'Loading…' })).toHaveAttribute('aria-busy', 'true');
  });

  it('says when the report took too long, and quotes the reference of anything unexpected', async () => {
    const s = server();
    s.on('GET /v1/reports/pipeline', problem(503, 'report_timeout'));
    show(s);
    expect(await screen.findByRole('alert')).toHaveTextContent(/^The report took too long/);

    const t = server();
    t.on('GET /v1/reports/pipeline', problem(500, 'internal', { traceId: 'trace-42' }));
    show(t);
    expect(await screen.findByText(/Reference: trace-42/)).toBeInTheDocument();
  });
});

describe('An owner in the address', () => {
  it('is read as anyone when it is not a user id, with no dates error', async () => {
    const { s } = show(server(), { tab: 'forecast', search: '?owner=not-a-uuid' });
    expect(await tile(/^Won/)).toBeInTheDocument();
    expect(lastQuery(s, 'GET /v1/reports/forecast')?.has('owner')).toBe(false);
    expect(screen.queryByText(/^Check the dates/)).not.toBeInTheDocument();
  });
});

describe('Rows by owner', () => {
  it('name the deals without an owner, and open them without an owner id', async () => {
    const s = server();
    const report = pipelineReport('owner');
    s.on(
      'GET /v1/reports/pipeline',
      json(200, {
        ...report,
        groupBy: 'owner',
        rows: [{ key: { name: '' }, count: 1, unpriced: 0, values: [eur(500_000, 250_000)] }],
      }),
    );
    const { user } = show(s, { search: '?groupBy=owner' });
    const table = await screen.findByRole('table', { name: 'Open deals in every currency' });
    expect(within(table).getByText('No owner')).toBeInTheDocument();
    await user.click(within(table).getByRole('button', { name: 'Show deals: No owner' }));
    await screen.findByRole('dialog', { name: 'No owner' });
    const q = lastQuery(s, 'GET /v1/reports/deals');
    expect([q?.get('unowned'), q?.has('owner')]).toEqual(['true', false]);
  });
});

describe('Errors of the deals and the days per stage', () => {
  it('say when the deals behind a figure took too long', async () => {
    const s = server();
    s.on('GET /v1/reports/deals', problem(503, 'report_timeout'));
    const { user } = show(s);
    await user.click(await tile(/^Open deals/));
    const drawer = await screen.findByRole('dialog');
    expect(await within(drawer).findByRole('alert')).toHaveTextContent(/^The report took too long/);
  });

  it('say when the days per stage took too long', async () => {
    const s = server();
    s.on('GET /v1/analysis/stage-durations', problem(503, 'analysis_timeout'));
    show(s, { tab: 'conversion', search: `?pipeline=${PIPELINE_ID}` });
    expect(await screen.findByText(/^The report took too long/)).toBeInTheDocument();
  });
});

describe('Without a pipeline', () => {
  const none = () => {
    const s = server();
    s.on('GET /v1/pipelines', json(200, { pipelines: [] }));
    return s;
  };

  it('leads owners and admins to set one up', async () => {
    show(none());
    expect(await screen.findByRole('heading', { name: 'No pipeline yet' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Set up a pipeline' })).toHaveAttribute(
      'href',
      '/settings/pipelines',
    );
  });

  it('tells members who can', async () => {
    show(none(), { who: me('member') });
    expect(await screen.findByText(/An owner or admin of the workspace can set one up/)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Set up a pipeline' })).toBeNull();
  });

  it('tells a member without lines to ask for access to one, not for a pipeline', async () => {
    show(none(), { who: { ...me('member'), access: { allLines: false, businessLines: [] } } });
    expect(await screen.findByRole('heading', { name: 'No business line yet' })).toBeInTheDocument();
    expect(
      screen.getByText(/Ask an owner or admin of the workspace to give you access to one/),
    ).toBeInTheDocument();
    expect(screen.queryByText(/can set one up/)).toBeNull();
    expect(screen.queryByRole('link', { name: 'Set up a pipeline' })).toBeNull();
  });
});

describe('Forecast tab', () => {
  it('asks for the period of the preset chosen, kept in the address', async () => {
    const { s, user } = show(server(), { tab: 'forecast' });
    await tile(/^Won in the period/);
    const quarter = presetRange('this-quarter', today());
    expect(lastQuery(s, 'GET /v1/reports/forecast')?.get('from')).toBe(quarter.from);
    await user.click(screen.getByRole('combobox', { name: 'Period' }));
    await user.click(await screen.findByRole('option', { name: 'Last month' }));
    expect(new URLSearchParams(window.location.search).get('period')).toBe('last-month');
    const month = presetRange('last-month', today());
    await waitFor(() => {
      const q = lastQuery(s, 'GET /v1/reports/forecast');
      expect([q?.get('from'), q?.get('to'), q?.get('interval')]).toEqual([month.from, month.to, 'month']);
    });
  });

  it('takes custom days from the address', async () => {
    const { s } = show(server(), { tab: 'forecast', search: '?period=custom&from=2026-11-03&to=2027-01-20' });
    await tile(/^Won in the period/);
    const q = lastQuery(s, 'GET /v1/reports/forecast');
    expect([q?.get('from'), q?.get('to')]).toEqual(['2026-11-03', '2027-01-20']);
    expect(screen.getByRole('textbox', { name: 'From' })).toHaveValue('2026-11-03');
  });

  it('shows won and weighted open per bucket, and the overdue and undated deals apart', async () => {
    const { s, user } = show(server(), { tab: 'forecast' });
    expect(await tile(/^Won in the period/)).toHaveTextContent('€3,000.00');
    expect(screen.getByRole('button', { name: /^Weighted value expected/ })).toHaveTextContent('€1,500.00');
    expect(screen.getByRole('button', { name: /^Past their close date/ })).toHaveTextContent('4 deals');
    expect(screen.getByRole('button', { name: /^No close date/ })).toHaveTextContent('2 deals');
    expect(
      screen.getByRole('button', { name: 'Feb 2027: Won: €0.00, Weighted open value: €1,500.00' }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /^Past their close date/ }));
    await screen.findByRole('dialog', { name: 'Past their close date' });
    expect(lastQuery(s, 'GET /v1/reports/deals')?.get('when')).toBe('overdue');
  });

  it('opens a bucket’s won and expected deals', async () => {
    const { s, user } = show(server(), { tab: 'forecast' });
    await user.click(await screen.findByRole('button', { name: /^Jan 2027: / }));
    const drawer = await screen.findByRole('dialog', { name: 'Jan 2027' });
    expect(within(drawer).getByRole('heading', { name: 'Won' })).toBeInTheDocument();
    expect(within(drawer).getByRole('heading', { name: 'Expected to close' })).toBeInTheDocument();
    await waitFor(() => {
      expect(s.to('GET /v1/reports/deals')).toHaveLength(2);
    });
    const [won, expected] = s.to('GET /v1/reports/deals').map((x) => x.query);
    expect([won?.get('when'), won?.get('status'), won?.get('from'), won?.get('to')]).toEqual([
      'closed',
      'won',
      '2027-01-01',
      '2027-01-31',
    ]);
    expect(expected?.get('when')).toBe('expected');
  });
});

describe('Bucket names', () => {
  it('name quarters and weeks as each market does', async () => {
    const s = server();
    s.on('GET /v1/reports/forecast', (sent) =>
      json(200, { ...forecastReport(), interval: sent.query.get('interval') ?? 'month' }),
    );
    show(s, { tab: 'forecast', search: '?interval=quarter', locale: 'de-DE' });
    // The fixture's three buckets all start in the first quarter.
    expect(await screen.findAllByRole('button', { name: /^1\. Quartal 2027: / })).toHaveLength(3);
    expect(lastQuery(s, 'GET /v1/reports/forecast')?.get('interval')).toBe('quarter');
  });

  it('name a week by its first day', async () => {
    show(server(), { tab: 'forecast', search: '?interval=week' });
    expect(await screen.findByRole('button', { name: /^Jan 1: / })).toBeInTheDocument();
  });
});

describe('Custom dates', () => {
  it('start from the days shown and follow what is typed', async () => {
    const { user } = show(server(), { tab: 'win-loss' });
    await tile(/^Value won/);
    await user.click(screen.getByRole('combobox', { name: 'Period' }));
    await user.click(await screen.findByRole('option', { name: 'Custom dates' }));
    const quarter = presetRange('this-quarter', today());
    const params = () => new URLSearchParams(window.location.search);
    expect([params().get('period'), params().get('from'), params().get('to')]).toEqual([
      'custom',
      quarter.from,
      quarter.to,
    ]);
    const from = screen.getByRole('textbox', { name: 'From' });
    await user.clear(from);
    await user.type(from, '2026-05-04');
    expect(params().get('from')).toBe('2026-05-04');
  });
});

describe('Won and lost tab', () => {
  it('lists the grouping’s rows and opens each one’s won and lost deals', async () => {
    const s = server();
    const grouped = winLossReport();
    const row = { ...grouped.total, key: { id: OWNER, name: 'Olive' } };
    s.on('GET /v1/reports/win-loss', json(200, { ...grouped, groupBy: 'owner', rows: [row] }));
    const { user } = show(s, { tab: 'win-loss', search: '?groupBy=owner' });
    const table = await screen.findByRole('table', { name: 'Won and lost by owner' });
    expect(within(table).getByText('Olive')).toBeInTheDocument();
    expect(lastQuery(s, 'GET /v1/reports/win-loss')?.get('groupBy')).toBe('owner');
    await user.click(within(table).getByRole('button', { name: 'Show deals: Olive' }));
    const drawer = await screen.findByRole('dialog', { name: 'Olive' });
    expect(await within(drawer).findAllByRole('link', { name: 'Acme rollout' })).toHaveLength(2);
    const [won, lost] = s.to('GET /v1/reports/deals').map((x) => x.query);
    expect([won?.get('status'), won?.get('owner')]).toEqual(['won', OWNER]);
    expect(lost?.get('status')).toBe('lost');
  });

  it('opens a bucket’s won and lost deals, saying when each closed', async () => {
    const s = server();
    s.on('GET /v1/reports/deals', (sent) =>
      json(200, {
        asOf: ASOF,
        filters: {},
        today: '2027-02-14',
        truncated: sent.query.get('status') === 'won',
        deals:
          sent.query.get('status') === 'won'
            ? [{ ...ACME, status: 'won', wonAt: '2027-01-12T09:00:00Z' }]
            : [{ ...ACME, status: 'lost', lostAt: '2027-01-20T09:00:00Z' }],
      }),
    );
    const { user } = show(s, { tab: 'win-loss' });
    await user.click(await screen.findByRole('button', { name: /^Jan 2027: Won: 3/ }));
    const drawer = await screen.findByRole('dialog', { name: 'Jan 2027' });
    expect(await within(drawer).findByText('Jan 12, 2027')).toBeInTheDocument();
    expect(await within(drawer).findByText('Jan 20, 2027')).toBeInTheDocument();
    expect(within(drawer).getByText('Showing the 1 largest deals.')).toBeInTheDocument();
  });

  it('shows the counts, win rate, average deal and median cycle', async () => {
    show(server(), { tab: 'win-loss' });
    expect(await tile(/^Value won/)).toHaveTextContent('€3,000.00');
    expect(screen.getByRole('button', { name: /^Deals won/ })).toHaveTextContent('3');
    expect(screen.getByText('Win rate').parentElement).toHaveTextContent('Win rate 75% 3 of 4');
    expect(screen.getByText('Average deal won').parentElement).toHaveTextContent('€1,000.00');
    expect(screen.getByText('Median sales cycle').parentElement).toHaveTextContent('12.5 days');
  });

  it('opens the deals lost for a reason', async () => {
    const { s, user } = show(server(), { tab: 'win-loss' });
    // Described by its values with their series alone (docs/SPEC.md R-5.1.17).
    await user.click(await screen.findByRole('button', { name: /^Price/, description: 'Lost: 1' }));
    await screen.findByRole('dialog', { name: 'Price' });
    const q = lastQuery(s, 'GET /v1/reports/deals');
    expect([q?.get('when'), q?.get('status'), q?.get('lostReason')]).toEqual(['closed', 'lost', REASON]);
  });

  it('offers the last 12 months when nothing closed in the period', async () => {
    const s = server();
    s.on('GET /v1/reports/win-loss', json(200, winLossReport(0, 0)));
    const { user } = show(s, { tab: 'win-loss' });
    expect(await screen.findByText('No deals were won or lost in this period.')).toBeInTheDocument();
    expect(screen.getByText('Average deal won').parentElement).toHaveTextContent(/^Average deal won\s*–$/);
    await user.click(screen.getByRole('button', { name: 'Show the last 12 months' }));
    expect(new URLSearchParams(window.location.search).get('period')).toBe('last-12-months');
  });
});

describe('Conversion tab', () => {
  it('asks for a pipeline for the funnel, and shows lead conversion in any case', async () => {
    show(server(), { tab: 'conversion' });
    expect(
      await screen.findByText('Choose a pipeline to see how its deals move from stage to stage.'),
    ).toBeInTheDocument();
    const table = screen.getByRole('table', { name: 'Lead conversion by source' });
    expect(within(table).getByText('Added by hand')).toBeInTheDocument();
    expect(within(table).getByText('40%')).toBeInTheDocument();
  });

  it('shows the funnel with its conversions, the days per stage beside it, and opens who reached a stage', async () => {
    const { s, user } = show(server(), { tab: 'conversion', search: `?pipeline=${PIPELINE_ID}` });
    // A stage's bar is named by what it shows and described by its values with their series
    // alone (docs/SPEC.md R-5.1.17, WCAG 2.5.3 Label in Name): the label and the note are in the name,
    // so the description does not read them a second time.
    const lead = await screen.findByRole('button', {
      name: /^Lead 4.*50% moved on to the next stage$/,
      description: 'Reached: 4',
    });
    expect(
      screen.getByRole('button', {
        name: /^Negotiation 1.*100% were won$/,
        description: 'Reached: 1',
      }),
    ).toBeInTheDocument();
    const durations = await screen.findByRole('table', { name: 'Time spent in each stage' });
    expect(await within(durations).findByText('4.5 days')).toBeInTheDocument();
    expect(lastQuery(s, 'GET /v1/analysis/stage-durations')?.get('pipeline')).toBe(PIPELINE_ID);

    await user.click(lead);
    await screen.findByRole('dialog', { name: 'Lead' });
    const q = lastQuery(s, 'GET /v1/reports/deals');
    expect([q?.get('when'), q?.get('reachedStage'), q?.get('pipeline')]).toEqual([
      'entered',
      LEAD,
      PIPELINE_ID,
    ]);
  });
});
