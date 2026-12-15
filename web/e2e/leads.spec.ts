// The leads inbox journey on the real stack (docs/proposals/inbound.md §5 "add, qualify and convert a
// lead"; docs/SPEC.md R-3.5.1, R-3.5.3, R-3.5.4, R-5.1.18): an empty line's inbox leads to "Add lead";
// the lead added there is qualified from the keyboard (j, q), found in the Qualified tab, converted into
// a deal of the line's consulting pipeline (v) and the deal opened. What the server kept is checked
// after each step.
import { newName, toast } from './app';
import { lineWithPipeline, type StoredDeal } from './crm-core/crm';
import { expect, test } from './fixtures';

interface StoredLead {
  id: string;
  title: string;
  status: 'new' | 'qualified' | 'disqualified' | 'converted';
  convertedDealId?: string;
}

test('a lead is added, qualified by keyboard and converted into a deal @cross', async ({ owner, api }) => {
  const { line, pipeline } = await lineWithPipeline(api, 'Inbound');
  const leadsOf = async () =>
    (await api.get<{ leads: StoredLead[] }>(`/v1/leads?businessLine=${line.id}`)).leads;

  // An empty inbox: "No leads yet in <line>", with "Add lead".
  await owner.goto(`/leads?line=${line.id}`);
  await expect(owner.getByRole('heading', { level: 1, name: 'Leads' })).toBeVisible();
  await expect(owner.getByRole('heading', { name: `No leads yet in ${line.name}` })).toBeVisible();

  const name = newName('Grace');
  const email = `${name.toLowerCase().replace(/[^a-z0-9]+/g, '.')}@e2e.example.com`;
  await owner.getByRole('button', { name: 'Add lead' }).first().click();
  const dialog = owner.getByRole('dialog', { name: 'New lead' });
  await dialog.getByLabel("Person's name", { exact: true }).fill(name);
  await dialog.getByLabel('Email', { exact: true }).fill(email);
  await dialog.getByRole('button', { name: 'Add lead' }).click();
  await expect(toast(owner, `“${name}” added to the inbox`)).toBeVisible();
  const title = owner.getByRole('button', { name, exact: true });
  await expect(title).toBeVisible();
  await expect.poll(async () => (await leadsOf()).map((l) => [l.title, l.status])).toEqual([[name, 'new']]);

  // Keyboard triage: j makes it current (and focuses it), q qualifies it; it leaves the New tab.
  await owner.keyboard.press('j');
  await expect(title).toBeFocused();
  await owner.keyboard.press('q');
  await expect(toast(owner, `“${name}” qualified`)).toBeVisible();
  await expect(title).toHaveCount(0);
  await expect.poll(async () => (await leadsOf())[0]?.status).toBe('qualified');

  // In the Qualified tab; v opens the conversion, into the line's pipeline and its first stage.
  await owner.getByRole('tab', { name: /^Qualified/ }).click();
  await expect(owner).toHaveURL(/status=qualified/);
  await owner.keyboard.press('j');
  await expect(owner.getByRole('button', { name, exact: true })).toBeFocused();
  await owner.keyboard.press('v');
  const convert = owner.getByRole('dialog', { name: `Convert “${name}” to a deal` });
  await expect(convert.getByRole('combobox', { name: 'Pipeline' })).toHaveText(pipeline.name);
  await expect(convert.getByRole('combobox', { name: 'Stage' })).toHaveText(pipeline.stages[0]?.name ?? '');
  await convert.getByRole('button', { name: 'Convert' }).click();
  const done = owner.getByRole('dialog', { name: `“${name}” is now a deal` });
  await done.getByRole('button', { name: 'Open deal' }).click();
  await expect(owner.getByRole('heading', { level: 1, name })).toBeVisible();

  // What the server kept: the lead converted, naming the deal now shown; the deal as the dialog showed
  // it (the lead's title, the line's pipeline and its first stage) with the lead's person on it.
  await expect.poll(async () => (await leadsOf())[0]?.status).toBe('converted');
  const [stored] = await leadsOf();
  const dealId = stored?.convertedDealId ?? 'none';
  expect(owner.url()).toContain(`/deals/${dealId}`);
  const deal = await api.get<StoredDeal & { pipelineId: string; people: { name: string; role: string }[] }>(
    `/v1/deals/${dealId}`,
  );
  expect(deal).toMatchObject({ title: name, pipelineId: pipeline.id, stageId: pipeline.stages[0]?.id });
  expect(deal.people.map((p) => [p.name, p.role])).toEqual([[name, 'other']]);
});
