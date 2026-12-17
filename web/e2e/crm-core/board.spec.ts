// The deals journeys on the real stack (docs/proposals/crm-core.md §5; docs/SPEC.md R-5.1.8, R-5.1.13,
// R-5.1.14): create a business line with a consulting pipeline in the settings, add a deal on its board,
// move it across the stages by mouse and by keyboard (each move a deal.move the server keeps), win it
// on the "Won" drop zone and lose another with a reason; the board and a deal's page in the dark theme.
import { newName, toast } from '../app';
import { env } from '../env';
import { expect, test } from '../fixtures';
import { box, card, centre, column, dealOf, lineWithPipeline, newDeal, pipelineOf } from './crm';

test('a line with a consulting pipeline, a deal added and moved by mouse and keyboard, then won', async ({
  owner,
  api,
}) => {
  // The line and its first pipeline, from the settings, in one dialog.
  const lineName = newName('Consulting');
  await owner.goto('/settings/lines');
  await owner.getByRole('button', { name: 'New business line' }).first().click();
  const create = owner.getByRole('dialog', { name: 'New business line' });
  await create.getByLabel('Name', { exact: true }).fill(lineName);
  await create.getByRole('radio', { name: 'Consulting', exact: true }).click();
  await create.getByRole('button', { name: 'Create line' }).click();
  await expect(toast(owner, `${lineName} created.`)).toBeVisible();

  const { businessLines } = await api.get<{ businessLines: { id: string; name: string }[] }>(
    '/v1/business-lines',
  );
  const line = businessLines.find((l) => l.name === lineName);
  if (line === undefined) throw new Error(`${lineName} was not created`);
  const pipeline = await pipelineOf(api, line.id);
  expect(pipeline.stages.map((s) => s.name)).toEqual([
    'Lead in',
    'Discovery',
    'Proposal sent',
    'Negotiation',
    'Contract sent',
  ]);

  // A deal from the board's "Add deal".
  await owner.goto(`/deals?pipeline=${pipeline.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Deals' })).toBeVisible();
  const title = newName('Rollout');
  await owner.getByRole('button', { name: 'Add deal' }).first().click();
  const dialog = owner.getByRole('dialog', { name: `New deal in ${pipeline.name}` });
  await dialog.getByLabel('Title', { exact: true }).fill(title);
  await dialog.getByRole('button', { name: 'Add deal' }).click();
  await expect(toast(owner, `“${title}” added`)).toBeVisible();
  const deal = card(column(owner, 'Lead in'), title);
  await expect(deal).toBeVisible();
  const { deals } = await api.get<{ deals: { id: string; title: string }[] }>(
    `/v1/deals?pipeline=${pipeline.id}`,
  );
  const dealId = deals.find((d) => d.title === title)?.id;
  if (dealId === undefined) throw new Error(`${title} was not created`);
  const stageOf = async () => {
    const { stageId } = await dealOf(api, dealId);
    return pipeline.stages.find((s) => s.id === stageId)?.name;
  };

  // By mouse: picked up, carried to the next column, dropped.
  const from = await centre(deal);
  const to = await centre(column(owner, 'Discovery'));
  await owner.mouse.move(from.x, from.y);
  await owner.mouse.down();
  await owner.mouse.move(from.x + 12, from.y + 12, { steps: 4 });
  await owner.mouse.move(to.x, to.y, { steps: 12 });
  await owner.mouse.up();
  await expect(card(column(owner, 'Discovery'), title)).toBeVisible();
  await expect.poll(stageOf).toBe('Discovery');

  // By keyboard: Space picks it up, the arrow carries it one column on, Space drops it.
  await card(column(owner, 'Discovery'), title).focus();
  await owner.keyboard.press('Space');
  await owner.keyboard.press('ArrowRight');
  await owner.keyboard.press('Space');
  await expect(card(column(owner, 'Proposal sent'), title)).toBeVisible();
  await expect.poll(stageOf).toBe('Proposal sent');

  // Won: dragged onto the "Won" zone that appears while a card is carried.
  const moving = card(column(owner, 'Proposal sent'), title);
  const start = await centre(moving);
  await owner.mouse.move(start.x, start.y);
  await owner.mouse.down();
  await owner.mouse.move(start.x + 12, start.y + 12, { steps: 4 });
  const zone = owner.getByText('Won', { exact: true });
  await expect(zone).toBeVisible();
  const won = await centre(zone);
  await owner.mouse.move(won.x, won.y, { steps: 12 });
  await owner.mouse.up();
  await expect(toast(owner, `“${title}” marked as won`)).toBeVisible();
  await expect(card(owner, title)).toHaveCount(0);
  // What the server kept: won, not lost (the toast and the card leaving are the client's own doing).
  await expect.poll(async () => (await dealOf(api, dealId)).status).toBe('won');
});

// Regression: on the seeded demo board (cards of different heights), carrying a tall card slowly over
// the next column and the gap beside it crashed the page ("Maximum update depth exceeded", React error
// #185): the card flipped between the two columns at every render, as cards shifted up and down under
// it (docs/SPEC.md "Kanban board"). The guard (fixtures.ts) fails the test on that console error.
test('@cross a tall deal carried slowly over a column of cards of different heights lands where it is dropped', async ({
  owner,
  api,
}) => {
  const { pipeline } = await lineWithPipeline(api, 'Heights');
  const [first, second, third] = pipeline.stages;
  if (first === undefined || second === undefined || third === undefined) {
    throw new Error('the pipeline has fewer than 3 stages');
  }
  const deal = (stageId: string, label: string) => newDeal(api, pipeline, label, stageId);
  const long = 'Process redesign, supply chain assessment and the security audit that follows it';
  const carried = await deal(first.id, `Tall: ${long}`);
  for (const label of ['Short', `Long: ${long}`, 'Brief', `Longer: ${long} and more`])
    await deal(second.id, label);
  for (const label of [`Long: ${long}`, 'Short']) await deal(third.id, label);
  await owner.goto(`/deals?pipeline=${pipeline.id}`);
  const next = column(owner, second.name);
  await expect(card(column(owner, first.name), carried.title)).toBeVisible();
  const box = await next.boundingBox();
  if (box === null) throw new Error('the column is not on the page');

  const from = await centre(card(column(owner, first.name), carried.title));
  await owner.mouse.move(from.x, from.y);
  await owner.mouse.down();
  await owner.mouse.move(from.x + 12, from.y + 12, { steps: 4 });
  // Down and up the column and the gap after it, a few pixels at a time, as a hand carries a card.
  const bottom = Math.min(box.y + box.height + 200, (owner.viewportSize()?.height ?? 720) - 4);
  for (const x of [
    box.x + box.width * 0.3,
    box.x + box.width * 0.7,
    box.x + box.width - 6,
    box.x + box.width + 8,
  ]) {
    for (let y = box.y + 40; y <= bottom; y += 6) await owner.mouse.move(x, y);
    for (let y = bottom; y >= box.y + 40; y -= 6) await owner.mouse.move(x + 3, y);
  }
  const drop = await centre(next);
  await owner.mouse.move(box.x + box.width / 2, drop.y, { steps: 6 });
  await owner.mouse.up();

  await expect(card(next, carried.title)).toBeVisible();
  await expect.poll(async () => (await dealOf(api, carried.id)).stageId).toBe(second.id);
});

test('a deal is lost with a reason from its card menu', async ({ owner, api }) => {
  const { pipeline } = await lineWithPipeline(api, 'Lost');
  const { id, title } = await newDeal(api, pipeline, 'Slipping');
  await owner.goto(`/deals?pipeline=${pipeline.id}`);
  await owner.getByRole('button', { name: `Actions for ${title}` }).click();
  await owner.getByRole('menuitem', { name: 'Lost' }).click();
  const dialog = owner.getByRole('dialog', { name: `Mark “${title}” as lost` });
  await dialog.getByRole('combobox', { name: 'Lost reason' }).click();
  await owner.getByRole('option', { name: 'Price' }).click();
  await dialog.getByLabel('Comment').fill('Went with a cheaper offer');
  await dialog.getByRole('button', { name: 'Mark as lost' }).click();
  await expect(toast(owner, `“${title}” marked as lost`)).toBeVisible();
  await expect(card(owner, title)).toHaveCount(0);
  // What the server kept: lost, with the reason chosen and the comment.
  const { lostReasons } = await api.get<{ lostReasons: { id: string; label: string }[] }>('/v1/lost-reasons');
  const price = lostReasons.find((r) => r.label === 'Price');
  if (price === undefined) throw new Error('the workspace has no lost reason "Price"');
  await expect
    .poll(async () => {
      const { status, lostReasonId, lostComment } = await dealOf(api, id);
      return { status, lostReasonId, lostComment };
    })
    .toEqual({ status: 'lost', lostReasonId: price.id, lostComment: 'Went with a cheaper offer' });
});

// Wille, 2026-12-17: "guidance text like 'Separate tags with commas; deals need all of them.' makes the
// field pop-up higher than other fields on the same line". The filter bar lines fields up by their
// labels, the hint hanging below, and a button on the controls' row (docs/SPEC.md, the design system's form field).
test('the board’s filters line up: labels with labels, controls with controls, the hint below', async ({
  owner,
  api,
}) => {
  const { pipeline } = await lineWithPipeline(api, 'Aligned');
  await owner.goto(`/deals?pipeline=${pipeline.id}`);
  const bar = owner.getByRole('search', { name: 'Filters' });
  const tags = bar.getByRole('searchbox', { name: 'Tags' });
  await tags.fill('nothing-has-this-tag');
  const clear = bar.getByRole('button', { name: 'Clear filters' });
  await expect(clear).toBeVisible();

  const labels = await Promise.all(
    ['Pipeline', 'Owner', 'Tags'].map((name) => box(bar.getByText(name, { exact: true }))),
  );
  const [pipelineBox, ownerBox, tagsBox] = await Promise.all([
    box(bar.getByRole('combobox', { name: 'Pipeline' })),
    box(bar.getByRole('combobox', { name: 'Owner' })),
    box(tags),
  ]);
  const top = labels.map((one) => one.y);
  expect(Math.max(...top) - Math.min(...top)).toBeLessThanOrEqual(1);
  expect(Math.abs(ownerBox.y - pipelineBox.y)).toBeLessThanOrEqual(1);
  expect(Math.abs(tagsBox.y - pipelineBox.y)).toBeLessThanOrEqual(1);
  const hint = await box(bar.getByText('Separate tags with commas; deals need all of them.'));
  expect(hint.y).toBeGreaterThanOrEqual(tagsBox.y + tagsBox.height);
  const [button, pipelineCentre] = await Promise.all([
    centre(clear),
    centre(bar.getByRole('combobox', { name: 'Pipeline' })),
  ]);
  expect(Math.abs(button.y - pipelineCentre.y)).toBeLessThanOrEqual(2);
});

test('the board and a deal page in the dark theme', async ({ owner, api, theme, axe }) => {
  const { pipeline } = await lineWithPipeline(api, 'Dark');
  const { id, title } = await newDeal(api, pipeline, 'Night');
  await theme('dark');
  await owner.goto(`/deals?pipeline=${pipeline.id}`);
  await expect(owner.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(card(column(owner, pipeline.stages[0]?.name ?? ''), title)).toBeVisible();
  await axe();
  await card(owner, title).click();
  await expect(owner).toHaveURL(`${env.baseURL}/deals/${id}`);
  await expect(owner.getByRole('heading', { level: 1, name: title })).toBeVisible();
  await axe();
});
