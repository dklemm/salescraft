// The CSV import journey on the real stack (docs/proposals/inbound.md §5 "import a CSV with a dry run";
// docs/SPEC.md R-3.9.8 to R-3.9.11, R-5.1.18, R-5.1.20): from an empty line's inbox the owner opens the
// import with the line and the kind already chosen, picks a file through the browser's file chooser,
// checks the columns' mapping and its sample values, and sees in the dry run what each row will do,
// with the row that can't be imported and why; the run imports the other rows as leads of the line,
// which the result links to. What the server kept is checked after the run. The pages pass axe.
import { randomUUID } from 'node:crypto';

import { newLine, newName } from './app';
import { expect, test } from './fixtures';

interface StoredLead {
  id: string;
  title: string;
  status: string;
  source: string;
  person?: { name: string; email?: string };
  organisation?: { name: string };
}

test('a CSV of leads is mapped, dry-run and imported into a line @cross', async ({ owner, api, axe }) => {
  const line = await newLine(api, 'Import');
  const tag = randomUUID().slice(0, 8);
  const ada = newName('Ada');
  const grace = newName('Grace');
  const company = newName('Acme');
  const fileName = `expo-${tag}.csv`;
  const csv = [
    'E-Mail;Name;Company',
    `ada.${tag}@e2e.example.com;${ada};${company}`,
    `grace.${tag}@e2e.example.com;${grace};`,
    `not-an-email;Bob ${tag};`,
  ].join('\n');

  // The empty inbox links to the import, the kind and the line chosen.
  await owner.goto(`/leads?line=${line.id}`);
  await owner.getByRole('link', { name: 'Import a CSV' }).first().click();
  await expect(owner).toHaveURL(new RegExp(`/import\\?kind=leads&line=${line.id}$`));
  await expect(owner.getByRole('heading', { level: 1, name: 'Import a CSV' })).toBeVisible();
  await expect(owner.getByRole('radio', { name: 'Leads' })).toBeChecked();
  await expect(owner.getByRole('combobox', { name: 'Business line' })).toHaveText(line.name);

  // The file through the browser's file chooser.
  const chooser = owner.waitForEvent('filechooser');
  await owner.getByRole('button', { name: 'Choose a file' }).click();
  await (await chooser).setFiles({ name: fileName, mimeType: 'text/csv', buffer: Buffer.from(csv) });
  await expect(owner.getByText(new RegExp(`^${fileName} \\(`))).toBeVisible();
  await axe(owner);
  await owner.getByRole('button', { name: 'Upload and map columns' }).click();

  // Columns: the suggested mapping, the sample values as text; the company mapped by hand.
  await expect(owner).toHaveURL(/\/import\/[0-9a-f-]{36}$/);
  const columns = owner.getByRole('table', { name: 'Columns of the file' });
  await expect(columns).toBeVisible();
  await expect(owner.getByText('3 rows', { exact: true })).toBeVisible();
  await expect(columns.getByRole('row').filter({ hasText: 'E-Mail' })).toContainText(
    `ada.${tag}@e2e.example.com`,
  );
  await expect(columns.getByRole('combobox', { name: 'Import E-Mail as' })).toHaveText('Person: Email');
  await expect(columns.getByRole('combobox', { name: 'Import Name as' })).toHaveText('Person: Name');
  await columns.getByRole('combobox', { name: 'Import Company as' }).click();
  await owner.getByRole('option', { name: 'Organization: Name', exact: true }).click();
  await expect(columns.getByRole('combobox', { name: 'Import Company as' })).toHaveText('Organization: Name');
  await axe(owner);
  await owner.getByRole('button', { name: 'Preview the import' }).click();

  // The dry run: two new rows, one with errors, and why.
  const dryRun = owner.getByRole('region', { name: 'What the import will do' });
  const tile = (label: string) => dryRun.getByText(label, { exact: true }).locator('..');
  await expect(tile('New')).toContainText('2');
  await expect(tile('With errors')).toContainText('1');
  const errors = dryRun.getByRole('table', { name: "Rows that can't be imported" });
  await expect(errors.getByRole('row').filter({ hasText: 'Not an email address' })).toContainText('E-Mail');
  await expect(owner.getByRole('radio', { name: 'Cold' })).toBeChecked();
  await axe(owner);
  expect((await api.get<{ leads: StoredLead[] }>(`/v1/leads?businessLine=${line.id}`)).leads).toEqual([]);

  // The run: the result counts what it did and links to the leads it added.
  await owner.getByRole('button', { name: 'Import 3 rows' }).click();
  await expect(owner.getByRole('heading', { name: `${fileName} is imported` })).toBeVisible();
  await expect(owner.getByText('Leads added', { exact: true }).locator('..')).toContainText('2');
  await axe(owner);
  await owner.getByRole('link', { name: 'Open the imported leads' }).click();
  await expect(owner).toHaveURL(new RegExp(`/leads\\?line=${line.id}&status=all&source=import`));
  await expect(owner.getByRole('button', { name: new RegExp(`^${ada}`) })).toBeVisible();
  await expect(owner.getByRole('button', { name: new RegExp(`^${grace}`) })).toBeVisible();
  await expect(owner.getByRole('button', { name: new RegExp(`^Bob ${tag}`) })).toHaveCount(0);

  // What the server kept: two new leads from the import, in the line, each titled with its person's
  // name (no title column, R-3.9.9), with the row's person and the organisation of the hand-mapped
  // Company column; Grace's row had no company.
  const stored = (await api.get<{ leads: StoredLead[] }>(`/v1/leads?businessLine=${line.id}`)).leads;
  expect(
    stored
      .map((l) => ({
        status: l.status,
        source: l.source,
        title: l.title,
        email: l.person?.email,
        org: l.organisation?.name,
      }))
      .sort((a, b) => a.title.localeCompare(b.title)),
  ).toEqual([
    { status: 'new', source: 'import', title: ada, email: `ada.${tag}@e2e.example.com`, org: company },
    { status: 'new', source: 'import', title: grace, email: `grace.${tag}@e2e.example.com`, org: undefined },
  ]);
});
