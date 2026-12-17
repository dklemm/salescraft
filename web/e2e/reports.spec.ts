// The Reports journeys on the real stack (docs/proposals/reports.md §5 "Playwright"; docs/SPEC.md §3.16,
// R-5.1.27): Reports opened from the sidebar shows the figures the API answers for the line chosen in
// the switcher; the tabs, the period and the pipeline change what it reads; the deals behind a forecast
// column open in a drawer and lead to a deal; a chart is one tab stop walked with the arrow keys; a
// member with one line sees only that line's figures; every tab passes axe and renders in the light and
// the dark theme. Each test seeds a line of its own (the suite shares one workspace), so the figures
// are the test's alone; the guard (fixtures.ts) fails any of them on a console error.
import type { Locator, Page, TestInfo } from '@playwright/test';

import { newName } from './app';
import { day, pipelineOf, type Pipeline } from './crm-core/crm';
import { expect, test, type Api } from './fixtures';

/** A money figure of a report (R-3.16.3): open deals carry a weighted value too. */
interface MoneyFigure {
  currency: string;
  kind: 'arr' | 'contract';
  totalMinor: number;
  weightedMinor: number;
}

interface PipelineFigures {
  count: number;
  unpriced: number;
  values: MoneyFigure[];
}

/** GET /v1/reports/pipeline (R-3.16.7), the fields the page shows. */
interface PipelineReport {
  total: PipelineFigures;
  rows: (PipelineFigures & { key: { id?: string; name: string } })[];
}

/** GET /v1/reports/deals (R-3.16.12), the fields the drawer shows. */
interface DealsReport {
  deals: { id: string; title: string }[];
  truncated: boolean;
}

/** A line of the test's own with a generic pipeline (its value is entered by hand) in euros. */
interface Seeded {
  line: { id: string; name: string };
  pipeline: Pipeline;
  /** Open, first stage, expected to close today: in this month's forecast column. */
  today: { id: string; title: string };
  /** Open, third stage, expected in more than a year. */
  later: { id: string; title: string };
  /** Open, fourth stage, no close date. */
  undated: { id: string; title: string };
  /** Won now. */
  won: { id: string; title: string };
  /** Lost now, for a lost reason. */
  lost: { id: string; title: string };
}

const CURRENCY = 'EUR';

/** Seeds a line with four deals of known values in different stages, one of them won. */
async function seed(api: Api, label = 'Reports'): Promise<Seeded> {
  const name = newName(label);
  const created = await api.command<{ id: string }>('business_line.create', {
    name,
    pipelineTemplate: 'generic',
    defaultCurrency: CURRENCY,
  });
  const line = { id: created.id, name };
  const pipeline = await pipelineOf(api, line.id);
  const deal = async (title: string, stage: number, amountMinor: number, expectedCloseDate?: string) => {
    const stageId = pipeline.stages[stage]?.id;
    if (stageId === undefined) throw new Error(`the generic pipeline has no stage ${String(stage)}`);
    const full = newName(title);
    const d = await api.command<{ id: string }>('deal.create', {
      pipelineId: pipeline.id,
      stageId,
      title: full,
      currency: CURRENCY,
      motion: { amountMinor },
      ...(expectedCloseDate === undefined ? {} : { expectedCloseDate }),
    });
    return { id: d.id, title: full };
  };
  const today = await deal('Today', 0, 1_000_00, day(0));
  const later = await deal('Later', 2, 2_500_50, day(400));
  const undated = await deal('Undated', 3, 333_33);
  const won = await deal('Won', 1, 4_200_00, day(0));
  await api.command('deal.win', { dealId: won.id });
  const lost = await deal('Lost', 2, 900_00, day(0));
  const { lostReasons } = await api.get<{ lostReasons: { id: string; archivedAt?: string }[] }>(
    '/v1/lost-reasons',
  );
  const reason = lostReasons.find((r) => r.archivedAt === undefined);
  if (reason === undefined) throw new Error('the workspace has no lost reason in use');
  await api.command('deal.lose', { dealId: lost.id, lostReasonId: reason.id });
  return { line, pipeline, today, later, undated, won, lost };
}

/**
 * An amount in minor units as en-US writes euros with their 2 decimals ("€2,500.50"), from a decimal
 * string, so no float stands between the API's integer and the text compared.
 */
function eur(minor: number): string {
  const units = Math.trunc(minor / 100);
  const cents = String(minor % 100).padStart(2, '0');
  // Intl formats a decimal string exactly; the lib types know only numbers and bigints.
  const exact = `${String(units)}.${cents}` as unknown as number;
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: CURRENCY,
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).format(exact);
}

/** The figure's euro contract value (the only key the seeded deals have), or a zero one. */
function euros(values: readonly MoneyFigure[]): MoneyFigure {
  return (
    values.find((v) => v.currency === CURRENCY && v.kind === 'contract') ?? {
      currency: CURRENCY,
      kind: 'contract',
      totalMinor: 0,
      weightedMinor: 0,
    }
  );
}

/** Escapes a text for a regular expression. */
function literal(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** The tile of a figure in the row of key figures, by its label. */
function tile(page: Page, label: string | RegExp): Locator {
  const name = typeof label === 'string' ? new RegExp(`^${literal(label)} `) : label;
  return page.getByRole('region', { name: 'Key figures' }).getByRole('button', { name });
}

/**
 * Expects a tile to show exactly this figure: its whole name is its label and its value, so a wrong
 * figure that merely ends in the expected one ("10 deals" for "0 deals", "13" for "3") fails.
 */
async function expectTile(page: Page, label: string, value: string): Promise<void> {
  await expect(tile(page, label)).toHaveAccessibleName(new RegExp(`^${literal(label)} ${literal(value)}$`));
}

/** Chooses a line in the business-line switcher (R-5.1.2), which scopes the page below it. */
async function chooseLine(page: Page, name: string): Promise<void> {
  await page.getByRole('button', { name: /, business line$/ }).click();
  await page.getByRole('menuitemradio', { name, exact: true }).click();
  await expect(page.getByRole('button', { name: `${name}, business line` })).toBeVisible();
}

/** Chooses an option of one of the filter bar's selects. */
async function filter(page: Page, label: string, option: string): Promise<void> {
  await page.getByRole('search', { name: 'Report filters' }).getByRole('combobox', { name: label }).click();
  await page.getByRole('option', { name: option, exact: true }).click();
}

/** Waits until nothing in the scope is still being read (its skeletons, aria-busy, are gone). */
async function loaded(scope: Page | Locator): Promise<void> {
  await expect(scope.locator('[aria-busy="true"]')).toHaveCount(0);
}

/** The pipeline tab's tiles and table show exactly the API's figures (R-3.16.7, R-5.1.27). */
async function expectPipelineFigures(page: Page, report: PipelineReport): Promise<void> {
  const total = euros(report.total.values);
  await expectTile(page, 'Open deals', String(report.total.count));
  await expectTile(page, 'Value (Contract value)', eur(total.totalMinor));
  await expectTile(page, 'Weighted value', eur(total.weightedMinor));
  const table = page.getByRole('table', { name: 'Open deals in every currency' });
  // A header row, then a row per row of the report, in its order.
  await expect(table.getByRole('row')).toHaveCount(report.rows.length + 1);
  for (const [i, row] of report.rows.entries()) {
    const money = euros(row.values);
    const cells = table
      .getByRole('row')
      .nth(i + 1)
      .getByRole('cell');
    // The text shown: each cell's column name is there for the phone's card layout only.
    const shown = { useInnerText: true };
    await expect(cells.nth(0)).toHaveText(row.key.name, shown);
    await expect(cells.nth(1)).toHaveText(String(row.count), shown);
    await expect(cells.nth(2)).toHaveText(row.values.length === 0 ? '–' : eur(money.totalMinor), shown);
    await expect(cells.nth(3)).toHaveText(row.values.length === 0 ? '–' : eur(money.weightedMinor), shown);
  }
}

/**
 * The bar of a row in a bar list, named by the text it shows ("Qualified €100.00 / €1,000.00"), or the
 * column of a bucket, named by its values ("Jan 2027: …") (docs/SPEC.md "Charts", WCAG 2.5.3).
 */
function bar(scope: Page | Locator, label: string): Locator {
  return scope.getByRole('button', { name: new RegExp(`^${literal(label)}(: | [^a-z])`, 'i') });
}

test('@cross Reports from the sidebar: the figures equal the API, the deals behind a forecast column lead to a deal', async ({
  owner,
  api,
}) => {
  const s = await seed(api);
  // The page read the lines before the test made its own.
  await owner.reload();

  // From the sidebar; the line chosen in the switcher scopes every tab.
  await owner.getByRole('navigation').getByRole('link', { name: 'Reports', exact: true }).click();
  await expect(owner).toHaveURL(/\/reports\/pipeline$/);
  await expect(owner.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
  await chooseLine(owner, s.line.name);

  // The line's open deals by pipeline (no pipeline chosen): what the API answers the owner.
  const byPipeline = await api.get<PipelineReport>(
    `/v1/reports/pipeline?businessLine=${s.line.id}&groupBy=pipeline`,
  );
  expect(byPipeline.total.count).toBe(3);
  expect(euros(byPipeline.total.values).totalMinor).toBe(1_000_00 + 2_500_50 + 333_33);
  await expectPipelineFigures(owner, byPipeline);

  // The pipeline chosen: a row per stage, the empty ones too, kept in the address.
  await filter(owner, 'Pipeline', s.pipeline.name);
  await expect(owner).toHaveURL(new RegExp(`[?&]pipeline=${s.pipeline.id}`));
  const byStage = await api.get<PipelineReport>(
    `/v1/reports/pipeline?businessLine=${s.line.id}&pipeline=${s.pipeline.id}&groupBy=stage`,
  );
  expect(byStage.rows.map((r) => r.key.name)).toEqual(s.pipeline.stages.map((st) => st.name));
  await expectPipelineFigures(owner, byStage);
  const chart = owner.getByRole('group', { name: 'Open deals by stage' });
  for (const row of byStage.rows) {
    const money = euros(row.values);
    // A bar is described by its values with their series (docs/SPEC.md "Charts").
    const values = bar(chart, row.key.name);
    await expect(values).toHaveAccessibleDescription(
      new RegExp(`Weighted value: ${literal(eur(money.weightedMinor))}`),
    );
    await expect(values).toHaveAccessibleDescription(
      new RegExp(`\\bValue: ${literal(eur(money.totalMinor))}`),
    );
  }

  // The Forecast tab keeps the filters; this month holds the deal expected today and the one won.
  await owner.getByRole('tab', { name: 'Forecast' }).click();
  await expect(owner).toHaveURL(new RegExp(`/reports/forecast\\?pipeline=${s.pipeline.id}$`));
  await filter(owner, 'Period', 'This month');
  await expect(owner).toHaveURL(/[?&]period=this-month/);
  await loaded(owner);
  await expectTile(owner, 'Past their close date', '0 deals');
  await expectTile(owner, 'No close date', '1 deal');
  const month = new Intl.DateTimeFormat('en-US', { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(`${day(0).slice(0, 7)}-01T00:00:00Z`),
  );
  const columns = owner.getByRole('group', { name: 'Won and expected by month' });
  await expect(columns.getByRole('button')).toHaveCount(1);
  await bar(columns, month).click();

  // The drawer lists the deals the API names behind the column: the won one, the one expected.
  const drawer = owner.getByRole('dialog', { name: month });
  const won = drawer.getByRole('region', { name: 'Won' });
  const expected = drawer.getByRole('region', { name: 'Expected to close' });
  await expect(won.getByRole('link')).toHaveText([s.won.title]);
  await expect(expected.getByRole('link')).toHaveText([s.today.title]);
  const first = `${day(0).slice(0, 7)}-01`;
  const last = new Date(`${first}T00:00:00Z`);
  last.setUTCMonth(last.getUTCMonth() + 1, 0);
  const period = `from=${first}&to=${last.toISOString().slice(0, 10)}&tz=UTC`;
  const scope = `businessLine=${s.line.id}&pipeline=${s.pipeline.id}`;
  const behindWon = await api.get<DealsReport>(`/v1/reports/deals?${scope}&when=closed&status=won&${period}`);
  const behindOpen = await api.get<DealsReport>(`/v1/reports/deals?${scope}&when=expected&${period}`);
  expect(behindWon.deals.map((d) => d.title)).toEqual([s.won.title]);
  expect(behindOpen.deals.map((d) => d.title)).toEqual([s.today.title]);

  // Each title leads to its deal's page.
  await expected.getByRole('link', { name: s.today.title }).click();
  await expect(owner).toHaveURL(new RegExp(`/deals/${s.today.id}$`));
  await expect(owner.getByRole('heading', { level: 1, name: s.today.title })).toBeVisible();
});

test('@cross a chart is one tab stop: arrow keys between its bars, a tooltip on focus, Enter opens the deals', async ({
  owner,
  api,
}) => {
  const s = await seed(api, 'Keyboard');
  await owner.goto(`/reports/pipeline?pipeline=${s.pipeline.id}`);
  const chart = owner.getByRole('group', { name: 'Open deals by stage' });
  const stages = s.pipeline.stages.map((st) => st.name);
  const [firstStage, secondStage] = stages;
  const lastStage = stages.at(-1);
  if (firstStage === undefined || secondStage === undefined || lastStage === undefined) {
    throw new Error('the generic pipeline has fewer than 2 stages');
  }
  await expect(bar(chart, firstStage)).toBeVisible();

  // From the control before the chart, Tab lands on its first bar; the next Tab leaves the chart.
  await owner
    .getByRole('figure', { name: 'Open deals by stage' })
    .getByRole('button', { name: 'Show as table' })
    .focus();
  await owner.keyboard.press('Tab');
  await expect(bar(chart, firstStage)).toBeFocused();
  await expect(owner.getByRole('tooltip')).toContainText(firstStage);
  await owner.keyboard.press('Escape');
  await expect(owner.getByRole('tooltip')).toHaveCount(0);

  await owner.keyboard.press('ArrowDown');
  await expect(bar(chart, secondStage)).toBeFocused();
  await owner.keyboard.press('End');
  await expect(bar(chart, lastStage)).toBeFocused();
  await owner.keyboard.press('Home');
  await expect(bar(chart, firstStage)).toBeFocused();
  await owner.keyboard.press('ArrowUp');
  await expect(bar(chart, firstStage)).toBeFocused();
  await owner.keyboard.press('Tab');
  await expect(bar(chart, firstStage)).not.toBeFocused();
  await expect(chart.locator(':focus')).toHaveCount(0);

  // Back to the chart: it remembers its bar; Enter opens the stage's deals, with its board one click
  // away; Escape closes the drawer and gives the focus back to the bar.
  await owner.keyboard.press('Shift+Tab');
  await expect(bar(chart, firstStage)).toBeFocused();
  await owner.keyboard.press('Enter');
  const drawer = owner.getByRole('dialog', { name: firstStage });
  await expect(drawer.getByRole('link', { name: s.today.title })).toBeVisible();
  await expect(drawer.getByRole('link', { name: 'Open on the board' })).toHaveAttribute(
    'href',
    `/deals?pipeline=${s.pipeline.id}`,
  );
  await owner.keyboard.press('Escape');
  await expect(drawer).toBeHidden();
  await expect(bar(chart, firstStage)).toBeFocused();
});

// Wille, 2026-12-17: "large numbers popping out of their frames, and also, long guidance texts making the
// numbers below sit at different heights". A figure shrinks to fit its tile, and the figures of a row of
// tiles line up however many lines their labels take (docs/SPEC.md R-5.1.27, the tiles).
test('the key figures stay inside their tiles and line up across a row', async ({ owner, api }) => {
  const s = await seed(api, 'Large');
  const stage = s.pipeline.stages[0]?.id;
  if (stage === undefined) throw new Error('the pipeline has no stage');
  await api.command('deal.create', {
    pipelineId: s.pipeline.id,
    stageId: stage,
    title: newName('Large'),
    currency: CURRENCY,
    motion: { amountMinor: 9_876_543_210_00 },
    expectedCloseDate: day(0),
  });
  await owner.goto('/reports/pipeline');
  await chooseLine(owner, s.line.name);
  const figures = owner.getByRole('region', { name: 'Key figures' });
  await loaded(owner);
  await expectTile(owner, 'Value (Contract value)', eur(1_000_00 + 2_500_50 + 333_33 + 9_876_543_210_00));

  /** Each tile's figure (its second part): its baseline, the lines it takes, whether it is wider than the
   * tile lets it be, whether it could have been larger and whether it is smaller than the largest size; and
   * the lines its label (the first part) takes. */
  const measure = () =>
    figures.getByRole('button').evaluateAll((tiles) =>
      tiles.map((tile) => {
        const value = tile.children[1];
        if (!(value instanceof HTMLElement)) throw new Error('a tile has no figure');
        const outer = tile.getBoundingClientRect();
        const box = value.getBoundingClientRect();
        // The figure's baseline: where an empty inline box put at its end sits.
        const probe = document.createElement('span');
        probe.style.display = 'inline-block';
        value.append(probe);
        const baseline = probe.getBoundingClientRect().bottom;
        probe.remove();
        // The lines it takes: the distinct tops of its text's boxes.
        const range = document.createRange();
        range.selectNodeContents(value);
        const lines = new Set([...range.getClientRects()].map((rect) => Math.round(rect.top))).size;
        const label = document.createRange();
        label.selectNodeContents(tile.children[0] ?? tile);
        const labelLines = new Set([...label.getClientRects()].map((rect) => Math.round(rect.top))).size;
        // Whether a larger figure size of the type scale would also have fitted (with 2% to spare).
        const root = getComputedStyle(document.documentElement);
        const size = parseFloat(getComputedStyle(value).fontSize);
        const width = range.getBoundingClientRect().width;
        const larger = ['--text-2xl', '--text-xl', '--text-lg']
          .map((token) => parseFloat(root.getPropertyValue(token)))
          .some((bigger) => bigger > size && (width * bigger) / size < value.clientWidth * 0.98);
        return {
          lines,
          labelLines,
          larger,
          shrunk: size < parseFloat(root.getPropertyValue('--text-2xl')),
          tileTop: Math.round(outer.top),
          baseline: Math.round(baseline),
          inside: box.right <= outer.right && value.scrollWidth <= value.clientWidth,
        };
      }),
    );
  // Once the fonts have loaded and every figure has been fitted: inside its tile, on one line (even the
  // largest of these fits on one at a smaller size), and no smaller than it must be (measured in the middle
  // of a transition, as under reduced motion, every figure that did not fit fell to the smallest size).
  await expect
    .poll(async () => (await measure()).every((one) => one.inside && one.lines === 1 && !one.larger))
    .toBe(true);
  // The large deal's figure is fitted, not merely shown at the largest size: else the check above is vacuous.
  expect((await measure()).some((one) => one.shrunk)).toBe(true);

  // The forecast's tiles: "Weighted value expected" takes two lines in a tile of this width.
  await owner.getByRole('tab', { name: 'Forecast' }).click();
  await loaded(owner);
  await expect
    .poll(async () => (await measure()).every((one) => one.inside && one.lines === 1 && !one.larger))
    .toBe(true);
  const forecast = await measure();
  const firstRow = forecast.filter((one) => one.tileTop === forecast[0]?.tileTop);
  expect(firstRow.length).toBeGreaterThan(1);
  // A label in the row wraps: with every label on one line the figures would line up without the fix too.
  expect(firstRow.some((one) => one.labelLines > 1)).toBe(true);
  for (const one of firstRow)
    expect(Math.abs(one.baseline - (firstRow[0]?.baseline ?? 0))).toBeLessThanOrEqual(1);
});

test('a member with one line sees only that line in Reports', async ({ api, signedIn }) => {
  const mine = await seed(api, 'Member line');
  const other = await seed(api, 'Other line');
  const member = await signedIn({ role: 'member', lines: [mine.line.id] });
  const { page } = member;

  await page.goto('/reports/pipeline?groupBy=businessLine');
  await expect(page.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
  await loaded(page);
  // Every line the member may see is theirs alone: the figures are the API's for them, one row.
  const response = await member.context.request.get('/v1/reports/pipeline?groupBy=businessLine');
  expect(response.status()).toBe(200);
  const report = (await response.json()) as PipelineReport;
  expect(report.rows.map((r) => r.key.name)).toEqual([mine.line.name]);
  expect(report.total.count).toBe(3);
  await expectPipelineFigures(page, report);
  await expect(page.getByText(other.line.name)).toHaveCount(0);

  // The pipeline filter offers only the member's line's pipeline; the other line is not found.
  await page
    .getByRole('search', { name: 'Report filters' })
    .getByRole('combobox', { name: 'Pipeline' })
    .click();
  // With every line of theirs in the switcher, a pipeline is named with its line.
  await expect(page.getByRole('option')).toHaveText([
    'All pipelines',
    `${mine.line.name} · ${mine.pipeline.name}`,
  ]);
  await page.keyboard.press('Escape');
  const refused = await member.context.request.get(`/v1/reports/pipeline?businessLine=${other.line.id}`);
  expect(refused.status()).toBe(404);
  expect(((await refused.json()) as { code?: string }).code).toBe('business_line_not_found');
});

/** Each tab and what shows once its report is read. */
const TABS = [
  { tab: 'pipeline', name: 'Pipeline', tiles: 'Key figures', chart: 'Open deals by stage' },
  { tab: 'forecast', name: 'Forecast', tiles: 'Key figures', chart: 'Won and expected by month' },
  { tab: 'win-loss', name: 'Won and lost', tiles: 'Key figures', chart: 'Won and lost by month' },
  { tab: 'conversion', name: 'Conversion', tiles: 'Funnel figures', chart: 'Deals that reached each stage' },
] as const;

/** A picture of the page in the test's report: what a person looks at when the smoke check fails. */
async function attachPicture(page: Page, testInfo: TestInfo, name: string): Promise<void> {
  await page.mouse.move(0, 0);
  await testInfo.attach(name, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' });
}

for (const theme of ['light', 'dark'] as const) {
  test.describe(`${theme} theme`, () => {
    for (const { tab, name, tiles, chart } of TABS) {
      test(`the ${name} tab passes axe and renders in the ${theme} theme`, async ({
        owner,
        api,
        theme: setTheme,
        axe,
      }, testInfo) => {
        const s = await seed(api, `Visual ${tab}`);
        await setTheme(theme);
        await owner.goto(`/reports/${tab}?pipeline=${s.pipeline.id}`);
        await expect(owner.locator('html')).toHaveAttribute('data-theme', theme);
        await expect(owner.getByRole('tab', { name, selected: true })).toBeVisible();
        await loaded(owner);
        const figure = owner.getByRole('figure', { name: chart });
        await expect(figure).toBeVisible();
        // The theme's own colours reach the page: dark text on light, or light on dark.
        const scheme = await owner.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
        expect(scheme).toBe(theme);
        // Its marks are drawn, not collapsed to nothing.
        const box = await figure.boundingBox();
        expect(box?.height ?? 0).toBeGreaterThan(100);
        await owner.evaluate(async () => {
          await document.fonts.ready;
        });
        await axe();
        await attachPicture(owner, testInfo, `reports-${tab}-${theme}`);

        // The deals behind the first tile, in their drawer, pass axe too.
        await owner.getByRole('region', { name: tiles }).getByRole('button').first().click();
        const drawer = owner.getByRole('dialog');
        await expect(drawer.getByRole('table').first()).toBeVisible();
        await loaded(drawer);
        await axe();
        await attachPicture(owner, testInfo, `reports-${tab}-${theme}-deals`);
      });
    }
  });
}
