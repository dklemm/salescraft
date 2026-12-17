// What the crm-core journeys seed and look for (docs/proposals/crm-core.md §5): business lines with a
// pipeline from a template, people, deals and activities created through the REST commands as the
// owner, each named for the test alone, since every test shares the suite's workspace.
import type { Locator, Page } from '@playwright/test';

import { newName } from '../app';
import type { Api } from '../fixtures';

export interface Stage {
  id: string;
  name: string;
}

export interface Pipeline {
  id: string;
  name: string;
  businessLineId: string;
  stages: Stage[];
}

/** A business line of the test's own with its first pipeline from the template (R-3.2.2). */
export async function lineWithPipeline(
  api: Api,
  label = 'Line',
  template: 'consulting' | 'saas_sales' | 'generic' = 'consulting',
): Promise<{ line: { id: string; name: string }; pipeline: Pipeline }> {
  const name = newName(label);
  const line = await api.command<{ id: string }>('business_line.create', {
    name,
    pipelineTemplate: template,
  });
  return { line: { id: line.id, name }, pipeline: await pipelineOf(api, line.id) };
}

/** The first pipeline of the line, with its stages in order. */
export async function pipelineOf(api: Api, lineId: string): Promise<Pipeline> {
  const { pipelines } = await api.get<{ pipelines: Pipeline[] }>(`/v1/pipelines?businessLine=${lineId}`);
  const [first] = pipelines;
  if (first === undefined) throw new Error(`line ${lineId} has no pipeline`);
  return first;
}

/** A deal of the test's own in the given stage, or the pipeline's first stage when none is given. */
export async function newDeal(
  api: Api,
  pipeline: Pipeline,
  label = 'Deal',
  stageId?: string,
): Promise<{ id: string; title: string }> {
  const title = newName(label);
  const deal = await api.command<{ id: string }>('deal.create', {
    pipelineId: pipeline.id,
    title,
    ...(stageId === undefined ? {} : { stageId }),
  });
  return { id: deal.id, title };
}

/** A deal as the server keeps it (GET /v1/deals/{id}): what a journey checks after the UI changed it. */
export interface StoredDeal {
  id: string;
  title: string;
  stageId: string;
  status: 'open' | 'won' | 'lost';
  lostReasonId?: string;
  lostComment?: string;
}

/** Reads the deal back as the owner. */
export async function dealOf(api: Api, id: string): Promise<StoredDeal> {
  return api.get<StoredDeal>(`/v1/deals/${id}`);
}

/** A person of the test's own, with an email of their own and any other fields given (a country). */
export async function newPerson(
  api: Api,
  name = newName('Person'),
  extra: Record<string, unknown> = {},
): Promise<{ id: string; name: string }> {
  const email = `${name.toLowerCase().replace(/[^a-z0-9]+/g, '.')}@e2e.example.com`;
  const person = await api.command<{ id: string }>('person.create', { ...extra, name, emails: [email] });
  return { id: person.id, name };
}

/** A day as the API writes it (YYYY-MM-DD), `offset` days from today in UTC (the suite's time zone). */
export function day(offset: number): string {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

/** A board column by its stage's name. */
export function column(page: Page, stage: string): Locator {
  return page.getByRole('region', { name: stage, exact: true });
}

/** A deal's card on the board, found by its title (the card's name starts with it). */
export function card(scope: Page | Locator, title: string): Locator {
  return scope.getByRole('button', { name: new RegExp(`^${title}`) });
}

/** An element's box on the page. */
export async function box(target: Locator): Promise<{ x: number; y: number; width: number; height: number }> {
  const found = await target.boundingBox();
  if (found === null) throw new Error('the element is not on the page');
  return found;
}

/** The centre of an element on the page. */
export async function centre(target: Locator): Promise<{ x: number; y: number }> {
  const found = await box(target);
  return { x: found.x + found.width / 2, y: found.y + found.height / 2 };
}
